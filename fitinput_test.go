package main

import (
	"fmt"
	"strings"
	"testing"
)

func fiConfig(t *testing.T) *Config {
	t.Helper()
	return pvTestCfg(t)
}

// Real shape of a long session: many reads, one task.
func fiHistory(steps, bytes int) []Message {
	msgs := []Message{{Role: "user", Content: "conserte o bug do parser"}}
	for i := 0; i < steps; i++ {
		id := fmt.Sprintf("c%d", i)
		msgs = append(msgs,
			Message{Role: "assistant", ToolCalls: []ToolCall{{ID: id, Name: "read", Args: fmt.Sprintf(`{"path":"f%d.go"}`, i)}}},
			Message{Role: "tool", ToolCallID: id, ToolName: "read", Content: strings.Repeat("linha de código\n", bytes/17)})
	}
	return msgs
}

func TestFitInputFitsTightCap(t *testing.T) {
	c := fiConfig(t)
	const ref = "groq/openai/gpt-oss-120b"
	for _, tc := range []struct{ steps, bytes int }{{1, 900}, {1, 90000}, {6, 9000}, {60, 3000}, {300, 700}} {
		orig := fiHistory(tc.steps, tc.bytes)
		n := len(orig[len(orig)-1].Content)
		req := ChatRequest{Model: "openai/gpt-oss-120b", System: strings.Repeat("s", 4000), Messages: orig, MaxTokens: 16000}
		c.fitInput(ref, &req, false)
		c.fitOutput(ref, &req)
		if got := pvEstTokens(req); got > c.tightCap(ref) {
			t.Errorf("%d steps of %d bytes: %d tokens, cap %d", tc.steps, tc.bytes, got, c.tightCap(ref))
		}
		if req.MaxTokens < 1500 {
			t.Errorf("%d steps of %d bytes: only %d output tokens left", tc.steps, tc.bytes, req.MaxTokens)
		}
		open := map[string]bool{}
		task := false
		for _, m := range req.Messages {
			for _, call := range m.ToolCalls {
				open[call.ID] = true
			}
			if m.Role == "tool" && !open[m.ToolCallID] {
				t.Fatalf("orphan tool result %s", m.ToolCallID)
			}
			task = task || m.Content == "conserte o bug do parser"
		}
		if !task {
			t.Error("the user's task left the request")
		}
		if len(orig[len(orig)-1].Content) != n {
			t.Error("the stored history was modified")
		}
	}
	// a model with a real window is untouched
	req := ChatRequest{Messages: fiHistory(60, 9000), MaxTokens: 16000}
	c.fitInput("anthropic/claude-sonnet-5-5", &req, false)
	if len(req.Messages) != 121 || req.MaxTokens != 16000 {
		t.Error("fitInput touched a model without a tight cap")
	}
}

func TestOutputPerMinuteIsNotARequestCap(t *testing.T) {
	c := fiConfig(t)
	const ref = "groq/qwen/qwen3.8-27b"
	c.rlEnd(ref, 3000, Usage{}, &APIError{Status: 429, Body: "Request too large for model `qwen/qwen3.8-27b` on output tokens per minute (OTPM): Limit 1000, Requested 1102."}, "")
	if _, _, learned := rlInfo(ref); learned != 0 {
		t.Errorf("learned a request cap of %d from an output limit", learned)
	}
}
