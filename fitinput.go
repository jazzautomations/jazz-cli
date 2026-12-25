package main

// fitinput.go: a request that fits a provider's small token budget.
//
// Measured on 25/12/2026 against Groq's free plan (8000 tokens per minute per
// key, prompt and max_tokens both charged): the full request of an almost
// empty project was 6433 prompt tokens, so the first file the agent read
// pushed the next request over the cap (HTTP 413) and the turn ended. The
// window of the model (131k) said nothing about it. A ref whose per-request
// budget is at or under fiTightCap gets the compact prompt and the core tools
// (smallwin.go), a bounded output, and a view of the history cut to fit.
//
// Only the request is cut. Agent.Msgs keeps everything, so a later candidate
// with a real window still sees the whole conversation.

import (
	"fmt"
	"strings"
)

const (
	fiTightCap = 12 << 10 // tokens per request: at or under it the full prompt leaves no room to work
	fiTightOut = 2048     // output reserved per tight request; a cutoff retry (boost) takes all the room left
	fiMargin   = 300      // tokens kept free: the estimate is by bytes, the provider counts for real
)

// reqCap is the most tokens (prompt + max output) one request to ref may
// carry, 0 when no such limit is known: the configured or learned per-request
// cap and the per-minute budget, whichever is lower.
func (c *Config) reqCap(ref string) int {
	if c == nil || ref == "" || isOmniRef(ref) {
		return 0
	}
	lim, _ := c.pvEffLimits(ref)
	most := lim.MaxReq
	if _, _, learned := rlInfo(ref); learned > 0 && (most == 0 || learned < most) {
		most = learned
	}
	if lim.TPM > 0 && (most == 0 || lim.TPM < most) {
		most = lim.TPM
	}
	return most
}

// tightCap is reqCap when it is small enough to need the compact request.
func (c *Config) tightCap(ref string) int {
	if n := c.reqCap(ref); n > 0 && n <= fiTightCap {
		return n
	}
	return 0
}

// fitInput cuts the history of req until prompt and output fit the budget of
// ref. Cheapest loss first: old tool results become stubs, long results keep
// head and tail, then whole old steps leave (named in a note). The last user
// message and the newest step always stay; if those alone are too big the
// request goes as is and the router moves to another model.
func (c *Config) fitInput(ref string, req *ChatRequest, boost bool) {
	limit := c.tightCap(ref)
	if limit == 0 {
		return
	}
	if !boost && req.MaxTokens > fiTightOut {
		req.MaxTokens = fiTightOut
	}
	room := limit - fiMargin - min(req.MaxTokens, fiTightOut)
	size := func(msgs []Message) int {
		r := *req
		r.Messages, r.MaxTokens = msgs, 0
		return pvEstTokens(r)
	}
	msgs := req.Messages
	if size(msgs) <= room {
		return
	}
	for _, keep := range []int{3, 1} {
		msgs, _ = cvMask(msgs, cvPolicy{Keep: keep, MinBytes: 500})
		if size(msgs) <= room {
			req.Messages = msgs
			return
		}
	}
	for _, most := range []int{8000, 4000} {
		msgs = fiClipResults(msgs, most)
		if size(msgs) <= room {
			req.Messages = msgs
			return
		}
	}
	msgs = fiDropOld(msgs, func(m []Message) bool { return size(m) <= room })
	for _, most := range []int{2000, 1000} {
		if size(msgs) <= room {
			break
		}
		msgs = fiClipResults(msgs, most)
	}
	req.Messages = msgs
}

// fiClipResults keeps the head and the tail of tool results over most bytes.
func fiClipResults(msgs []Message, most int) []Message {
	var out []Message
	for i, m := range msgs {
		if m.Role != "tool" || len(m.Content) <= most {
			continue
		}
		if out == nil {
			out = append([]Message(nil), msgs...)
		}
		head, tail := most*2/3, most/3
		s := m.Content
		out[i].Content = strings.ToValidUTF8(s[:head], "") +
			fmt.Sprintf("\n[... %d bytes cut to fit this model's request limit; to see them, read a range (offset/limit) or filter with grep ...]\n", len(s)-head-tail) +
			strings.ToValidUTF8(s[len(s)-tail:], "")
	}
	if out == nil {
		return msgs
	}
	return out
}

// fiDropOld removes the oldest steps until fits. A step is a user message, or
// an assistant message with the results of its calls: they leave together, or
// the provider refuses the orphan result.
func fiDropOld(msgs []Message, fits func([]Message) bool) []Message {
	var steps [][]Message
	lastUser := -1
	for _, m := range msgs {
		if m.Role == "tool" && len(steps) > 0 {
			steps[len(steps)-1] = append(steps[len(steps)-1], m)
			continue
		}
		if m.Role == "user" {
			lastUser = len(steps)
		}
		steps = append(steps, []Message{m})
	}
	gone := make([]bool, len(steps))
	build := func() []Message {
		out := make([]Message, 0, len(msgs)+1)
		var lost []string
		n := 0
		for i, st := range steps {
			if !gone[i] {
				continue
			}
			n++
			for _, tc := range st[0].ToolCalls {
				lost = append(lost, tc.Name+" "+oneLine(tc.Args, 60))
			}
		}
		if n > 0 {
			note := fmt.Sprintf("<system-reminder>%d earlier step(s) of this conversation are not shown: they do not fit this model's request limit.", n)
			if len(lost) > 0 {
				lost = lost[max(0, len(lost)-8):]
				note += " Last calls among them: " + strings.Join(lost, "; ") + "."
			}
			out = append(out, Message{Role: "user", Content: note + "</system-reminder>"})
		}
		for i, st := range steps {
			if !gone[i] {
				out = append(out, st...)
			}
		}
		return out
	}
	for i := range steps {
		if i == lastUser || i == len(steps)-1 {
			continue
		}
		gone[i] = true
		if out := build(); fits(out) {
			return out
		}
	}
	return build()
}

// fiSizer returns the size of the request each tight ref would really get.
// The history estimate counts messages that the compact view leaves out, and
// would rule the ref out for a request it can take.
func (a *Agent) fiSizer(o acChatOpt) func(string) int {
	memo := map[string]int{}
	return func(ref string) int {
		if a.cfg.tightCap(ref) == 0 {
			return 0
		}
		if n, ok := memo[ref]; ok {
			return n
		}
		_, mid := SplitModel(ref)
		memo[ref] = pvEstTokens(a.buildRequest(ref, mid, o))
		return memo[ref]
	}
}
