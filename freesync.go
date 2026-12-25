package main

// freesync.go: `jazz omni sync` rebuilds catalog/free-models.json from what
// the providers serve today. The CI runs it daily (free-models-sync.yml) and
// commits the result; nothing here runs in a normal session.
//
// Being listed proves little (dead ids stay listed for weeks) and so does an
// answer to "say ok". A model enters by passing a short exam of the things the
// agent needs. No answer (429, 5xx, timeout) is not a verdict: the model keeps
// its place for fcGrace days. Only "removed" (404, 410) takes it out at once.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	fcExamSize = 4
	fcExamPass = 3
	fcGrace    = 7                // days without an answer before a model leaves
	fcMargin   = 6                // Q a challenger needs over a living default
	fcSlow     = 20 * time.Second // average per task over this never leads
	fcMinCtx   = 64000
)

// fcPriors rank families by what is known of them (evals, size). Unknown
// families start low and are used as reserves until someone ranks them here.
var fcPriors = []struct {
	part string
	q    int
}{
	{"glm-5.3-flash", 76}, {"glm-5.3", 84}, {"kimi-k", 80}, {"nemotron-3.5-super", 78}, {"nemotron-3-ultra", 75},
	{"gpt-oss-120b", 66}, {"gemma-4-31b", 64}, {"qwen4", 64}, {"gemma-4-26b", 60}, {"laguna", 58},
	{"nemotron-3-nano", 54}, {"nemotron-3.5-lightning", 56}, {"openrouter/free", 52}, {"gpt-oss-20b", 52},
}

const fcUnknownQ = 58

var fcSizeRx = lazyRx(`(?i)(?:^|[-_/])(\d+(?:\.\d+)?)b(?:[-_:]|$)`)

// fcQ is the rank of a model that passed `passed` tasks.
func fcQ(id string, passed int, avg time.Duration) int {
	q := fcUnknownQ
	known := false
	for _, p := range fcPriors {
		if strings.Contains(id, p.part) {
			q, known = p.q, true
			break
		}
	}
	if m := fcSizeRx.R().FindStringSubmatch(id); m != nil && !known {
		if n, _ := strconv.ParseFloat(m[1], 64); n < 10 {
			q = 35 // answers short tasks, gets lost in long ones
		}
	}
	q -= 6 * (fcExamSize - passed)
	if avg > fcSlow {
		q -= 10
	}
	return max(q, 1)
}

func fcTiers(q, ctx int) []string {
	t := []string{"free"}
	if q >= 60 {
		t = append(t, "coder")
	} else {
		t = append(t, "fast")
	}
	if q >= 74 {
		t = append(t, "smart")
	}
	if ctx >= 500000 && q >= 50 {
		t = append(t, "long")
	}
	return t
}

// ---------- the exam ----------

type fcTask struct {
	name string
	msgs []Message
	ok   func(r *ChatResponse) bool
}

func fcTools() []ToolSpec {
	str := func(d string) map[string]any { return map[string]any{"type": "string", "description": d} }
	obj := func(p map[string]any, req ...string) map[string]any {
		return map[string]any{"type": "object", "properties": p, "required": req}
	}
	return []ToolSpec{
		{Name: "read", Description: "Show a file", Params: obj(map[string]any{"path": str("file path")}, "path")},
		{Name: "edit", Description: "Replace old_string (exact text of the file) with new_string", Params: obj(map[string]any{
			"path": str("file path"), "old_string": str("exact text to replace"), "new_string": str("new text")}, "path", "old_string", "new_string")},
		{Name: "bash", Description: "Run a shell command", Params: obj(map[string]any{"command": str("command")}, "command")},
	}
}

const fcBuggy = "package sum\n\nfunc Sum(xs []int) int {\n\ttotal := 0\n\tfor i := 1; i < len(xs); i++ {\n\t\ttotal += xs[i]\n\t}\n\treturn total\n}\n"

func fcArgs(r *ChatResponse, tool string) map[string]string {
	if r == nil || len(r.ToolCalls) == 0 || r.ToolCalls[0].Name != tool {
		return nil
	}
	var a map[string]any
	if json.Unmarshal([]byte(r.ToolCalls[0].Args), &a) != nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range a {
		out[k] = fmt.Sprint(v)
	}
	return out
}

func fcExam() []fcTask {
	call := func(id, name, args string) Message {
		return Message{Role: "assistant", ToolCalls: []ToolCall{{ID: id, Name: name, Args: args}}}
	}
	res := func(id, name, s string) Message {
		return Message{Role: "tool", ToolCallID: id, ToolName: name, Content: s}
	}
	return []fcTask{
		{"read", []Message{{Role: "user", Content: "Mostre o conteúdo de internal/sum.go"}},
			func(r *ChatResponse) bool {
				return strings.HasSuffix(fcArgs(r, "read")["path"], "internal/sum.go") ||
					strings.Contains(fcArgs(r, "bash")["command"], "internal/sum.go")
			}},
		// the command is spelled out: asked to "run the test suite", good
		// models look around first, and that is not a mistake
		{"bash", []Message{{Role: "user", Content: "Run `go test ./...` with the bash tool."}},
			func(r *ChatResponse) bool { return strings.Contains(fcArgs(r, "bash")["command"], "go test") }},
		// the edit must apply to the file and fix the bug
		{"edit", []Message{{Role: "user", Content: "Sum([1,2,3]) returns 5 instead of 6. Fix sum.go with the edit tool."},
			call("call00001", "read", `{"path":"sum.go"}`), res("call00001", "read", fcBuggy)},
			func(r *ChatResponse) bool {
				a := fcArgs(r, "edit")
				if a["old_string"] == "" || strings.Count(fcBuggy, a["old_string"]) != 1 {
					return false
				}
				fixed := strings.Replace(fcBuggy, a["old_string"], a["new_string"], 1)
				return strings.Contains(fixed, "i := 0;") || strings.Contains(fixed, "range xs")
			}},
		// with the result in hand it must answer, not call again
		{"answer", []Message{{Role: "user", Content: "Quantos testes falharam? Responda só com o número."},
			call("call00002", "bash", `{"command":"go test ./..."}`),
			res("call00002", "bash", "--- FAIL: TestA\n--- PASS: TestB\n--- FAIL: TestC\n--- PASS: TestD\n--- FAIL: TestE\nFAIL")},
			func(r *ChatResponse) bool {
				return r != nil && len(r.ToolCalls) == 0 && strings.Contains(r.Text, "3")
			}},
	}
}

type fcResult struct {
	kind   string // ok | dead | unknown
	passed int
	avg    time.Duration
	note   string
}

// fcProbe runs the exam. chat is one request to the model.
func fcProbe(chat func(ChatRequest) (*ChatResponse, error), model string, pause time.Duration) fcResult {
	var r fcResult
	var total time.Duration
	var failed []string
	for _, task := range fcExam() {
		req := ChatRequest{Model: model, MaxTokens: 2000, Tools: fcTools(), Messages: task.msgs,
			System: "You are a coding agent. Use the tools to act; answer in text only when no tool is needed."}
		t0 := time.Now()
		resp, err := chat(req)
		var ae *APIError
		if errors.As(err, &ae) && pvClassify(err) != "gone" {
			// busy or limited: once more. A timeout is not asked again.
			time.Sleep(pause)
			t0 = time.Now()
			resp, err = chat(req)
		}
		if err != nil {
			kind, label := omniHealthKind(err)
			if kind == "dead" {
				return fcResult{kind: "dead", note: label}
			}
			return fcResult{kind: "unknown", note: label}
		}
		total += time.Since(t0)
		if task.ok(resp) {
			r.passed++
		} else {
			failed = append(failed, task.name)
		}
	}
	r.kind, r.avg = "ok", total/fcExamSize
	r.note = fmt.Sprintf("%d/%d em %s", r.passed, fcExamSize, r.avg.Round(100*time.Millisecond))
	if len(failed) > 0 {
		r.note += " (errou: " + strings.Join(failed, ", ") + ")"
	}
	return r
}

// ---------- the merge ----------

// fcListing is what one provider lists today, by id.
type fcListing map[string]ModelInfo

// fcMerge builds the next catalog from the previous one and today's results.
// It is pure: no clock, no network.
func fcMerge(prev *fcCatalog, lists map[string]fcListing, res map[string]fcResult, now time.Time) *fcCatalog {
	day := now.UTC().Format("2006-01-02")
	next := &fcCatalog{V: 1, Updated: now.UTC().Format(time.RFC3339), Defaults: map[string]string{}, Dead: map[string]string{},
		Retired: append([]string(nil), prev.Retired...)}
	for ref, d := range prev.Dead {
		next.Dead[ref] = d
	}
	old := map[string]fcModel{}
	refs := map[string]bool{}
	for _, m := range prev.Models {
		old[m.Ref] = m
		refs[m.Ref] = true
	}
	for ref := range res {
		refs[ref] = true
	}
	slow := map[string]bool{}
	for ref := range refs {
		r, tested := res[ref]
		o, had := old[ref]
		prov, id := SplitModel(ref)
		switch {
		case tested && r.kind == "dead":
			next.Dead[ref] = day
		case tested && r.kind == "ok":
			delete(next.Dead, ref)
			if r.passed < fcExamPass {
				continue
			}
			mi := lists[prov][id]
			m := fcModel{Ref: ref, Q: fcQ(ref, r.passed, r.avg), Context: mi.Ctx, MaxOut: mi.MaxOut, Exam: r.passed, LastOK: day}
			if m.Context == 0 {
				m.Context = o.Context
			}
			m.Tiers = fcTiers(m.Q, m.Context)
			slow[ref] = r.avg > fcSlow
			next.Models = append(next.Models, m)
		case had && !tested: // no key for the provider here: nothing learned
			if l := lists[prov]; l != nil {
				if _, listed := l[id]; !listed {
					continue
				}
			}
			next.Models = append(next.Models, o)
		case had: // tested, no answer today
			if t, err := time.Parse("2006-01-02", o.LastOK); err == nil && now.Sub(t) > fcGrace*24*time.Hour {
				continue
			}
			next.Models = append(next.Models, o)
		}
	}
	sort.Slice(next.Models, func(i, j int) bool {
		a, b := next.Models[i], next.Models[j]
		if a.Q != b.Q {
			return a.Q > b.Q
		}
		return a.Ref < b.Ref
	})
	for prov := range fcProviders {
		var best, cur *fcModel
		for i := range next.Models {
			m := &next.Models[i]
			p, id := SplitModel(m.Ref)
			if p != prov {
				continue
			}
			if id == prev.Defaults[prov] {
				cur = m
			}
			// a default must have answered today, all of it, in good time
			if best == nil && m.LastOK == day && m.Exam == fcExamSize && !slow[m.Ref] {
				best = m
			}
		}
		pick := cur
		if best != nil && (cur == nil || cur.LastOK != day || best.Q >= cur.Q+fcMargin) {
			pick = best
		}
		switch {
		case pick != nil:
			_, next.Defaults[prov] = SplitModel(pick.Ref)
		case prev.Defaults[prov] != "" && next.Dead[prov+"/"+prev.Defaults[prov]] == "":
			next.Defaults[prov] = prev.Defaults[prov]
		}
	}
	if was := prev.Defaults["kilo"]; was != "" && was != next.Defaults["kilo"] && !pvHas(next.Retired, was) {
		next.Retired = append(next.Retired, was)
	}
	var retired []string // a former default that leads again is not retired
	for _, id := range next.Retired {
		if id != next.Defaults["kilo"] {
			retired = append(retired, id)
		}
	}
	next.Retired = retired
	for _, m := range next.Models {
		if p, id := SplitModel(m.Ref); p == "kilo" && id != next.Defaults["kilo"] && len(next.KiloFast) < 4 {
			next.KiloFast = append(next.KiloFast, id)
		}
	}
	return next
}

// fcSame reports whether two catalogs differ in nothing worth a commit. Exam
// days count only when half the grace is gone, so a quiet week is one commit.
func fcSame(a, b *fcCatalog) bool {
	strip := func(c *fcCatalog) string {
		x := *c
		x.Updated = ""
		x.Models = append([]fcModel(nil), c.Models...)
		for i := range x.Models {
			x.Models[i].LastOK, x.Models[i].Exam = "", 0
		}
		s, _ := json.Marshal(x)
		return string(s)
	}
	if strip(a) != strip(b) {
		return false
	}
	ta, _ := time.Parse(time.RFC3339, a.Updated)
	tb, _ := time.Parse(time.RFC3339, b.Updated)
	return tb.Sub(ta) < fcGrace*24*time.Hour/2
}

// ---------- the command ----------

func fcChatModel(id string) bool {
	for _, p := range fcPriors {
		if strings.Contains(id, p.part) {
			return true
		}
	}
	return false
}

// fcSync lists, examines and writes file. It fails without touching the file
// when the keyless gateway cannot be listed or no model passed: that is an
// outage, not a catalog.
func fcSync(cfg *Config, file string, w io.Writer) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	prev, err := fcParse(b)
	if err != nil {
		return err
	}
	lists := map[string]fcListing{}
	res := map[string]fcResult{}
	known := map[string]bool{}
	for _, m := range prev.Models {
		known[m.Ref] = true
	}
	for _, prov := range []string{"kilo", "openrouter", "nvidia", "groq"} {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		all, err := ListModels(ctx, cfg, prov)
		cancel()
		if err != nil {
			fmt.Fprintf(w, "%s: não listou (%s)\n", prov, oneLine(redactSecrets(err.Error()), 90))
			if prov == "kilo" {
				return fmt.Errorf("kilo não listou os modelos: catálogo mantido")
			}
			continue
		}
		lists[prov] = fcListing{}
		var ids []string
		for _, mi := range all {
			ref := prov + "/" + mi.ID
			if !fcValidRef(ref) || !mi.Tools || (mi.Ctx > 0 && mi.Ctx < fcMinCtx) || strings.HasPrefix(mi.ID, "~") || pvManualOnly[ref] {
				continue
			}
			if !fcProviders[prov] && !known[ref] && !fcChatModel(mi.ID) {
				continue // a mixed catalog: speech, embeddings, guards
			}
			lists[prov][mi.ID] = mi
			ids = append(ids, mi.ID)
		}
		for ref := range known { // left the list: the probe says if it is gone
			if p, id := SplitModel(ref); p == prov {
				if _, ok := lists[prov][id]; !ok {
					ids = append(ids, id)
				}
			}
		}
		sort.Strings(ids)
		if prov == "openrouter" {
			// Kilo serves these ids through OpenRouter: same model, same
			// verdict, and none of the 50 requests a free key has per day
			var rest []string
			for _, id := range ids {
				if r, ok := res["kilo/"+id]; ok {
					res["openrouter/"+id] = r
				} else {
					rest = append(rest, id)
				}
			}
			fmt.Fprintf(w, "openrouter: %d modelos com o resultado do kilo\n", len(ids)-len(rest))
			ids = rest
		}
		keyless := cfg.Providers[prov].NoKey
		if !keyless && cfg.APIKey(prov) == "" {
			fmt.Fprintf(w, "%s: sem chave, %d modelos ficam como estavam\n", prov, len(ids))
			continue
		}
		p, err := cfg.NewProvider(prov)
		if err != nil {
			return err
		}
		for _, id := range ids {
			r := fcProbe(func(q ChatRequest) (*ChatResponse, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				return p.Chat(ctx, q, nil)
			}, id, 4*time.Second)
			res[prov+"/"+id] = r
			fmt.Fprintf(w, "%-62s %-8s %s\n", prov+"/"+id, r.kind, r.note)
		}
	}
	passed := 0
	for ref, r := range res {
		if p, _ := SplitModel(ref); p == "kilo" && r.kind == "ok" && r.passed == fcExamSize {
			passed++
		}
	}
	if passed == 0 {
		return fmt.Errorf("nenhum modelo do kilo passou na prova: parece queda do gateway, catálogo mantido")
	}
	next := fcMerge(prev, lists, res, time.Now())
	if err := next.valid(); err != nil {
		return err
	}
	if fcSame(prev, next) {
		fmt.Fprintln(w, "\ncatálogo igual, nada a gravar")
		return nil
	}
	out, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(file, append(out, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(w, "\n%s\n", fcDiff(prev, next))
	return nil
}

// fcDiff says what changed, for the commit message.
func fcDiff(a, b *fcCatalog) string {
	var s []string
	for _, prov := range []string{"kilo", "openrouter", "nvidia", "groq"} {
		if a.Defaults[prov] != b.Defaults[prov] {
			s = append(s, fmt.Sprintf("padrão %s: %s -> %s", prov, a.Defaults[prov], b.Defaults[prov]))
		}
	}
	had, has := map[string]bool{}, map[string]bool{}
	for _, m := range a.Models {
		had[m.Ref] = true
	}
	for _, m := range b.Models {
		has[m.Ref] = true
		if !had[m.Ref] {
			s = append(s, "entrou: "+m.Ref)
		}
	}
	for _, m := range a.Models {
		if !has[m.Ref] {
			why := "saiu: "
			if b.Dead[m.Ref] != "" {
				why = "morreu: "
			}
			s = append(s, why+m.Ref)
		}
	}
	if len(s) == 0 {
		return "datas e notas atualizadas"
	}
	return strings.Join(s, "\n")
}
