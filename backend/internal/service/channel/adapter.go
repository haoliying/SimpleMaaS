package channel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	"github.com/maas-platform/backend/internal/model"
)

// Request 代理请求（已统一为 OpenAI 格式）
type Request struct {
	Path   string            // /v1/chat/completions 等
	Body   []byte            // 原始请求体
	Header map[string]string // 需要透传的 header（不含 Content-Type 等）
	Stream bool              // 是否 SSE 流式
}

// ResponseInfo 代理响应的元数据（用于计费/日志）
type ResponseInfo struct {
	StatusCode      int
	PromptTokens    int
	CompletionTokens int
	TotalTokens     int
	TotalTime       time.Duration
	Stream          bool
}

// Adapter 渠道适配器接口
type Adapter interface {
	// Name 渠道类型名
	Name() model.ChannelType
	// BuildURL 根据渠道配置和请求路径构造完整 URL
	BuildURL(ch *model.Channel, path string) string
	// BuildHeaders 构造目标渠道的请求头
	BuildHeaders(ch *model.Channel, req *Request) map[string]string
	// ConvertRequestBody 转换请求体（OpenAI 格式 → 目标渠道格式）
	ConvertRequestBody(ch *model.Channel, body []byte) ([]byte, error)
	// ParseResponseTokens 从响应（JSON 或 SSE）中解析 Token 用量
	ParseResponseTokens(respBody []byte, stream bool) (*TokenUsage, error)
	// IsStreamDone 检查 SSE 流是否结束
	IsStreamDone(event []byte) bool
	// ConvertSSEEvent 转换 SSE 事件格式（目标渠道 → OpenAI 格式）
	ConvertSSEEvent(event []byte) []byte
}

// TokenUsage Token 用量
type TokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// NewAdapter 根据渠道类型返回适配器
func NewAdapter(channelType model.ChannelType) Adapter {
	switch channelType {
	case model.ChannelTypeOpenAI, model.ChannelTypeCustom, model.ChannelTypeGroq, model.ChannelTypeMistral:
		return &OpenAICompatibleAdapter{}
	case model.ChannelTypeClaude:
		return &ClaudeAdapter{}
	case model.ChannelTypeGemini:
		return &GeminiAdapter{}
	case model.ChannelTypeAzure:
		return &AzureAdapter{}
	case model.ChannelTypeQwen:
		return &OpenAICompatibleAdapter{BasePath: "/compatible-mode/v1"}
	case model.ChannelTypeDeepSeek:
		return &OpenAICompatibleAdapter{}
	case model.ChannelTypeKimi:
		return &OpenAICompatibleAdapter{}
	case model.ChannelTypeDoubao:
		return &OpenAICompatibleAdapter{}
	case model.ChannelTypeERNIE:
		return &ERNIEAdapter{}
	case model.ChannelTypeGLM:
		return &OpenAICompatibleAdapter{}
	case model.ChannelTypeBedrock:
		return &BedrockAdapter{}
	default:
		return &OpenAICompatibleAdapter{}
	}
}

// ============================================================================
// OpenAICompatibleAdapter —— 直接透传（最通用的适配器）
// ============================================================================

type OpenAICompatibleAdapter struct {
	BasePath string // 有些渠道需要特殊前缀路径
}

func (a *OpenAICompatibleAdapter) Name() model.ChannelType { return "openai_compatible" }

func (a *OpenAICompatibleAdapter) BuildURL(ch *model.Channel, path string) string {
	baseURL := ch.BaseURL
	if baseURL == "" {
		// 默认 OpenAI
		baseURL = "https://api.openai.com"
	}
	// 去掉末尾 /
	baseURL = strings.TrimRight(baseURL, "/")

	fullPath := path
	if a.BasePath != "" {
		fullPath = a.BasePath + path
	}
	return baseURL + fullPath
}

func (a *OpenAICompatibleAdapter) BuildHeaders(ch *model.Channel, req *Request) map[string]string {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + ch.APIKey,
	}
	for k, v := range req.Header {
		headers[k] = v
	}
	return headers
}

func (a *OpenAICompatibleAdapter) ConvertRequestBody(ch *model.Channel, body []byte) ([]byte, error) {
	return body, nil // 直接透传
}

func (a *OpenAICompatibleAdapter) ParseResponseTokens(respBody []byte, stream bool) (*TokenUsage, error) {
	if stream {
		return parseSSETokens(respBody)
	}

	// 非流式：解析 usage 字段
	var resp struct {
		Usage TokenUsage `json:"usage"`
	}
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, err
	}
	return &resp.Usage, nil
}

func (a *OpenAICompatibleAdapter) IsStreamDone(event []byte) bool {
	return string(event) == "[DONE]"
}

func (a *OpenAICompatibleAdapter) ConvertSSEEvent(event []byte) []byte {
	return event // 直接透传
}

// parseSSETokens 从 SSE 累积内容中提取最后一个 usage 块
func parseSSETokens(body []byte) (*TokenUsage, error) {
	// SSE 格式: data: {json}\n\n  ... data: {json} \n\n
	// 最后一个带 usage 的 chunk 就是完整用量
	parts := strings.Split(string(body), "data: ")
	for i := len(parts) - 1; i >= 0; i-- {
		p := strings.TrimSpace(parts[i])
		if p == "" || p == "[DONE]" {
			continue
		}
		var chunk struct {
			Usage *TokenUsage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(p), &chunk); err == nil && chunk.Usage != nil {
			return chunk.Usage, nil
		}
	}
	return &TokenUsage{}, nil
}

// ============================================================================
// ClaudeAdapter —— Anthropic Claude Messages API
// ============================================================================

type ClaudeAdapter struct{}

func (a *ClaudeAdapter) Name() model.ChannelType { return model.ChannelTypeClaude }

func (a *ClaudeAdapter) BuildURL(ch *model.Channel, path string) string {
	base := ch.BaseURL
	if base == "" {
		base = "https://api.anthropic.com"
	}
	base = strings.TrimRight(base, "/")
	// 只支持 chat/completions → messages
	if strings.Contains(path, "chat/completions") {
		return base + "/v1/messages"
	}
	return base + path
}

func (a *ClaudeAdapter) BuildHeaders(ch *model.Channel, req *Request) map[string]string {
	return map[string]string{
		"Content-Type":      "application/json",
		"x-api-key":         ch.APIKey,
		"anthropic-version": "2023-06-01",
	}
}

func (a *ClaudeAdapter) ConvertRequestBody(ch *model.Channel, body []byte) ([]byte, error) {
	// OpenAI Chat → Claude Messages
	var openaiReq struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string      `json:"role"`
			Content interface{} `json:"content"`
		} `json:"messages"`
		MaxTokens int    `json:"max_tokens"`
		Stream    bool   `json:"stream"`
		System    string `json:"system,omitempty"`
		Temperature *float64 `json:"temperature,omitempty"`
	}
	if err := json.Unmarshal(body, &openaiReq); err != nil {
		return nil, err
	}

	claudeReq := map[string]interface{}{
		"model":     openaiReq.Model,
		"max_tokens": func() int {
			if openaiReq.MaxTokens > 0 {
				return openaiReq.MaxTokens
			}
			return 4096
		}(),
		"stream": openaiReq.Stream,
	}

	// 提取 system message
	var messages []map[string]interface{}
	var systemMessage string
	for _, m := range openaiReq.Messages {
		if m.Role == "system" {
			if s, ok := m.Content.(string); ok {
				systemMessage += s
			}
			continue
		}
		// content 可能是 string 或 [{"type":"text","text":"..."}]
		content := m.Content
		if s, ok := content.(string); ok {
			content = []map[string]interface{}{{"type": "text", "text": s}}
		}
		messages = append(messages, map[string]interface{}{
			"role":    m.Role,
			"content": content,
		})
	}

	if systemMessage != "" {
		claudeReq["system"] = systemMessage
	}
	claudeReq["messages"] = messages
	if openaiReq.Temperature != nil {
		claudeReq["temperature"] = *openaiReq.Temperature
	}

	return json.Marshal(claudeReq)
}

func (a *ClaudeAdapter) ParseResponseTokens(respBody []byte, stream bool) (*TokenUsage, error) {
	if stream {
		return parseClaudeSSETokens(respBody)
	}

	var resp struct {
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, err
	}
	return &TokenUsage{
		PromptTokens:     resp.Usage.InputTokens,
		CompletionTokens: resp.Usage.OutputTokens,
		TotalTokens:      resp.Usage.InputTokens + resp.Usage.OutputTokens,
	}, nil
}

func parseClaudeSSETokens(body []byte) (*TokenUsage, error) {
	// 找最后一个 message_delta 事件中的 usage
	parts := strings.Split(string(body), "event: message_delta\n")
	if len(parts) < 2 {
		return &TokenUsage{}, nil
	}
	lastPart := parts[len(parts)-1]
	// 找到 data: {...}
	start := strings.Index(lastPart, "data: ")
	if start == -1 {
		return &TokenUsage{}, nil
	}
	dataStr := lastPart[start+6:]
	// 取第一行
	end := strings.Index(dataStr, "\n")
	if end > 0 {
		dataStr = dataStr[:end]
	}

	var evt struct {
		Usage struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(dataStr), &evt); err != nil {
		return &TokenUsage{}, nil
	}
	return &TokenUsage{
		PromptTokens:     evt.Usage.InputTokens,
		CompletionTokens: evt.Usage.OutputTokens,
		TotalTokens:      evt.Usage.InputTokens + evt.Usage.OutputTokens,
	}, nil
}

func (a *ClaudeAdapter) IsStreamDone(event []byte) bool {
	s := string(event)
	return strings.Contains(s, "event: message_stop") || strings.Contains(s, "event: content_block_stop")
}

func (a *ClaudeAdapter) ConvertSSEEvent(event []byte) []byte {
	// Claude SSE → OpenAI SSE 格式转换比较复杂，
	// MVP 阶段通过代理层做 body 级别的响应转换
	return event
}

// ============================================================================
// AzureAdapter —— Azure OpenAI（特殊路径 + api-key header）
// ============================================================================

type AzureAdapter struct{}

func (a *AzureAdapter) Name() model.ChannelType { return model.ChannelTypeAzure }

func (a *AzureAdapter) BuildURL(ch *model.Channel, path string) string {
	// Azure 格式: https://{resource}.openai.azure.com/openai/deployments/{deployment}/{api}?api-version=xxx
	// MVP: 假设 BaseURL 已经是完整的 Azure endpoint
	base := ch.BaseURL
	if base == "" {
		base = "https://api.openai.com"
	}
	return strings.TrimRight(base, "/") + path + "?api-version=2024-02-15-preview"
}

func (a *AzureAdapter) BuildHeaders(ch *model.Channel, req *Request) map[string]string {
	return map[string]string{
		"Content-Type": "application/json",
		"api-key":      ch.APIKey,
	}
}

func (a *AzureAdapter) ConvertRequestBody(ch *model.Channel, body []byte) ([]byte, error) {
	return body, nil
}

func (a *AzureAdapter) ParseResponseTokens(respBody []byte, stream bool) (*TokenUsage, error) {
	// Azure OpenAI 兼容 OpenAI 响应格式
	return (&OpenAICompatibleAdapter{}).ParseResponseTokens(respBody, stream)
}

func (a *AzureAdapter) IsStreamDone(event []byte) bool {
	return string(event) == "[DONE]"
}

func (a *AzureAdapter) ConvertSSEEvent(event []byte) []byte {
	return event
}

// ============================================================================
// 其他 Adapter（MVP 占位）
// ============================================================================

type GeminiAdapter struct{}

func (a *GeminiAdapter) Name() model.ChannelType { return model.ChannelTypeGemini }
func (a *GeminiAdapter) BuildURL(ch *model.Channel, path string) string {
	return strings.TrimRight(ch.BaseURL, "/") + path
}
func (a *GeminiAdapter) BuildHeaders(ch *model.Channel, req *Request) map[string]string {
	return map[string]string{"Content-Type": "application/json", "x-goog-api-key": ch.APIKey}
}
func (a *GeminiAdapter) ConvertRequestBody(ch *model.Channel, body []byte) ([]byte, error) {
	return body, nil
}
func (a *GeminiAdapter) ParseResponseTokens(b []byte, s bool) (*TokenUsage, error) {
	return &TokenUsage{}, nil
}
func (a *GeminiAdapter) IsStreamDone(e []byte) bool { return false }
func (a *GeminiAdapter) ConvertSSEEvent(e []byte) []byte { return e }

type ERNIEAdapter struct{}

func (a *ERNIEAdapter) Name() model.ChannelType { return model.ChannelTypeERNIE }
func (a *ERNIEAdapter) BuildURL(ch *model.Channel, path string) string {
	return strings.TrimRight(ch.BaseURL, "/") + path
}
func (a *ERNIEAdapter) BuildHeaders(ch *model.Channel, req *Request) map[string]string {
	return map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + ch.APIKey}
}
func (a *ERNIEAdapter) ConvertRequestBody(ch *model.Channel, body []byte) ([]byte, error) {
	return body, nil
}
func (a *ERNIEAdapter) ParseResponseTokens(b []byte, s bool) (*TokenUsage, error) {
	return &TokenUsage{}, nil
}
func (a *ERNIEAdapter) IsStreamDone(e []byte) bool { return false }
func (a *ERNIEAdapter) ConvertSSEEvent(e []byte) []byte { return e }

type BedrockAdapter struct{}

func (a *BedrockAdapter) Name() model.ChannelType { return model.ChannelTypeBedrock }
func (a *BedrockAdapter) BuildURL(ch *model.Channel, path string) string {
	return strings.TrimRight(ch.BaseURL, "/") + path
}
func (a *BedrockAdapter) BuildHeaders(ch *model.Channel, req *Request) map[string]string {
	return map[string]string{"Content-Type": "application/json"}
}
func (a *BedrockAdapter) ConvertRequestBody(ch *model.Channel, body []byte) ([]byte, error) {
	return body, nil
}
func (a *BedrockAdapter) ParseResponseTokens(b []byte, s bool) (*TokenUsage, error) {
	return &TokenUsage{}, nil
}
func (a *BedrockAdapter) IsStreamDone(e []byte) bool { return false }
func (a *BedrockAdapter) ConvertSSEEvent(e []byte) []byte { return e }

// ============================================================================
// 辅助函数：执行实际的 HTTP 代理请求
// ============================================================================

// ProxyRequest 执行代理请求并返回完整响应（非流式用）
func ProxyRequest(ctx context.Context, client *http.Client, targetURL string, method string, headers map[string]string, body []byte) (int, []byte, map[string]string, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, strings.NewReader(string(body)))
	if err != nil {
		return 0, nil, nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, nil, err
	}

	respHeaders := map[string]string{}
	for k, v := range resp.Header {
		if len(v) > 0 {
			respHeaders[k] = v[0]
		}
	}
	return resp.StatusCode, respBody, respHeaders, nil
}

// ProxyStream 请求 SSE 流并返回 Response（流式用）
func ProxyStream(ctx context.Context, client *http.Client, targetURL string, method string, headers map[string]string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	return client.Do(req)
}

// 健康检查：TestChannelConnection 测试渠道是否可用
func TestChannelConnection(ch *model.Channel) error {
	adapter := NewAdapter(ch.Type)
	url := adapter.BuildURL(ch, "/v1/models")
	headers := adapter.BuildHeaders(ch, &Request{})

	client := &http.Client{Timeout: 10 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 500 {
		return fmt.Errorf("channel returned %d", resp.StatusCode)
	}
	log.Printf("[channel] health check for %s (id=%d): status=%d", ch.Name, ch.ID, resp.StatusCode)
	return nil
}

// LogProxyResp 调试用
func LogProxyResp(body []byte, n int) {
	if len(body) > n {
		log.Printf("[proxy] response (truncated): %s...", string(body[:n]))
	} else {
		log.Printf("[proxy] response: %s", string(body))
	}
}

// 使用 httputil.ReverseProxy 的代理辅助（Gin 直接代理用）
func BuildReverseProxy(targetURL string, modifyReq func(*http.Request), modifyResp func(*http.Response) error) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			target, _ := http.NewRequest(req.Method, targetURL, req.Body)
			target.Header = req.Header
			target.URL.Query().Set("api-version", "2024-02-15-preview")
			req.URL.Scheme = target.URL.Scheme
			req.URL.Host = target.URL.Host
			req.URL.Path = target.URL.Path
			req.URL.RawQuery = target.URL.RawQuery
			if modifyReq != nil {
				modifyReq(req)
			}
		},
		ModifyResponse: modifyResp,
	}
}
