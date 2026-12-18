//go:build !windows

package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestGroqBudgetFitsWithoutDroppingPrompt(t *testing.T) {
	c := pvTestCfg(t)
	ref := "groq/openai/gpt-oss-120b"
	n := Need{Tokens: 18795, output: 16000}
	if got := n.tokensFor(c, ref); got != 7500 {
		t.Fatalf("router reserved %d", got)
	}
	req := ChatRequest{System: strings.Repeat("a", 9800), MaxTokens: 16000}
	c.fitOutput(ref, &req)
	if len(req.System) != 9800 || req.MaxTokens != 4700 || pvEstTokens(req) != 7500 {
		t.Fatalf("output=%d", req.MaxTokens)
	}
	req.MaxTokens = 100
	c.fitOutput(ref, &req)
	if req.MaxTokens != 100 {
		t.Fatal("explicit smaller cap lost")
	}
	n.Tokens = 25000
	if !c.pvState(ref, n.tokensFor(c, ref)).TooBig {
		t.Fatal("oversized prompt hidden")
	}
}

func TestGroqSizedTurnKeepsRequestedModel(t *testing.T) {
	h := newHarness(t, seq(fakeResp{Text: "78"}), func(c *Config) {
		c.MaxTokens = 16000
		c.Providers["fake"].Limits = &Limits{MaxReq: 7500, TPM: 8000}
		c.Providers["other"] = &ProviderConf{Type: "openai", BaseURL: c.Providers["fake"].BaseURL, NoKey: true}
		c.Fallback = []string{"other/m2"}
	})
	if err := h.run(t, "41+37?"); err != nil {
		t.Fatal(err)
	}
	rs := h.fs.requests()
	if len(rs) != 1 || rs[0].Model != "m1" {
		t.Fatalf("expected primary, got %d primary requests", h.fs.countModel("m1"))
	}
	if n, _ := rs[0].Raw["max_tokens"].(float64); n <= 0 || n >= 7500 {
		t.Fatalf("max_tokens=%v", n)
	}
}

func TestKeyPoolFitsPendingRequest(t *testing.T) {
	h, sent := newKpHarness(t, []string{"first", "second"}, nil, fakeResp{Text: "ok"})
	c := h.ag.cfg
	c.MaxTokens = 16000
	c.Providers["fake"].Limits = &Limits{TPM: 8000, MaxReq: 7500}
	ref := "fake/m1"
	fp := pvKeyPrint("first")
	c.rlBegin(ref, 4500, fp)
	c.rlEnd(ref, 4500, Usage{In: 4500}, nil, fp)
	if !c.pvState(ref, 5000).Ready || c.keyForRequest(ref, 5000) != "second" || c.keyForRequest(ref, 100) != "first" {
		t.Fatal("pool ignored pending token count")
	}
	if err := h.run(t, "oi"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(sent(), ",") != "second" {
		t.Fatal("wire key differs from router selection")
	}
}

func TestGroqPoolHeaderBudget(t *testing.T) {
	c := pvPoolCfg(t, "first", "second")
	ref := "or/m"
	fp := pvKeyPrint("first")
	c.rlBegin(ref, 10, fp)
	c.rlObserve(ref, "https://api.groq.com", http.Header{"X-Ratelimit-Limit-Requests": {"350"}, "X-Ratelimit-Remaining-Requests": {"349"}}, fp)
	c.rlEnd(ref, 10, Usage{In: 10}, nil, fp)
	if got := c.rlBudget(ref); got != "1/350 hoje" {
		t.Fatalf("budget %q", got)
	}
}

func TestDoctorPoolIsolatedProbes(t *testing.T) {
	keys := []string{"test-first-private", "test-second-private", "test-third-private"}
	h, sent := newKpHarness(t, keys, map[string]kpDead{keys[0]: {401, kpRefused}}, fakeResp{Text: "ok"}, fakeResp{Finish: "length", Reasoning: "thinking"})
	c := h.ag.cfg
	c.rlEnd("fake/m1", 0, Usage{}, &APIError{Status: 401}, pvKeyPrint(keys[1]))
	var out strings.Builder
	if pfDoctorPool(c, "fake/m1", &out) != 1 || !strings.Contains(out.String(), "1/3") || !strings.Contains(out.String(), "resposta vazia") {
		t.Fatalf("report %s", out.String())
	}
	if strings.Join(sent(), ",") != strings.Join(keys, ",") {
		t.Fatal("doctor did not test each key once")
	}
	for _, k := range keys {
		if strings.Contains(out.String(), k) {
			t.Fatal("exposed credential")
		}
	}
	if c.APIKeyFor("fake/m1") != keys[1] {
		t.Fatal("wrong credential recovered")
	}
	saved, err := rlReadFile(rlPath())
	if err != nil || !omniRL.rlKeyBad(saved["fake"], pvKeyPrint(keys[0])) || omniRL.rlKeyBad(saved["fake"], pvKeyPrint(keys[1])) {
		t.Fatal("incorrect persisted refusals")
	}
}
