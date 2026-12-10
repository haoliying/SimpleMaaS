package channel

import (
	"encoding/json"
	"fmt"
	"strings"
)

// TokenUsage Token 用量
type TokenUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Normalize 补齐 TotalTokens
func (u *TokenUsage) Normalize() {
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}
}

// IsZero 是否没有拿到任何用量
func (u TokenUsage) IsZero() bool {
	return u.PromptTokens == 0 && u.CompletionTokens == 0
}

// EstimateTextTokens 粗略估算文本 token 数：
// CJK 字符按 1 token/字，其他字符按 4 字符/token。
func EstimateTextTokens(s string) int {
	if s == "" {
		return 0
	}
	cjk, other := 0, 0
	for _, r := range s {
		switch {
		case r >= 0x4E00 && r <= 0x9FFF, // 中日韩统一表意文字
			r >= 0x3040 && r <= 0x30FF, // 日文假名
			r >= 0xAC00 && r <= 0xD7AF, // 韩文
			r >= 0x3000 && r <= 0x303F: // CJK 标点
			cjk++
		default:
			other++
		}
	}
	tokens := cjk + (other+3)/4
	if tokens == 0 {
		tokens = 1
	}
	return tokens
}

// EstimatePromptTokens 从 OpenAI 格式请求体中估算 prompt tokens
func EstimatePromptTokens(body []byte) int {
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Prompt interface{} `json:"prompt"`
		System string      `json:"system"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return EstimateTextTokens(string(body))
	}

	total := 0
	for _, m := range req.Messages {
		total += 4 // 每条消息的角色与分隔符开销
		total += estimateContentTokens(m.Content)
	}
	if req.System != "" {
		total += EstimateTextTokens(req.System)
	}
	if req.Prompt != nil {
		if s, ok := req.Prompt.(string); ok {
			total += EstimateTextTokens(s)
		}
	}
	return total
}

// estimateContentTokens 处理 string / 多模态数组两种 content
func estimateContentTokens(raw json.RawMessage) int {
	if len(raw) == 0 {
		return 0
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return EstimateTextTokens(s)
	}

	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		total := 0
		for _, p := range parts {
			if p.Type == "text" {
				total += EstimateTextTokens(p.Text)
			} else if p.Type == "image_url" {
				total += 85 // 图片按低分辨率粗略折算
			}
		}
		return total
	}
	return EstimateTextTokens(string(raw))
}

// ParseOpenAIUsage 从非流式 OpenAI 响应中解析 usage
func ParseOpenAIUsage(body []byte) TokenUsage {
	var resp struct {
		Usage *TokenUsage `json:"usage"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Usage == nil {
		return TokenUsage{}
	}
	resp.Usage.Normalize()
	return *resp.Usage
}

// EstimateCompletionTokensFromResponse 在上游未返回 usage 时，从响应内容估算 completion tokens
func EstimateCompletionTokensFromResponse(body []byte) int {
	var resp struct {
		Choices []struct {
			Message struct {
				Content   interface{} `json:"content"`
				ToolCalls []struct {
					Function struct {
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			Text string `json:"text"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0
	}

	total := 0
	for _, ch := range resp.Choices {
		if s, ok := ch.Message.Content.(string); ok {
			total += EstimateTextTokens(s)
		} else if ch.Message.Content != nil {
			raw, _ := json.Marshal(ch.Message.Content)
			total += EstimateTextTokens(string(raw))
		}
		if ch.Text != "" {
			total += EstimateTextTokens(ch.Text)
		}
		for _, tc := range ch.Message.ToolCalls {
			total += EstimateTextTokens(tc.Function.Arguments)
		}
	}
	return total
}

// InjectStreamUsage 为 OpenAI 兼容渠道注入 stream_options.include_usage，
// 保证流式响应最后一个 chunk 带 usage，从而可以精确计费。
func InjectStreamUsage(body []byte) []byte {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	var stream bool
	if raw, ok := m["stream"]; ok {
		_ = json.Unmarshal(raw, &stream)
	}
	if !stream {
		return body
	}

	var opts map[string]interface{}
	if raw, ok := m["stream_options"]; ok {
		_ = json.Unmarshal(raw, &opts)
	}
	if opts == nil {
		opts = map[string]interface{}{}
	}
	opts["include_usage"] = true
	optsJSON, err := json.Marshal(opts)
	if err != nil {
		return body
	}
	m["stream_options"] = optsJSON

	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// SplitSSEBlocks 按空行切分 SSE 事件块（返回内容不含结尾空行）
func SplitSSEBlocks(data []byte) [][]byte {
	normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
	rawBlocks := strings.Split(normalized, "\n\n")
	blocks := make([][]byte, 0, len(rawBlocks))
	for _, b := range rawBlocks {
		b = strings.TrimRight(b, "\n")
		if strings.TrimSpace(b) == "" {
			continue
		}
		blocks = append(blocks, []byte(b))
	}
	return blocks
}

// sseEventName 提取 "event: xxx"
func sseEventName(block []byte) string {
	for _, line := range strings.Split(string(block), "\n") {
		if strings.HasPrefix(line, "event:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
	}
	return ""
}

// sseData 提取 data 行内容（多行 data 以 \n 连接）
func sseData(block []byte) string {
	var parts []string
	for _, line := range strings.Split(string(block), "\n") {
		if strings.HasPrefix(line, "data:") {
			parts = append(parts, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	return strings.Join(parts, "\n")
}

// errorFromJSON 尝试从上游错误响应中提取可读信息
func errorFromJSON(body []byte) error {
	var payload struct {
		Error struct {
			Message string      `json:"message"`
			Type    string      `json:"type"`
			Code    interface{} `json:"code"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}
	if payload.Error.Message != "" {
		return fmt.Errorf("%s", payload.Error.Message)
	}
	if payload.Message != "" {
		return fmt.Errorf("%s", payload.Message)
	}
	return nil
}
