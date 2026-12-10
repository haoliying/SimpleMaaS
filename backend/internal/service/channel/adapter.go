package channel

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/maas-platform/backend/internal/model"
)

// Adapter 渠道适配器：负责把统一的 OpenAI 请求映射到上游渠道，并把响应映射回来
type Adapter interface {
	// Name 渠道类型名
	Name() string
	// PathFor 把统一路径映射为上游路径（如 Claude 的 chat/completions → /v1/messages）
	PathFor(path string) string
	// BuildURL 构造完整上游 URL
	BuildURL(ch *model.Channel, path string) (string, error)
	// BuildHeaders 构造上游请求头
	BuildHeaders(ch *model.Channel) map[string]string
	// ConvertRequest 把 OpenAI 请求体转换为上游请求体
	ConvertRequest(ch *model.Channel, path string, body []byte) ([]byte, error)
	// ConvertResponse 把上游非流式响应转换为 OpenAI 响应
	ConvertResponse(path string, body []byte) ([]byte, error)
	// NewStreamConverter 创建流式响应转换器
	NewStreamConverter(modelName string) StreamConverter
	// SupportsPath 是否支持某个统一路径
	SupportsPath(path string) bool
	// IsImplemented 是否已实现
	IsImplemented() bool
}

// StreamConverter 流式响应转换器：把上游 SSE 事件逐条转换为 OpenAI SSE 事件
type StreamConverter interface {
	// ConvertEvent 转换一个上游事件块，返回 0..n 个待下发的 SSE 块（不含结尾空行）
	ConvertEvent(event []byte) [][]byte
	// Finish 流结束时的收尾事件（如 finish_reason + [DONE]）
	Finish() [][]byte
	// Usage 已解析到的用量
	Usage() TokenUsage
	// Text 已累积的助手文本（用于用量估算兜底）
	Text() string
}

// NewAdapter 根据渠道类型返回适配器
func NewAdapter(channelType model.ChannelType) Adapter {
	switch channelType {
	case model.ChannelTypeOpenAI, model.ChannelTypeCustom, model.ChannelTypeGroq,
		model.ChannelTypeMistral, model.ChannelTypeDeepSeek, model.ChannelTypeKimi,
		model.ChannelTypeDoubao, model.ChannelTypeGLM:
		return &openAIAdapter{name: string(channelType), defaultBase: "https://api.openai.com"}
	case model.ChannelTypeQwen:
		return &openAIAdapter{name: string(channelType), defaultBase: "https://dashscope.aliyuncs.com", basePath: "/compatible-mode/v1"}
	case model.ChannelTypeGemini:
		return &openAIAdapter{name: string(channelType), defaultBase: "https://generativelanguage.googleapis.com", basePath: "/v1beta/openai"}
	case model.ChannelTypeERNIE:
		return &openAIAdapter{name: string(channelType), defaultBase: "https://qianfan.baidubce.com", basePath: "/v2"}
	case model.ChannelTypeAzure:
		return &azureAdapter{}
	case model.ChannelTypeClaude:
		return &claudeAdapter{}
	case model.ChannelTypeBedrock:
		return &unsupportedAdapter{name: string(channelType)}
	default:
		return &openAIAdapter{name: "custom", defaultBase: "https://api.openai.com"}
	}
}

// ============================================================================
// OpenAI 兼容适配器：直接透传，仅做 stream_options 注入
// ============================================================================

type openAIAdapter struct {
	name        string
	defaultBase string
	basePath    string // 渠道要求的路径前缀，如 /compatible-mode/v1
}

func (a *openAIAdapter) Name() string { return a.name }

func (a *openAIAdapter) PathFor(path string) string { return path }

func (a *openAIAdapter) BuildURL(ch *model.Channel, path string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(ch.BaseURL), "/")
	if base == "" {
		base = a.defaultBase
	}
	if a.basePath != "" && !strings.HasSuffix(base, a.basePath) {
		base += a.basePath
	}
	return base + path, nil
}

func (a *openAIAdapter) BuildHeaders(ch *model.Channel) map[string]string {
	return map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + ch.APIKey,
	}
}

func (a *openAIAdapter) ConvertRequest(ch *model.Channel, path string, body []byte) ([]byte, error) {
	return InjectStreamUsage(body), nil
}

func (a *openAIAdapter) ConvertResponse(path string, body []byte) ([]byte, error) {
	return body, nil
}

func (a *openAIAdapter) NewStreamConverter(modelName string) StreamConverter {
	return &openAIStreamConverter{}
}

func (a *openAIAdapter) SupportsPath(path string) bool { return true }

func (a *openAIAdapter) IsImplemented() bool { return true }

// ============================================================================
// Azure OpenAI 适配器
// ============================================================================

type azureAdapter struct{}

const azureAPIVersion = "2024-10-21"

func (a *azureAdapter) Name() string { return "azure" }

func (a *azureAdapter) PathFor(path string) string { return strings.TrimPrefix(path, "/v1") }

func (a *azureAdapter) BuildURL(ch *model.Channel, path string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(ch.BaseURL), "/")
	if base == "" {
		return "", fmt.Errorf("Azure 渠道必须在 Base URL 中配置资源地址与 deployment，例如 https://xxx.openai.azure.com/openai/deployments/gpt-4o")
	}
	return base + a.PathFor(path) + "?api-version=" + azureAPIVersion, nil
}

func (a *azureAdapter) BuildHeaders(ch *model.Channel) map[string]string {
	return map[string]string{
		"Content-Type": "application/json",
		"api-key":      ch.APIKey,
	}
}

func (a *azureAdapter) ConvertRequest(ch *model.Channel, path string, body []byte) ([]byte, error) {
	return body, nil
}

func (a *azureAdapter) ConvertResponse(path string, body []byte) ([]byte, error) {
	return body, nil
}

func (a *azureAdapter) NewStreamConverter(modelName string) StreamConverter {
	return &openAIStreamConverter{}
}

func (a *azureAdapter) SupportsPath(path string) bool { return true }

func (a *azureAdapter) IsImplemented() bool { return true }

// ============================================================================
// Claude（Anthropic Messages API）适配器
// ============================================================================

type claudeAdapter struct{}

const defaultClaudeBase = "https://api.anthropic.com"

func (a *claudeAdapter) Name() string { return "claude" }

func (a *claudeAdapter) PathFor(path string) string {
	if strings.Contains(path, "chat/completions") {
		return "/v1/messages"
	}
	return path
}

func (a *claudeAdapter) BuildURL(ch *model.Channel, path string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(ch.BaseURL), "/")
	if base == "" {
		base = defaultClaudeBase
	}
	return base + a.PathFor(path), nil
}

func (a *claudeAdapter) BuildHeaders(ch *model.Channel) map[string]string {
	return map[string]string{
		"Content-Type":      "application/json",
		"x-api-key":         ch.APIKey,
		"anthropic-version": "2023-06-01",
	}
}

func (a *claudeAdapter) SupportsPath(path string) bool {
	return strings.Contains(path, "chat/completions")
}

func (a *claudeAdapter) IsImplemented() bool { return true }

func (a *claudeAdapter) ConvertRequest(ch *model.Channel, path string, body []byte) ([]byte, error) {
	return convertOpenAIToClaude(body)
}

func (a *claudeAdapter) NewStreamConverter(modelName string) StreamConverter {
	return newClaudeStreamConverter(modelName)
}

// ---- 请求转换 ----

type openAIChatRequest struct {
	Model       string          `json:"model"`
	Messages    []openAIMessage `json:"messages"`
	MaxTokens   int             `json:"max_tokens"`
	Temperature *float64        `json:"temperature"`
	TopP        *float64        `json:"top_p"`
	Stop        interface{}     `json:"stop"`
	Stream      bool            `json:"stream"`
	Tools       []openAITool    `json:"tools"`
	ToolChoice  interface{}     `json:"tool_choice"`
}

type openAIMessage struct {
	Role       string           `json:"role"`
	Content    json.RawMessage  `json:"content"`
	ToolCalls  []openAIToolCall `json:"tool_calls"`
	ToolCallID string           `json:"tool_call_id"`
	Name       string           `json:"name"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

func convertOpenAIToClaude(body []byte) ([]byte, error) {
	var req openAIChatRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("解析 OpenAI 请求失败: %w", err)
	}

	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}

	var systemParts []string
	var messages []map[string]interface{}
	budget := &imageBudget{}

	for _, m := range req.Messages {
		switch m.Role {
		case "system", "developer":
			systemParts = append(systemParts, rawContentToText(m.Content))
		case "tool":
			content, err := convertToolResultContent(m.Content, budget)
			if err != nil {
				return nil, err
			}
			block := map[string]interface{}{
				"type":        "tool_result",
				"tool_use_id": m.ToolCallID,
				"content":     content,
			}
			messages = appendMergedMessage(messages, "user", []interface{}{block})
		case "assistant":
			blocks, err := convertOpenAIContent(m.Content, budget, false)
			if err != nil {
				return nil, err
			}
			for _, tc := range m.ToolCalls {
				var input interface{}
				if tc.Function.Arguments != "" {
					_ = json.Unmarshal([]byte(tc.Function.Arguments), &input)
				}
				if input == nil {
					input = map[string]interface{}{}
				}
				blocks = append(blocks, map[string]interface{}{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Function.Name,
					"input": input,
				})
			}
			messages = appendMergedMessage(messages, "assistant", blocks)
		default: // user
			blocks, err := convertOpenAIContent(m.Content, budget, true)
			if err != nil {
				return nil, err
			}
			messages = appendMergedMessage(messages, "user", blocks)
		}
	}

	// Claude 要求首条消息为 user
	if len(messages) > 0 && messages[0]["role"] == "assistant" {
		messages = append([]map[string]interface{}{{"role": "user", "content": []interface{}{map[string]interface{}{"type": "text", "text": "Continue."}}}}, messages...)
	}
	if len(messages) == 0 {
		messages = []map[string]interface{}{{"role": "user", "content": []interface{}{map[string]interface{}{"type": "text", "text": "Hello"}}}}
	}

	claudeReq := map[string]interface{}{
		"model":      req.Model,
		"max_tokens": maxTokens,
		"messages":   messages,
		"stream":     req.Stream,
	}
	if len(systemParts) > 0 {
		claudeReq["system"] = strings.Join(systemParts, "\n\n")
	}
	if req.Temperature != nil {
		claudeReq["temperature"] = *req.Temperature
	}
	if req.TopP != nil {
		claudeReq["top_p"] = *req.TopP
	}
	if stop := normalizeStop(req.Stop); stop != nil {
		claudeReq["stop_sequences"] = stop
	}

	// tools
	if len(req.Tools) > 0 {
		var tools []map[string]interface{}
		for _, t := range req.Tools {
			schema := t.Function.Parameters
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			tools = append(tools, map[string]interface{}{
				"name":         t.Function.Name,
				"description":  t.Function.Description,
				"input_schema": schema,
			})
		}
		claudeReq["tools"] = tools
		if tc := convertToolChoice(req.ToolChoice); tc != nil {
			claudeReq["tool_choice"] = tc
		}
	}

	return json.Marshal(claudeReq)
}

// appendMergedMessage 追加消息，相邻同角色消息合并（Claude 要求 user/assistant 交替）
func appendMergedMessage(messages []map[string]interface{}, role string, blocks []interface{}) []map[string]interface{} {
	if len(blocks) == 0 {
		return messages
	}
	if n := len(messages); n > 0 && messages[n-1]["role"] == role {
		prev, _ := messages[n-1]["content"].([]interface{})
		messages[n-1]["content"] = append(prev, blocks...)
		return messages
	}
	return append(messages, map[string]interface{}{"role": role, "content": blocks})
}

// imageBudget 限制单次请求的图片数量（Anthropic 上限 100 张）
type imageBudget struct {
	count int
}

const (
	maxClaudeImages    = 100
	maxClaudeImageSize = 5 * 1024 * 1024 // 5MB，Anthropic 单图 base64 解码后上限
)

func (b *imageBudget) take() error {
	if b.count >= maxClaudeImages {
		return fmt.Errorf("单次请求最多支持 %d 张图片", maxClaudeImages)
	}
	b.count++
	return nil
}

// claudeMediaTypes Anthropic 支持的图片格式
var claudeMediaTypes = map[string]string{
	"image/jpeg": "image/jpeg",
	"image/jpg":  "image/jpeg",
	"image/png":  "image/png",
	"image/gif":  "image/gif",
	"image/webp": "image/webp",
}

// convertOpenAIContent 把 OpenAI content（字符串或分块数组）转换为 Claude content blocks
// allowImages=false 时（如 assistant 消息）遇到图片分块直接报错
func convertOpenAIContent(raw json.RawMessage, budget *imageBudget, allowImages bool) ([]interface{}, error) {
	if len(raw) == 0 {
		return []interface{}{}, nil
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if strings.TrimSpace(s) == "" {
			return []interface{}{}, nil
		}
		return []interface{}{map[string]interface{}{"type": "text", "text": s}}, nil
	}

	var parts []struct {
		Type     string          `json:"type"`
		Text     string          `json:"text"`
		ImageURL json.RawMessage `json:"image_url"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return nil, fmt.Errorf("不支持的 content 格式")
	}

	blocks := make([]interface{}, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case "text":
			// Claude 不接受空文本块
			if strings.TrimSpace(p.Text) == "" {
				continue
			}
			blocks = append(blocks, map[string]interface{}{"type": "text", "text": p.Text})
		case "image_url":
			if !allowImages {
				return nil, fmt.Errorf("Claude 不支持 assistant 消息中的图片分块")
			}
			url, err := parseImageURLPart(p.ImageURL)
			if err != nil {
				return nil, err
			}
			if err := budget.take(); err != nil {
				return nil, err
			}
			block, err := convertImagePart(url)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, block)
		default:
			// 未知分块类型（如 input_audio）忽略，保证向前兼容
		}
	}
	return blocks, nil
}

// parseImageURLPart 兼容 image_url 为对象 {"url":"..."} 或直接字符串两种写法
func parseImageURLPart(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("图片分块缺少 image_url")
	}

	var obj struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil && obj.URL != "" {
		return obj.URL, nil
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil && s != "" {
		return s, nil
	}
	return "", fmt.Errorf("图片分块缺少有效的 image_url.url")
}

// convertImagePart 把图片地址转换为 Anthropic image block：
//   - data URL → base64 source（校验格式、解码有效性、大小）
//   - http(s) URL → url source
func convertImagePart(url string) (map[string]interface{}, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil, fmt.Errorf("图片地址为空")
	}

	if strings.HasPrefix(url, "data:") {
		rest := strings.TrimPrefix(url, "data:")
		semicolon := strings.Index(rest, ";")
		comma := strings.Index(rest, ",")
		if semicolon < 0 || comma < 0 || comma < semicolon {
			return nil, fmt.Errorf("无法解析图片 data URL")
		}

		mediaType := strings.ToLower(strings.TrimSpace(rest[:semicolon]))
		normalized, ok := claudeMediaTypes[mediaType]
		if !ok {
			return nil, fmt.Errorf("Claude 不支持的图片格式 %q，仅支持 jpeg/png/gif/webp", mediaType)
		}
		if !strings.Contains(strings.ToLower(rest[semicolon:comma]), "base64") {
			return nil, fmt.Errorf("图片 data URL 必须使用 base64 编码")
		}

		data := sanitizeBase64(rest[comma+1:])
		if data == "" {
			return nil, fmt.Errorf("图片 base64 内容为空")
		}
		decoded, err := decodeBase64(data)
		if err != nil {
			return nil, fmt.Errorf("图片 base64 解码失败: %w", err)
		}
		if len(decoded) > maxClaudeImageSize {
			return nil, fmt.Errorf("单张图片超过 5MB 限制（当前 %.1fMB）", float64(len(decoded))/1024/1024)
		}

		return map[string]interface{}{
			"type": "image",
			"source": map[string]interface{}{
				"type":       "base64",
				"media_type": normalized,
				"data":       data,
			},
		}, nil
	}

	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, fmt.Errorf("图片地址必须是 http(s) URL 或 data URL")
	}
	return map[string]interface{}{
		"type": "image",
		"source": map[string]interface{}{
			"type": "url",
			"url":  url,
		},
	}, nil
}

// sanitizeBase64 去掉 base64 中的空白字符（换行、空格等）
func sanitizeBase64(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\n', '\r', '\t':
			return -1
		}
		return r
	}, s)
}

// decodeBase64 兼容带/不带 padding 的 base64
func decodeBase64(s string) ([]byte, error) {
	if data, err := base64.StdEncoding.DecodeString(s); err == nil {
		return data, nil
	}
	return base64.RawStdEncoding.DecodeString(s)
}

// convertToolResultContent 转换 tool 消息内容：字符串直接透传，数组则转为 Claude blocks（支持图片）
func convertToolResultContent(raw json.RawMessage, budget *imageBudget) (interface{}, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, nil
	}
	blocks, err := convertOpenAIContent(raw, budget, true)
	if err != nil {
		return nil, err
	}
	if len(blocks) == 0 {
		return "", nil
	}
	return blocks, nil
}

func rawContentToText(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var sb strings.Builder
		for _, p := range parts {
			if p.Type == "text" {
				sb.WriteString(p.Text)
			}
		}
		return sb.String()
	}
	return string(raw)
}

func normalizeStop(stop interface{}) []string {
	switch v := stop.(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []interface{}:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func convertToolChoice(choice interface{}) map[string]interface{} {
	switch v := choice.(type) {
	case string:
		switch v {
		case "auto":
			return map[string]interface{}{"type": "auto"}
		case "required":
			return map[string]interface{}{"type": "any"}
		case "none":
			return map[string]interface{}{"type": "auto"}
		}
	case map[string]interface{}:
		if fn, ok := v["function"].(map[string]interface{}); ok {
			if name, ok := fn["name"].(string); ok {
				return map[string]interface{}{"type": "tool", "name": name}
			}
		}
	}
	return nil
}

// ---- 非流式响应转换 ----

type claudeResponse struct {
	ID         string `json:"id"`
	Model      string `json:"model"`
	Role       string `json:"role"`
	StopReason string `json:"stop_reason"`
	Content    []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

func (a *claudeAdapter) ConvertResponse(path string, body []byte) ([]byte, error) {
	var resp claudeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("解析 Claude 响应失败: %w", err)
	}

	var textParts []string
	var toolCalls []map[string]interface{}
	for _, c := range resp.Content {
		switch c.Type {
		case "text":
			textParts = append(textParts, c.Text)
		case "tool_use":
			args := "{}"
			if len(c.Input) > 0 {
				args = string(c.Input)
			}
			toolCalls = append(toolCalls, map[string]interface{}{
				"id":   c.ID,
				"type": "function",
				"function": map[string]interface{}{
					"name":      c.Name,
					"arguments": args,
				},
			})
		}
	}

	message := map[string]interface{}{
		"role":    "assistant",
		"content": strings.Join(textParts, ""),
	}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
		if message["content"] == "" {
			message["content"] = nil
		}
	}

	usage := TokenUsage{
		PromptTokens:     resp.Usage.InputTokens,
		CompletionTokens: resp.Usage.OutputTokens,
		TotalTokens:      resp.Usage.InputTokens + resp.Usage.OutputTokens,
	}

	openaiResp := map[string]interface{}{
		"id":      "chatcmpl-" + strings.TrimPrefix(resp.ID, "msg_"),
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   resp.Model,
		"choices": []map[string]interface{}{
			{
				"index":         0,
				"message":       message,
				"finish_reason": mapClaudeStopReason(resp.StopReason),
			},
		},
		"usage": map[string]int{
			"prompt_tokens":     usage.PromptTokens,
			"completion_tokens": usage.CompletionTokens,
			"total_tokens":      usage.TotalTokens,
		},
	}
	return json.Marshal(openaiResp)
}

func mapClaudeStopReason(reason string) string {
	switch reason {
	case "end_turn", "stop_sequence":
		return "stop"
	case "max_tokens":
		return "length"
	case "tool_use":
		return "tool_calls"
	default:
		if reason == "" {
			return "stop"
		}
		return reason
	}
}

// ============================================================================
// 未实现渠道（Bedrock 等）：明确报错，避免静默返回错误格式
// ============================================================================

type unsupportedAdapter struct{ name string }

func (a *unsupportedAdapter) Name() string { return a.name }

func (a *unsupportedAdapter) PathFor(path string) string { return path }

func (a *unsupportedAdapter) BuildURL(ch *model.Channel, path string) (string, error) {
	return "", fmt.Errorf("渠道类型 %s 暂未实现，请改用 OpenAI 兼容方式接入", a.name)
}

func (a *unsupportedAdapter) BuildHeaders(ch *model.Channel) map[string]string { return nil }

func (a *unsupportedAdapter) ConvertRequest(ch *model.Channel, path string, body []byte) ([]byte, error) {
	return nil, fmt.Errorf("渠道类型 %s 暂未实现", a.name)
}

func (a *unsupportedAdapter) ConvertResponse(path string, body []byte) ([]byte, error) {
	return nil, fmt.Errorf("渠道类型 %s 暂未实现", a.name)
}

func (a *unsupportedAdapter) NewStreamConverter(modelName string) StreamConverter {
	return &openAIStreamConverter{}
}

func (a *unsupportedAdapter) SupportsPath(path string) bool { return false }

func (a *unsupportedAdapter) IsImplemented() bool { return false }

// ============================================================================
// 辅助：健康检查
// ============================================================================

// TestChannelConnection 测试渠道连通性
func TestChannelConnection(ch *model.Channel) error {
	adapter := NewAdapter(ch.Type)
	if !adapter.IsImplemented() {
		return fmt.Errorf("渠道类型 %s 暂未实现", ch.Type)
	}

	url, err := adapter.BuildURL(ch, "/v1/models")
	if err != nil {
		return err
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	for k, v := range adapter.BuildHeaders(ch) {
		req.Header.Set(k, v)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	// Claude 不支持 /v1/models，401/404 也说明网络与鉴权头已正确送达
	if resp.StatusCode >= 500 {
		return fmt.Errorf("渠道返回 %d", resp.StatusCode)
	}
	return nil
}
