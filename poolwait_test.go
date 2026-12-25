//go:build !windows

package main

import (
	"testing"
	"time"
)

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
