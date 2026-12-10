package channel

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ============================================================================
// OpenAI 兼容流式转换器：原样透传，同时累积 usage / 文本用于计费兜底
// ============================================================================

type openAIStreamConverter struct {
	usage TokenUsage
	text  strings.Builder
	done  bool
}

func (c *openAIStreamConverter) ConvertEvent(event []byte) [][]byte {
	data := sseData(event)
	if data == "[DONE]" {
		c.done = true
		return [][]byte{[]byte("data: [DONE]")}
	}

	var chunk struct {
		Usage   *TokenUsage `json:"usage"`
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(data), &chunk); err == nil {
		if chunk.Usage != nil {
			c.usage = *chunk.Usage
			c.usage.Normalize()
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.Content != "" {
				c.text.WriteString(ch.Delta.Content)
			}
		}
	}

	return [][]byte{[]byte("data: " + data)}
}

func (c *openAIStreamConverter) Finish() [][]byte {
	if c.done {
		return nil
	}
	return [][]byte{[]byte("data: [DONE]")}
}

func (c *openAIStreamConverter) Usage() TokenUsage { return c.usage }

func (c *openAIStreamConverter) Text() string { return c.text.String() }

// ============================================================================
// Claude 流式转换器：Anthropic SSE → OpenAI chat.completion.chunk
// ============================================================================

type claudeStreamConverter struct {
	model        string
	id           string
	created      int64
	roleSent     bool
	inputTokens  int
	outputTokens int
	text         strings.Builder
	finishReason string
	stopped      bool
	blockTypes   map[int]string
}

func newClaudeStreamConverter(modelName string) *claudeStreamConverter {
	return &claudeStreamConverter{
		model:      modelName,
		id:         fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
		created:    time.Now().Unix(),
		blockTypes: map[int]string{},
	}
}

func (c *claudeStreamConverter) ConvertEvent(event []byte) [][]byte {
	evName := sseEventName(event)
	data := sseData(event)
	if data == "" {
		return nil
	}

	switch evName {
	case "message_start":
		var evt struct {
			Message struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Usage struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(data), &evt) == nil {
			if evt.Message.ID != "" {
				c.id = "chatcmpl-" + strings.TrimPrefix(evt.Message.ID, "msg_")
			}
			if evt.Message.Model != "" && c.model == "" {
				c.model = evt.Message.Model
			}
			c.inputTokens = evt.Message.Usage.InputTokens
		}
		if !c.roleSent {
			c.roleSent = true
			return [][]byte{c.chunk(map[string]interface{}{"role": "assistant", "content": ""}, nil)}
		}

	case "content_block_start":
		var evt struct {
			Index        int `json:"index"`
			ContentBlock struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
		}
		if json.Unmarshal([]byte(data), &evt) == nil {
			c.blockTypes[evt.Index] = evt.ContentBlock.Type
			if evt.ContentBlock.Type == "tool_use" {
				return [][]byte{c.chunk(map[string]interface{}{
					"tool_calls": []map[string]interface{}{
						{
							"index": evt.Index,
							"id":    evt.ContentBlock.ID,
							"type":  "function",
							"function": map[string]interface{}{
								"name":      evt.ContentBlock.Name,
								"arguments": "",
							},
						},
					},
				}, nil)}
			}
		}

	case "content_block_delta":
		var evt struct {
			Index int `json:"index"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
		}
		if json.Unmarshal([]byte(data), &evt) == nil {
			switch evt.Delta.Type {
			case "text_delta":
				if evt.Delta.Text != "" {
					c.text.WriteString(evt.Delta.Text)
					return [][]byte{c.chunk(map[string]interface{}{"content": evt.Delta.Text}, nil)}
				}
			case "input_json_delta":
				if evt.Delta.PartialJSON != "" {
					return [][]byte{c.chunk(map[string]interface{}{
						"tool_calls": []map[string]interface{}{
							{
								"index": evt.Index,
								"function": map[string]interface{}{
									"arguments": evt.Delta.PartialJSON,
								},
							},
						},
					}, nil)}
				}
			}
		}

	case "message_delta":
		var evt struct {
			Delta struct {
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &evt) == nil {
			if evt.Delta.StopReason != "" {
				c.finishReason = mapClaudeStopReason(evt.Delta.StopReason)
			}
			if evt.Usage.OutputTokens > 0 {
				c.outputTokens = evt.Usage.OutputTokens
			}
		}

	case "message_stop":
		return c.finishEvents()

	case "error":
		return [][]byte{[]byte("data: " + data)}
	}

	return nil
}

func (c *claudeStreamConverter) Finish() [][]byte {
	return c.finishEvents()
}

func (c *claudeStreamConverter) finishEvents() [][]byte {
	if c.stopped {
		return nil
	}
	c.stopped = true
	reason := c.finishReason
	if reason == "" {
		reason = "stop"
	}
	return [][]byte{
		c.chunk(map[string]interface{}{}, &reason),
		[]byte("data: [DONE]"),
	}
}

// chunk 构造 OpenAI 流式分片
func (c *claudeStreamConverter) chunk(delta map[string]interface{}, finishReason *string) []byte {
	choice := map[string]interface{}{
		"index":         0,
		"delta":         delta,
		"finish_reason": nil,
	}
	if finishReason != nil {
		choice["finish_reason"] = *finishReason
	}
	payload := map[string]interface{}{
		"id":      c.id,
		"object":  "chat.completion.chunk",
		"created": c.created,
		"model":   c.model,
		"choices": []map[string]interface{}{choice},
	}
	b, _ := json.Marshal(payload)
	return []byte("data: " + string(b))
}

func (c *claudeStreamConverter) Usage() TokenUsage {
	return TokenUsage{
		PromptTokens:     c.inputTokens,
		CompletionTokens: c.outputTokens,
		TotalTokens:      c.inputTokens + c.outputTokens,
	}
}

func (c *claudeStreamConverter) Text() string { return c.text.String() }
