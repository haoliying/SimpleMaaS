package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/middleware"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/internal/service/billing"
	"github.com/maas-platform/backend/internal/service/channel"
)

// ProxyHandler API 代理处理器
type ProxyHandler struct {
	channelRepo *repository.ChannelRepo
	billing     *billing.BillingService
	router      *channel.Router
	httpClient  *http.Client
}

func NewProxyHandler(
	channelRepo *repository.ChannelRepo,
	bill *billing.BillingService,
	router *channel.Router,
) *ProxyHandler {
	return &ProxyHandler{
		channelRepo: channelRepo,
		billing:     bill,
		router:      router,
		httpClient: &http.Client{
			Timeout: 300 * time.Second, // SSE 流式可能持续很久
		},
	}
}

// ============================================================================
// Chat Completions —— 核心接口
// ============================================================================

func (h *ProxyHandler) ChatCompletions(c *gin.Context) {
	startTime := time.Now()

	// 1) 解析请求
	var req ChatCompletionsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"message": "请求体解析失败: " + err.Error(), "type": "invalid_request_error"},
		})
		return
	}

	// 2) 获取鉴权信息
	akc := middleware.GetApiKeyContext(c)
	if akc == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": gin.H{"message": "未鉴权"}})
		return
	}

	// 3) 模型白名单检查
	if akc.ApiKey.ModelsFilter != "" {
		var allowed []string
		json.Unmarshal([]byte(akc.ApiKey.ModelsFilter), &allowed)
		if len(allowed) > 0 {
			found := false
			for _, m := range allowed {
				if m == req.Model {
					found = true
					break
				}
			}
			if !found {
				c.JSON(http.StatusForbidden, gin.H{
					"error": gin.H{"message": fmt.Sprintf("该 API Key 不允许使用模型 %s", req.Model), "type": "invalid_request_error"},
				})
				return
			}
		}
	}

	// 4) 路由选择渠道（带自动重试）
	maxRetries := 3
	var lastErr error
	var pickedChannel *model.Channel
	var excludeIDs []uint

	for attempt := 0; attempt < maxRetries; attempt++ {
		var err error
		pickedChannel, err = h.router.PickChannel(req.Model, excludeIDs...)
		if err != nil {
			lastErr = err
			break
		}

		// 5) 执行代理
		err = h.doProxy(c, pickedChannel, &req, startTime)
		if err == nil {
			return // 成功
		}

		lastErr = err
		log.Printf("[proxy] request to channel %d (%s) failed: %v, retrying...",
			pickedChannel.ID, pickedChannel.Name, err)

		// 排除失败渠道，重试
		excludeIDs = append(excludeIDs, pickedChannel.ID)
	}

	// 所有渠道都失败
	log.Printf("[proxy] all channels failed for model %s: %v", req.Model, lastErr)
	c.JSON(http.StatusBadGateway, gin.H{
		"error": gin.H{
			"message": "所有可用渠道均请求失败，请稍后重试或联系管理员",
			"type":    "server_error",
			"code":    "all_channels_failed",
		},
	})
}

// doProxy 实际执行代理请求（支持流式和非流式）
func (h *ProxyHandler) doProxy(c *gin.Context, ch *model.Channel, req *ChatCompletionsRequest, startTime time.Time) error {
	adapter := channel.NewAdapter(ch.Type)
	akc := middleware.GetApiKeyContext(c)

	// 1) 构造请求体
	reqBody, _ := json.Marshal(req)
	convertedBody, err := adapter.ConvertRequestBody(ch, reqBody)
	if err != nil {
		return fmt.Errorf("convert request body: %w", err)
	}

	// 2) 构造 URL 和 Headers
	targetURL := adapter.BuildURL(ch, "/v1/chat/completions")
	headers := adapter.BuildHeaders(ch, &channel.Request{
		Path:   "/v1/chat/completions",
		Stream: req.Stream,
	})
	headers["Content-Type"] = "application/json"

	ctx, cancel := context.WithTimeout(c.Request.Context(), 300*time.Second)
	defer cancel()

	if req.Stream {
		return h.handleStream(c, ctx, ch, adapter, targetURL, headers, convertedBody, startTime, akc)
	}
	return h.handleNormal(c, ctx, ch, adapter, targetURL, headers, convertedBody, startTime, akc, req.Model)
}

// handleNormal 非流式处理
func (h *ProxyHandler) handleNormal(
	c *gin.Context, ctx context.Context,
	ch *model.Channel, adapter channel.Adapter,
	targetURL string, headers map[string]string, body []byte,
	startTime time.Time, akc *middleware.ApiKeyContext, modelName string,
) error {
	statusCode, respBody, respHeaders, err := channel.ProxyRequest(ctx, h.httpClient, targetURL, "POST", headers, body)
	if err != nil {
		return err
	}

	// 透传响应头
	for k, v := range respHeaders {
		c.Writer.Header().Set(k, v)
	}

	// 解析 Token 用量
	promptTokens := 0
	completionTokens := 0
	if statusCode == 200 {
		usage, _ := adapter.ParseResponseTokens(respBody, false)
		if usage != nil {
			promptTokens = usage.PromptTokens
			completionTokens = usage.CompletionTokens
		}
	}

	totalTime := int(time.Since(startTime).Milliseconds())

	// 计费 + 日志（异步不阻塞响应）
	go func() {
		h.billing.DeductAndLog(
			akc.ApiKey.ID, akc.User.ID, ch.ID, ch.Name, modelName,
			promptTokens, completionTokens,
			statusCode, "", totalTime,
		)
	}()

	c.Data(statusCode, "application/json", respBody)
	return nil
}

// handleStream SSE 流式处理
func (h *ProxyHandler) handleStream(
	c *gin.Context, ctx context.Context,
	ch *model.Channel, adapter channel.Adapter,
	targetURL string, headers map[string]string, body []byte,
	startTime time.Time, akc *middleware.ApiKeyContext,
) error {
	resp, err := channel.ProxyStream(ctx, h.httpClient, targetURL, "POST", headers, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		// 上游报错，读 body 直接返回
		respBody, _ := io.ReadAll(resp.Body)
		c.Data(resp.StatusCode, "application/json", respBody)
		return fmt.Errorf("upstream error %d", resp.StatusCode)
	}

	// 设置 SSE 响应头
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no") // 禁用 Nginx 缓冲

	c.Writer.WriteHeader(resp.StatusCode)

	// 转发 SSE 流并累积内容用于解析 Token
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024) // 1MB 缓冲

	var streamBuf strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		// 累积
		streamBuf.WriteString(line)
		streamBuf.WriteString("\n\n")

		// 透传给客户端
		fmt.Fprintf(c.Writer, "%s\n\n", line)
		c.Writer.Flush()

		// 检查客户端断开
		if c.Writer.Status() == 200 {
			select {
			case <-ctx.Done():
				// 客户端断开
				goto DONE
			default:
			}
		}
	}

DONE:
	// 扫描累积的流，找 Token 用量
	promptTokens := 0
	completionTokens := 0
	usage, _ := adapter.ParseResponseTokens([]byte(streamBuf.String()), true)
	if usage != nil {
		promptTokens = usage.PromptTokens
		completionTokens = usage.CompletionTokens
	}

	totalTime := int(time.Since(startTime).Milliseconds())

	// 计费 + 日志
	go func() {
		h.billing.DeductAndLog(
			akc.ApiKey.ID, akc.User.ID, ch.ID, ch.Name,
			extractModelNameFromStream(streamBuf.String()),
			promptTokens, completionTokens,
			200, "", totalTime,
		)
	}()

	return nil
}

func extractModelNameFromStream(s string) string {
	// MVP: 从第一个 data: { "model": "..." } 提取
	idx := strings.Index(s, `"model":"`)
	if idx == -1 {
		idx = strings.Index(s, `"model": "`)
	}
	if idx == -1 {
		return "unknown"
	}
	start := strings.Index(s[idx:], ":") + 1 + idx
	end := strings.IndexAny(s[start:], `",`)
	if end == -1 {
		return "unknown"
	}
	name := strings.TrimSpace(s[start : start+end])
	name = strings.Trim(name, `"`)
	return name
}

// ============================================================================
// 其他接口（MVP 简化版）
// ============================================================================

func (h *ProxyHandler) Embeddings(c *gin.Context) {
	// TODO: 完整实现 embeddings 代理
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": gin.H{"message": "Embeddings 接口开发中", "type": "not_implemented"},
	})
}

func (h *ProxyHandler) ListModels(c *gin.Context) {
	// 列出所有绑定到启用渠道的模型
	models, err := h.channelRepo.ListModels()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": err.Error()}})
		return
	}

	// 去重
	seen := map[string]bool{}
	var result []map[string]interface{}
	for _, m := range models {
		if !seen[m.ModelName] {
			seen[m.ModelName] = true
			result = append(result, map[string]interface{}{
				"id":        m.ModelName,
				"object":    "model",
				"type":      m.ModelType,
				"owned_by":  "maas-platform",
				"created":   0,
				"max_tokens": 128000,
			})
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data":   result,
	})
}

func (h *ProxyHandler) RetrieveModel(c *gin.Context) {
	modelName := c.Param("model")
	c.JSON(http.StatusOK, gin.H{
		"id":        modelName,
		"object":    "model",
		"type":      "chat",
		"owned_by":  "maas-platform",
		"created":   0,
		"max_tokens": 128000,
	})
}

// ============================================================================
// 请求体结构
// ============================================================================

type ChatCompletionsRequest struct {
	Model       string                   `json:"model" binding:"required"`
	Messages    []ChatMessage            `json:"messages" binding:"required"`
	Temperature *float64                 `json:"temperature,omitempty"`
	MaxTokens   int                      `json:"max_tokens,omitempty"`
	Stream      bool                     `json:"stream,omitempty"`
	TopP        *float64                 `json:"top_p,omitempty"`
	Stop        interface{}              `json:"stop,omitempty"`
	PresencePenalty *float64             `json:"presence_penalty,omitempty"`
	FrequencyPenalty *float64             `json:"frequency_penalty,omitempty"`
	ResponseFormat *ResponseFormat          `json:"response_format,omitempty"`
	Tools        []interface{}            `json:"tools,omitempty"`
	ToolChoice   interface{}              `json:"tool_choice,omitempty"`
}

type ChatMessage struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
}

type ResponseFormat struct {
	Type string `json:"type"`
}

// 编译时检查
var _ = strconv.Itoa
