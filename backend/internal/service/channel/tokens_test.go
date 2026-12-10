package channel

import (
	"testing"
)

func TestEstimateTextTokens(t *testing.T) {
	if EstimateTextTokens("") != 0 {
		t.Fatal("empty should be 0")
	}
	// 4 个 ASCII 字符 ≈ 1 token
	if got := EstimateTextTokens("abcd"); got != 1 {
		t.Fatalf("abcd = %d, want 1", got)
	}
	// CJK 每字 1 token
	if got := EstimateTextTokens("你好世界"); got != 4 {
		t.Fatalf("cjk = %d, want 4", got)
	}
}

func TestEstimatePromptTokens(t *testing.T) {
	body := []byte(`{"messages":[{"role":"user","content":"你好"},{"role":"assistant","content":[{"type":"text","text":"hello world"}]}]}`)
	got := EstimatePromptTokens(body)
	// 每条消息 4 开销 * 2 + "你好"(2) + "hello world"(≈3)
	if got < 10 || got > 20 {
		t.Fatalf("estimate = %d, expected roughly 11-13", got)
	}
}

func TestSplitSSEBlocks(t *testing.T) {
	raw := []byte("event: a\ndata: {\"x\":1}\n\ndata: {\"y\":2}\n\n")
	blocks := SplitSSEBlocks(raw)
	if len(blocks) != 2 {
		t.Fatalf("blocks = %d, want 2", len(blocks))
	}
	if sseEventName(blocks[0]) != "a" {
		t.Fatalf("event name = %q", sseEventName(blocks[0]))
	}
	if sseData(blocks[1]) != `{"y":2}` {
		t.Fatalf("data = %q", sseData(blocks[1]))
	}
}

func TestEstimateCompletionTokensFromResponse(t *testing.T) {
	resp := []byte(`{"choices":[{"message":{"content":"你好世界"}}]}`)
	if got := EstimateCompletionTokensFromResponse(resp); got != 4 {
		t.Fatalf("completion estimate = %d, want 4", got)
	}
}
