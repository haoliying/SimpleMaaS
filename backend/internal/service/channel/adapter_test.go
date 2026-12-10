package channel

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/maas-platform/backend/internal/model"
)

func TestInjectStreamUsage(t *testing.T) {
	in := []byte(`{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	out := InjectStreamUsage(in)

	var m map[string]interface{}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	opts, ok := m["stream_options"].(map[string]interface{})
	if !ok {
		t.Fatalf("stream_options missing: %s", string(out))
	}
	if opts["include_usage"] != true {
		t.Fatalf("include_usage not true: %v", opts)
	}

	// 非流式请求不应被改写
	nonStream := []byte(`{"model":"gpt-4o","messages":[]}`)
	if string(InjectStreamUsage(nonStream)) != string(nonStream) {
		t.Fatal("non-stream body should not be modified")
	}
}

func TestConvertOpenAIToClaude(t *testing.T) {
	req := []byte(`{
		"model":"claude-3-5-sonnet-latest",
		"max_tokens":1024,
		"temperature":0.3,
		"stream":true,
		"messages":[
			{"role":"system","content":"You are helpful."},
			{"role":"user","content":"hello"},
			{"role":"assistant","content":"hi there"},
			{"role":"user","content":[{"type":"text","text":"again"}]}
		],
		"tools":[{"type":"function","function":{"name":"get_weather","description":"weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}],
		"tool_choice":"auto"
	}`)

	out, err := convertOpenAIToClaude(req)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	var claude map[string]interface{}
	if err := json.Unmarshal(out, &claude); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if claude["system"] != "You are helpful." {
		t.Fatalf("system not extracted: %v", claude["system"])
	}
	if claude["max_tokens"].(float64) != 1024 {
		t.Fatalf("max_tokens mismatch: %v", claude["max_tokens"])
	}
	if claude["stream"] != true {
		t.Fatal("stream flag lost")
	}
	tools, ok := claude["tools"].([]interface{})
	if !ok || len(tools) != 1 {
		t.Fatalf("tools mismatch: %v", claude["tools"])
	}
	tool := tools[0].(map[string]interface{})
	if tool["name"] != "get_weather" || tool["input_schema"] == nil {
		t.Fatalf("tool conversion wrong: %v", tool)
	}
	msgs := claude["messages"].([]interface{})
	// system 已抽出，剩余 user/assistant/user 三条且相邻 user 不合并（中间有 assistant）
	if len(msgs) != 3 {
		t.Fatalf("messages count = %d, want 3: %v", len(msgs), msgs)
	}
}

func TestConvertOpenAIToClaudeDefaultMaxTokens(t *testing.T) {
	out, err := convertOpenAIToClaude([]byte(`{"model":"claude","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	var claude map[string]interface{}
	json.Unmarshal(out, &claude)
	if claude["max_tokens"].(float64) != 4096 {
		t.Fatalf("default max_tokens = %v", claude["max_tokens"])
	}
}

func TestClaudeConvertResponse(t *testing.T) {
	body := []byte(`{
		"id":"msg_abc123",
		"model":"claude-3-5-sonnet",
		"role":"assistant",
		"stop_reason":"end_turn",
		"content":[{"type":"text","text":"Hello!"}],
		"usage":{"input_tokens":12,"output_tokens":3}
	}`)
	a := &claudeAdapter{}
	out, err := a.ConvertResponse("/v1/chat/completions", body)
	if err != nil {
		t.Fatalf("convert response: %v", err)
	}

	var resp struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		Choices []struct {
			Message struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage TokenUsage `json:"usage"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Object != "chat.completion" || resp.ID != "chatcmpl-abc123" {
		t.Fatalf("bad header: %+v", resp)
	}
	if resp.Choices[0].Message.Content != "Hello!" || resp.Choices[0].FinishReason != "stop" {
		t.Fatalf("bad choice: %+v", resp.Choices[0])
	}
	if resp.Usage.TotalTokens != 15 || resp.Usage.PromptTokens != 12 {
		t.Fatalf("bad usage: %+v", resp.Usage)
	}
}

func TestClaudeConvertResponseToolUse(t *testing.T) {
	body := []byte(`{
		"id":"msg_1","model":"claude","stop_reason":"tool_use",
		"content":[{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{"city":"Beijing"}}],
		"usage":{"input_tokens":10,"output_tokens":5}
	}`)
	out, err := (&claudeAdapter{}).ConvertResponse("/v1/chat/completions", body)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	var resp struct {
		Choices []struct {
			Message struct {
				Content   interface{} `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
	}
	json.Unmarshal(out, &resp)
	c := resp.Choices[0]
	if c.FinishReason != "tool_calls" {
		t.Fatalf("finish_reason = %s", c.FinishReason)
	}
	if len(c.Message.ToolCalls) != 1 || c.Message.ToolCalls[0].Function.Name != "get_weather" {
		t.Fatalf("tool calls: %+v", c.Message.ToolCalls)
	}
	if !strings.Contains(c.Message.ToolCalls[0].Function.Arguments, "Beijing") {
		t.Fatalf("arguments = %s", c.Message.ToolCalls[0].Function.Arguments)
	}
}

func TestClaudeStreamConverter(t *testing.T) {
	c := newClaudeStreamConverter("claude-3-5-sonnet")

	var outputs []string
	events := []string{
		"event: message_start\ndata: {\"message\":{\"id\":\"msg_x\",\"model\":\"claude-3-5-sonnet\",\"usage\":{\"input_tokens\":20}}}",
		"event: content_block_start\ndata: {\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}",
		"event: content_block_delta\ndata: {\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Hello\"}}",
		"event: content_block_delta\ndata: {\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\" world\"}}",
		"event: message_delta\ndata: {\"delta\":{\"stop_reason\":\"end_turn\"},\"usage\":{\"output_tokens\":2}}",
		"event: message_stop\ndata: {}",
	}
	for _, ev := range events {
		for _, out := range c.ConvertEvent([]byte(ev)) {
			outputs = append(outputs, string(out))
		}
	}

	joined := strings.Join(outputs, "\n")
	if !strings.Contains(joined, `"role":"assistant"`) {
		t.Fatal("role chunk missing")
	}
	if !strings.Contains(joined, "Hello") || !strings.Contains(joined, " world") {
		t.Fatal("text deltas missing")
	}
	if !strings.Contains(joined, `"finish_reason":"stop"`) {
		t.Fatalf("finish chunk missing: %s", joined)
	}
	if outputs[len(outputs)-1] != "data: [DONE]" {
		t.Fatalf("last output = %s", outputs[len(outputs)-1])
	}
	if c.Text() != "Hello world" {
		t.Fatalf("text = %q", c.Text())
	}
	u := c.Usage()
	if u.PromptTokens != 20 || u.CompletionTokens != 2 || u.TotalTokens != 22 {
		t.Fatalf("usage = %+v", u)
	}
}

func TestOpenAIStreamConverter(t *testing.T) {
	c := &openAIStreamConverter{}
	ev := "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}"
	c.ConvertEvent([]byte(ev))
	c.ConvertEvent([]byte("data: {\"choices\":[],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":2,\"total_tokens\":7}}"))
	out := c.ConvertEvent([]byte("data: [DONE]"))

	if len(out) != 1 || string(out[0]) != "data: [DONE]" {
		t.Fatalf("done event: %v", out)
	}
	if c.Usage().TotalTokens != 7 {
		t.Fatalf("usage = %+v", c.Usage())
	}
	if c.Text() != "hi" {
		t.Fatalf("text = %q", c.Text())
	}
	if len(c.Finish()) != 0 {
		t.Fatal("finish should emit nothing after [DONE]")
	}
}

func TestConvertClaudeImageDataURL(t *testing.T) {
	// image/jpg 应归一化为 image/jpeg，base64 中的换行/空格应被清理
	body := []byte(`{"model":"claude","messages":[{"role":"user","content":[
		{"type":"text","text":"describe"},
		{"type":"image_url","image_url":{"url":"data:image/jpg;base64,aGVs\nbG8="}},
		{"type":"text","text":"   "}
	]}]}`)

	out, err := convertOpenAIToClaude(body)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	var claude struct {
		Messages []struct {
			Content []struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Source struct {
					Type      string `json:"type"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(out, &claude); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	blocks := claude.Messages[0].Content
	// 空文本块应被丢弃：text + image 共 2 块
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d, want 2: %+v", len(blocks), blocks)
	}
	img := blocks[1]
	if img.Type != "image" || img.Source.Type != "base64" {
		t.Fatalf("bad image block: %+v", img)
	}
	if img.Source.MediaType != "image/jpeg" {
		t.Fatalf("media_type = %s, want image/jpeg", img.Source.MediaType)
	}
	if strings.ContainsAny(img.Source.Data, " \n\r\t") {
		t.Fatalf("base64 not sanitized: %q", img.Source.Data)
	}
}

func TestConvertClaudeImageURL(t *testing.T) {
	body := []byte(`{"model":"claude","messages":[{"role":"user","content":[
		{"type":"image_url","image_url":"https://example.com/a.png"}
	]}]}`)
	out, err := convertOpenAIToClaude(body)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	var claude struct {
		Messages []struct {
			Content []struct {
				Type   string `json:"type"`
				Source struct {
					Type string `json:"type"`
					URL  string `json:"url"`
				} `json:"source"`
			} `json:"content"`
		} `json:"messages"`
	}
	json.Unmarshal(out, &claude)
	src := claude.Messages[0].Content[0].Source
	if src.Type != "url" || src.URL != "https://example.com/a.png" {
		t.Fatalf("bad url source: %+v", src)
	}
}

func TestConvertClaudeImageErrors(t *testing.T) {
	cases := []string{
		// 不支持的格式
		`{"model":"claude","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/bmp;base64,AAAA"}}]}]}`,
		// 非 http/data 地址
		`{"model":"claude","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"ftp://x/a.png"}}]}]}`,
		// 缺少 url
		`{"model":"claude","messages":[{"role":"user","content":[{"type":"image_url","image_url":{}}]}]}`,
		// assistant 消息不允许图片
		`{"model":"claude","messages":[{"role":"assistant","content":[{"type":"image_url","image_url":{"url":"https://x/a.png"}}]}]}`,
	}
	for _, body := range cases {
		if _, err := convertOpenAIToClaude([]byte(body)); err == nil {
			t.Fatalf("expected error for %s", body)
		}
	}
}

func TestToolResultWithImage(t *testing.T) {
	body := []byte(`{"model":"claude","messages":[
		{"role":"user","content":"take a screenshot"},
		{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"screenshot","arguments":"{}"}}]},
		{"role":"tool","tool_call_id":"call_1","content":[
			{"type":"text","text":"result"},
			{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}
		]}
	]}`)

	out, err := convertOpenAIToClaude(body)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	var claude struct {
		Messages []struct {
			Role    string `json:"role"`
			Content []struct {
				Type    string      `json:"type"`
				Content interface{} `json:"content"`
			} `json:"content"`
		} `json:"messages"`
	}
	json.Unmarshal(out, &claude)

	if len(claude.Messages) != 3 {
		t.Fatalf("messages = %d, want 3: %+v", len(claude.Messages), claude.Messages)
	}
	last := claude.Messages[2]
	if last.Role != "user" || last.Content[0].Type != "tool_result" {
		t.Fatalf("bad tool result message: %+v", last)
	}
	arr, ok := last.Content[0].Content.([]interface{})
	if !ok || len(arr) != 2 {
		t.Fatalf("tool_result content should be blocks with image: %+v", last.Content[0].Content)
	}
}

func TestImageBudgetLimit(t *testing.T) {
	b := &imageBudget{}
	for i := 0; i < maxClaudeImages; i++ {
		if err := b.take(); err != nil {
			t.Fatalf("take #%d: %v", i, err)
		}
	}
	if err := b.take(); err == nil {
		t.Fatal("should exceed image budget")
	}
}

func TestNewAdapterRouting(t *testing.T) {
	cases := map[model.ChannelType]string{
		model.ChannelTypeClaude:  "claude",
		model.ChannelTypeAzure:   "azure",
		model.ChannelTypeGemini:  "gemini",
		model.ChannelTypeQwen:    "qwen",
		model.ChannelTypeBedrock: "bedrock",
	}
	for ct, name := range cases {
		a := NewAdapter(ct)
		if a.Name() != name {
			t.Fatalf("adapter for %s = %s, want %s", ct, a.Name(), name)
		}
	}
	if NewAdapter(model.ChannelTypeBedrock).IsImplemented() {
		t.Fatal("bedrock should be unimplemented")
	}

	// Gemini 走 OpenAI 兼容端点
	a := NewAdapter(model.ChannelTypeGemini)
	url, err := a.BuildURL(&model.Channel{Type: model.ChannelTypeGemini}, "/v1/chat/completions")
	if err != nil {
		t.Fatal(err)
	}
	if url != "https://generativelanguage.googleapis.com/v1beta/openai/v1/chat/completions" {
		t.Fatalf("gemini url = %s", url)
	}

	// Azure 未配置 BaseURL 应报错
	if _, err := NewAdapter(model.ChannelTypeAzure).BuildURL(&model.Channel{}, "/v1/chat/completions"); err == nil {
		t.Fatal("azure without base url should fail")
	}
}
