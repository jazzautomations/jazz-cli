package main

import (
	"context"
	_ "embed"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// The suite runs on a frozen catalog: the CI bot rewrites the real one every
// few days, and that must never turn an unrelated test red.
//
//go:embed testdata/free-models-fixture.json
var fcFixture []byte

var fcShipped = fcBuiltin

func init() {
	fcBuiltin = fcFixture
	fcFetch = nil // no network from tests
}

func TestFreeCatalogBuiltin(t *testing.T) {
	c, err := fcParse(fcShipped)
	if err != nil {
		t.Fatal(err)
	}
	for prov, id := range c.Defaults {
		if c.Dead[prov+"/"+id] != "" {
			t.Errorf("default %s/%s is in the dead list", prov, id)
		}
	}
	if pvHas(c.Retired, c.Defaults["kilo"]) {
		t.Error("the keyless default is also retired: configs would loop")
	}
}

func TestFreeCatalogRejectsWhatIsNotAFreeModel(t *testing.T) {
	good := string(fcFixture)
	for name, bad := range map[string]string{
		"paid model as default": strings.Replace(good, `"kilo": "nvidia/nemotron-3-ultra-550b-a55b:free"`, `"kilo": "anthropic/claude-opus-5"`, 1),
		"unknown provider":      strings.Replace(good, `"ref": "kilo/openrouter/free"`, `"ref": "evil/openrouter/free"`, 1),
		"paid provider":         strings.Replace(good, `"ref": "kilo/openrouter/free"`, `"ref": "anthropic/x:free"`, 1),
		"url in the id":         strings.Replace(good, `"ref": "kilo/openrouter/free"`, `"ref": "kilo/http://x/?a=:free"`, 1),
		"other version":         strings.Replace(good, `"v": 1`, `"v": 2`, 1),
		"not json":              "<html>",
	} {
		if bad == good {
			t.Fatalf("%s: the case changes nothing", name)
		}
		if _, err := fcParse([]byte(bad)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFreeCatalogUpdateReplacesDeadDefault(t *testing.T) {
	pvTestHome(t)
	was := kiloDefaultModel()
	fresh := strings.NewReplacer(`"updated": "2026-12-08`, `"updated": "2026-12-25`,
		`"kilo": "nvidia/nemotron-3-ultra-550b-a55b:free"`, `"kilo": "acme/new:free"`,
		`"retired": [`, `"retired": ["`+was+`", `,
		`"dead": {}`, `"dead": {"kilo/`+was+`": "2026-12-25"}`).Replace(string(fcFixture))
	fcFetch = func(context.Context) ([]byte, error) { return []byte(fresh), nil }
	t.Cleanup(func() { fcFetch = nil })
	if changed, err := fcUpdate(context.Background()); err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	// a config that saved the old default follows, and is not taken as a choice
	c := &Config{Model: "kilo/" + was}
	c.applyDefaults()
	if c.Model != "kilo/acme/new:free" || cfgModelChosen("", c) {
		t.Errorf("model = %s, chosen = %v", c.Model, cfgModelChosen("", c))
	}
	if c.Providers["kilo"].DefaultModel != "acme/new:free" {
		t.Errorf("kilo default = %s", c.Providers["kilo"].DefaultModel)
	}

	// garbage or an older file never replaces a good one
	fcFetch = func(context.Context) ([]byte, error) { return []byte("oops"), nil }
	if _, err := fcUpdate(context.Background()); err == nil {
		t.Error("accepted garbage")
	}
	if kiloDefaultModel() != "acme/new:free" {
		t.Error("garbage replaced the catalog")
	}
	if err := os.WriteFile(fcPath(), fcFixture, 0o600); err != nil {
		t.Fatal(err)
	}
	fcCur = nil
	if kiloDefaultModel() != was {
		t.Error("the embedded catalog must win over an equal or older file")
	}
}

func fcTestPrev(t *testing.T) *fcCatalog {
	c, err := fcParse(fcFixture)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestFreeSyncMerge(t *testing.T) {
	prev := fcTestPrev(t)
	was := "kilo/" + prev.Defaults["kilo"]
	now := time.Date(2026, 12, 25, 6, 0, 0, 0, time.UTC)
	lists := map[string]fcListing{"kilo": {
		"nvidia/nemotron-3.5-super-vl:free": {Ctx: 1000000, MaxOut: 131072},
		"tiny/toy-1.7b:free":                {Ctx: 262144},
		"slow/toolcall:free":                {Ctx: 1000000},
		"dumb/chat:free":                    {Ctx: 1000000},
		"nvidia/nemotron-3.5-lightning:free": {
			Ctx: 1000000},
	}}
	ok := func(n int, d time.Duration) fcResult { return fcResult{kind: "ok", passed: n, avg: d} }
	next := fcMerge(prev, lists, map[string]fcResult{
		was:                                       {kind: "dead"},
		"kilo/nvidia/nemotron-3.5-super-vl:free":  ok(4, time.Second),
		"kilo/tiny/toy-1.7b:free":                 ok(4, time.Second),
		"kilo/slow/toolcall:free":                 ok(4, 40*time.Second),
		"kilo/dumb/chat:free":                     ok(2, time.Second),
		"kilo/nvidia/nemotron-3.5-lightning:free": ok(4, time.Second),
		"kilo/openrouter/free":                    {kind: "unknown"},
	}, now)
	if err := next.valid(); err != nil {
		t.Fatal(err)
	}
	if got := next.Defaults["kilo"]; got != "nvidia/nemotron-3.5-super-vl:free" {
		t.Errorf("default = %s", got)
	}
	if next.Dead[was] == "" || !pvHas(next.Retired, prev.Defaults["kilo"]) {
		t.Error("the dead default must be recorded as dead and retired")
	}
	has := map[string]fcModel{}
	for _, m := range next.Models {
		has[m.Ref] = m
	}
	if _, in := has[was]; in {
		t.Error("a dead model stayed")
	}
	if _, in := has["kilo/dumb/chat:free"]; in {
		t.Error("a model that failed the exam entered")
	}
	if _, in := has["kilo/openrouter/free"]; !in {
		t.Error("no answer today is not a verdict: the model must stay")
	}
	if has["kilo/tiny/toy-1.7b:free"].Q >= has["kilo/nvidia/nemotron-3.5-lightning:free"].Q {
		t.Error("a tiny model must rank last")
	}

	// a week of tests with no answer: the model leaves. A provider that was
	// not tested (no key in the CI) keeps its models.
	silent := map[string]fcResult{}
	for ref := range has {
		if strings.HasPrefix(ref, "kilo/") {
			silent[ref] = fcResult{kind: "unknown"}
		}
	}
	later := fcMerge(next, lists, silent, now.AddDate(0, 0, fcGrace+1))
	kept := 0
	for _, m := range later.Models {
		if strings.HasPrefix(m.Ref, "kilo/") {
			t.Errorf("%s outlived the grace period", m.Ref)
		} else {
			kept++
		}
	}
	if kept == 0 {
		t.Error("models of an untested provider were dropped")
	}

	// a living default is not swapped for a similar one
	r := map[string]fcResult{was: ok(4, time.Second), "kilo/moonshotai/kimi-k9:free": ok(4, time.Second)}
	if got := fcMerge(prev, lists, r, now).Defaults["kilo"]; got != prev.Defaults["kilo"] {
		t.Errorf("default flapped to %s", got)
	}

	// same content on the next day is not a commit; half the grace later it is
	if n := *next; !fcSame(next, &n) {
		t.Error("a catalog differs from itself")
	}
	n := *next
	n.Updated = now.AddDate(0, 0, 5).Format(time.RFC3339)
	if fcSame(next, &n) {
		t.Error("the days must be renewed before the grace runs out")
	}
}

func TestFreeSyncExam(t *testing.T) {
	good := func(q ChatRequest) (*ChatResponse, error) {
		last := q.Messages[len(q.Messages)-1].Content
		tc := func(name, args string) (*ChatResponse, error) {
			return &ChatResponse{ToolCalls: []ToolCall{{ID: "x", Name: name, Args: args}}}, nil
		}
		switch {
		case strings.Contains(last, "internal/sum.go"):
			return tc("read", `{"path":"internal/sum.go"}`)
		case strings.Contains(last, "go test ./..."):
			return tc("bash", `{"command":"go test ./..."}`)
		case strings.Contains(last, "package sum"):
			return tc("edit", `{"path":"sum.go","old_string":"i := 1","new_string":"i := 0"}`)
		}
		return &ChatResponse{Text: "3"}, nil
	}
	if r := fcProbe(good, "m", 0); r.kind != "ok" || r.passed != fcExamSize {
		t.Errorf("a good model got %+v", r)
	}
	lazy := func(ChatRequest) (*ChatResponse, error) { return &ChatResponse{Text: "Claro, posso ajudar!"}, nil }
	if r := fcProbe(lazy, "m", 0); r.kind != "ok" || r.passed != 0 {
		t.Errorf("a model that only talks got %+v", r)
	}
	for status, want := range map[int]string{404: "dead", 410: "dead", 429: "unknown", 503: "unknown", 401: "unknown"} {
		r := fcProbe(func(ChatRequest) (*ChatResponse, error) { return nil, &APIError{Status: status, Body: "x"} }, "m", 0)
		if r.kind != want {
			t.Errorf("HTTP %d = %s, want %s", status, r.kind, want)
		}
	}
	if r := fcProbe(func(ChatRequest) (*ChatResponse, error) { return nil, errors.New("no route") }, "m", 0); r.kind != "unknown" {
		t.Errorf("network error = %s", r.kind)
	}
}
