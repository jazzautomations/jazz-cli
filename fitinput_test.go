package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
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

func TestUpstreamBusyCoolsTheModelNotTheKey(t *testing.T) {
	c := pvPoolCfg(t, "sk-or-busy-1", "sk-or-busy-2")
	c.Providers["or"].Limits = &Limits{RPM: 20, RPD: 50, Scope: "key"}
	err := &APIError{Status: 429, Body: `{"error":{"metadata":{"raw":"a:free is temporarily rate-limited upstream"}}}`}
	c.rlBegin("or/a", 10, "")
	c.rlEnd("or/a", 10, Usage{}, err, "")
	if st := c.pvState("or/a", 10); st.Ready {
		t.Error("the busy model should cool down")
	}
	if st := c.pvState("or/b", 10); !st.Ready {
		t.Errorf("another model of the same key must stay ready: %+v", st)
	}
	if w := c.poolWait("or/a", err, 10); w != 0 {
		t.Errorf("waiting for a key does not help a busy model, got %s", w)
	}
}

func TestPoolWaitsForTheKeyThatIsBackFirst(t *testing.T) {
	c := pvPoolCfg(t, "sk-or-w-1", "sk-or-w-2", "sk-or-w-3")
	fail := func(key string, ra time.Duration) {
		c.rlEnd("or/m", 10, Usage{}, &APIError{Status: 429, Body: "rate limit", RetryAfter: ra}, pvKeyPrint(key))
	}
	fail("sk-or-w-1", 40*time.Second)
	fail("sk-or-w-2", 5*time.Second)
	bad := &APIError{Status: 401, Body: "Invalid API Key"}
	c.rlEnd("or/m", 10, Usage{}, bad, pvKeyPrint("sk-or-w-3"))
	if k := c.APIKeyFor("or/m"); k != "sk-or-w-2" {
		t.Errorf("picked %s, want the key that is back first", k)
	}
	if w := c.poolWait("or/m", bad, 10); w <= 0 || w > 7*time.Second {
		t.Errorf("wait = %s, want about 5s", w)
	}
}
