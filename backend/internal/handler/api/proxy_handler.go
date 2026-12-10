package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/middleware"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/internal/service/billing"
	"github.com/maas-platform/backend/internal/service/channel"
)

const (
	maxRetries      = 3
	upstreamTimeout = 300 * time.Second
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
			Timeout: upstreamTimeout,
		},
	}
}

// proxyError 上游错误：retryable 决定是否切换渠道重试
type proxyError struct {
	status    int
	message   string
	body      []byte
	retryable bool
}

func (e *proxyError) Error() string { return e.message }

// requestMeta 从请求体中解析出的路由所需字段
type requestMeta struct {
	Model  string `json:"model"`
	Stream bool   `json:"stream"`
}

// ============================================================================
// 对外接口
// ============================================================================

func (h *ProxyHandler) ChatCompletions(c *gin.Context) {
	h.forward(c, "/v1/chat/completions", true)
}

// Completions 兼容旧版 /v1/completions
func (h *ProxyHandler) Completions(c *gin.Context) {
	h.forward(c, "/v1/completions", false)
}

func (h *ProxyHandler) Embeddings(c *gin.Context) {
	h.forward(c, "/v1/embeddings", false)
}

// forward 通用代理流程：解析 → 鉴权校验 → 选渠道 → 代理（含重试）
func (h *ProxyHandler) forward(c *gin.Context, path string, checkModelWhitelist bool) {
	startTime := time.Now()

	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		writeOpenAIError(c, http.StatusBadRequest, "读取请求体失败")
		return
	}

	var meta requestMeta
	if err := json.Unmarshal(body, &meta); err != nil || meta.Model == "" {
		writeOpenAIError(c, http.StatusBadRequest, "请求体必须包含 model 字段")
		return
	}

	akc := middleware.GetApiKeyContext(c)
	if akc == nil {
		writeOpenAIError(c, http.StatusUnauthorized, "未鉴权")
		return
	}

	if checkModelWhitelist && !modelAllowed(akc.ApiKey.ModelsFilter, meta.Model) {
		writeOpenAIError(c, http.StatusForbidden, fmt.Sprintf("该 API Key 不允许使用模型 %s", meta.Model))
		return
	}

	var excludeIDs []uint
	var lastErr error

	for attempt := 0; attempt < maxRetries; attempt++ {
		ch, err := h.router.PickChannel(meta.Model, excludeIDs...)
		if err != nil {
			lastErr = err
			break
		}

		err = h.proxyOnce(c, ch, path, body, meta, startTime, akc)
		if err == nil {
			return
		}

		var pe *proxyError
		if errors.As(err, &pe) && !pe.retryable {
			// 客户端错误（如 400 参数不合法），直接回传上游响应，不再重试
			h.logFailure(akc, ch, meta.Model, startTime, pe.status, pe.message)
			if len(pe.body) > 0 {
				c.Data(pe.status, "application/json", pe.body)
			} else {
				writeOpenAIError(c, pe.status, pe.message)
			}
			return
		}

		lastErr = err
		excludeIDs = append(excludeIDs, ch.ID)
		log.Printf("[proxy] channel %d (%s) failed: %v, retry=%d", ch.ID, ch.Name, err, attempt+1)
	}

	msg := "所有可用渠道均请求失败，请稍后重试或联系管理员"
	if lastErr != nil {
		msg = fmt.Sprintf("上游请求失败: %v", lastErr)
	}
	log.Printf("[proxy] all channels failed for model %s: %v", meta.Model, lastErr)
	h.logFailure(akc, nil, meta.Model, startTime, http.StatusBadGateway, msg)
	writeOpenAIError(c, http.StatusBadGateway, msg)
}

// proxyOnce 向单个渠道发起一次代理
func (h *ProxyHandler) proxyOnce(
	c *gin.Context, ch *model.Channel, path string,
	body []byte, meta requestMeta, startTime time.Time, akc *middleware.ApiKeyContext,
) error {
	adapter := channel.NewAdapter(ch.Type)
	if !adapter.IsImplemented() {
		return &proxyError{status: http.StatusBadRequest, message: fmt.Sprintf("渠道类型 %s 暂未实现", ch.Type), retryable: true}
	}
	if !adapter.SupportsPath(path) {
		return &proxyError{status: http.StatusBadRequest, message: fmt.Sprintf("渠道类型 %s 不支持该接口", ch.Type), retryable: true}
	}

	upstreamBody, err := adapter.ConvertRequest(ch, path, body)
	if err != nil {
		return &proxyError{status: http.StatusBadRequest, message: "请求格式转换失败: " + err.Error(), retryable: false}
	}
	targetURL, err := adapter.BuildURL(ch, path)
	if err != nil {
		return &proxyError{status: http.StatusBadRequest, message: err.Error(), retryable: true}
	}

	headers := adapter.BuildHeaders(ch)

	ctx, cancel := context.WithTimeout(c.Request.Context(), upstreamTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, strings.NewReader(string(upstreamBody)))
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("请求上游失败: %w", err)
	}

	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		errBody, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(errBody))
		if pe := errorFromBody(errBody); pe != "" {
			msg = pe
		}
		return &proxyError{
			status:    resp.StatusCode,
			message:   msg,
			body:      errBody,
			retryable: resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500,
		}
	}

	if meta.Stream {
		return h.relayStream(c, resp, adapter, meta.Model, body, ch, startTime, akc)
	}
	return h.relayNormal(c, resp, adapter, path, meta.Model, body, ch, startTime, akc)
}

// relayNormal 非流式响应
func (h *ProxyHandler) relayNormal(
	c *gin.Context, resp *http.Response, adapter channel.Adapter,
	path, modelName string, reqBody []byte, ch *model.Channel,
	startTime time.Time, akc *middleware.ApiKeyContext,
) error {
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("读取上游响应失败: %w", err)
	}

	converted, err := adapter.ConvertResponse(path, respBody)
	if err != nil {
		return &proxyError{status: http.StatusBadGateway, message: "响应格式转换失败: " + err.Error(), retryable: true}
	}

	usage := channel.ParseOpenAIUsage(converted)
	if usage.IsZero() {
		usage = channel.TokenUsage{
			PromptTokens:     channel.EstimatePromptTokens(reqBody),
			CompletionTokens: channel.EstimateCompletionTokensFromResponse(converted),
		}
		usage.Normalize()
	}

	totalTime := int(time.Since(startTime).Milliseconds())
	h.logUsage(akc, ch, modelName, usage, http.StatusOK, "", totalTime)

	c.Data(http.StatusOK, "application/json", converted)
	return nil
}

// relayStream 流式（SSE）响应
func (h *ProxyHandler) relayStream(
	c *gin.Context, resp *http.Response, adapter channel.Adapter,
	modelName string, reqBody []byte, ch *model.Channel,
	startTime time.Time, akc *middleware.ApiKeyContext,
) error {
	defer resp.Body.Close()

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)

	converter := adapter.NewStreamConverter(modelName)
	reader := bufio.NewReaderSize(resp.Body, 64*1024)

	var block strings.Builder
	flushBlock := func() bool {
		raw := strings.TrimRight(block.String(), "\n")
		block.Reset()
		if strings.TrimSpace(raw) == "" {
			return true
		}
		for _, out := range converter.ConvertEvent([]byte(raw)) {
			if !writeSSE(c, out) {
				return false
			}
		}
		return true
	}

	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if trimmed == "" {
				if !flushBlock() {
					return nil
				}
			} else {
				block.WriteString(trimmed)
				block.WriteString("\n")
			}
		}
		if err != nil {
			// 上游结束或客户端断开：先处理残留块
			flushBlock()
			break
		}
	}

	for _, out := range converter.Finish() {
		if !writeSSE(c, out) {
			break
		}
	}

	usage := converter.Usage()
	if usage.IsZero() {
		usage = channel.TokenUsage{
			PromptTokens:     channel.EstimatePromptTokens(reqBody),
			CompletionTokens: channel.EstimateTextTokens(converter.Text()),
		}
		usage.Normalize()
	}

	totalTime := int(time.Since(startTime).Milliseconds())
	h.logUsage(akc, ch, modelName, usage, http.StatusOK, "", totalTime)
	return nil
}

// ============================================================================
// 辅助函数
// ============================================================================

func writeSSE(c *gin.Context, payload []byte) bool {
	if _, err := fmt.Fprintf(c.Writer, "%s\n\n", payload); err != nil {
		return false
	}
	c.Writer.Flush()
	return true
}

func modelAllowed(filter string, modelName string) bool {
	if strings.TrimSpace(filter) == "" {
		return true
	}
	var allowed []string
	if err := json.Unmarshal([]byte(filter), &allowed); err != nil {
		return true // 配置非法时不阻断，交由管理员修正
	}
	if len(allowed) == 0 {
		return true
	}
	for _, m := range allowed {
		if m == modelName {
			return true
		}
	}
	return false
}

// logUsage 记录成功的调用并扣费（异步）
func (h *ProxyHandler) logUsage(
	akc *middleware.ApiKeyContext, ch *model.Channel, modelName string,
	usage channel.TokenUsage, status int, errMsg string, totalTime int,
) {
	keyID, userID, channelID, channelName := uint(0), uint(0), uint(0), ""
	if akc != nil && akc.ApiKey != nil {
		keyID = akc.ApiKey.ID
	}
	if akc != nil && akc.User != nil {
		userID = akc.User.ID
	}
	if ch != nil {
		channelID = ch.ID
		channelName = ch.Name
	}

	go h.billing.DeductAndLog(
		keyID, userID, channelID, channelName, modelName,
		usage.PromptTokens, usage.CompletionTokens,
		status, errMsg, totalTime,
	)
}

// logFailure 记录失败调用（不扣费）
func (h *ProxyHandler) logFailure(
	akc *middleware.ApiKeyContext, ch *model.Channel, modelName string,
	startTime time.Time, status int, errMsg string,
) {
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}
	h.logUsage(akc, ch, modelName, channel.TokenUsage{}, status, errMsg, int(time.Since(startTime).Milliseconds()))
}

func errorFromBody(body []byte) string {
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}
	if payload.Error.Message != "" {
		return payload.Error.Message
	}
	return payload.Message
}

func writeOpenAIError(c *gin.Context, status int, message string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": message,
			"type":    "invalid_request_error",
			"param":   nil,
			"code":    nil,
		},
	})
}

// ============================================================================
// 模型列表
// ============================================================================

func (h *ProxyHandler) ListModels(c *gin.Context) {
	models, err := h.channelRepo.ListModels()
	if err != nil {
		writeOpenAIError(c, http.StatusInternalServerError, "获取模型列表失败")
		return
	}

	seen := map[string]bool{}
	data := make([]gin.H, 0, len(models))
	for _, m := range models {
		if seen[m.ModelName] {
			continue
		}
		seen[m.ModelName] = true
		data = append(data, gin.H{
			"id":       m.ModelName,
			"object":   "model",
			"created":  0,
			"owned_by": "simple-maas",
		})
	}
	c.JSON(http.StatusOK, gin.H{"object": "list", "data": data})
}

func (h *ProxyHandler) RetrieveModel(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"id":       c.Param("model"),
		"object":   "model",
		"created":  0,
		"owned_by": "simple-maas",
	})
}
