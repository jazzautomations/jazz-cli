package main

// jsonui.go: machine-readable headless output for --output-format json|stream-json (G5). Owner: ui.
// Contract surface (CONTRACT.md): JSONUI, NewJSONUI; implements HeadlessSink.
//
// stream-json writes one JSON object per line as things happen:
//   {"type":"init","session_id","model","cwd","tools"}
//   {"type":"text","delta"}
//   {"type":"tool_start","id","name","args"}
//   {"type":"tool_end","id","name","is_error","summary","output"}   (output ≤ 4 KB)
//   {"type":"notice"|"warn"|"error","text"}
//   {"type":"status","state":"running"|"idle","text"}   (liveness: what the turn is doing)
//   {"type":"denied","name","args","reason"}
//   {"type":"result","status","text","error","usage","cost","turns","tools","duration_ms","session_id","model","recover"?}
// json writes only the final result object.

import (
	"context"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// jsonOutputMax caps tool output in tool_end events.
const jsonOutputMax = 4 << 10

// JSONUI writes one JSON object per line. stream=false buffers everything and
// writes only the final result object; stream=true writes every event.
type JSONUI struct {
	w      io.Writer
	stream bool
	mu     sync.Mutex // guards w and the fields below
	// approveIn, when set, is a machine-controlled approval channel: Approve
	// emits permission_request and waits for one permission_response JSON
	// object. The ACP server uses it over the child process's stdin. nil keeps
	// the safe old behavior (headless denies).
	approveIn    io.Reader
	approveMu    sync.Mutex // one machine approval round trip at a time
	approveOnce  sync.Once
	approveLines chan jsonApproveLine
	approveSeq   atomic.Uint64
	cur          strings.Builder
	last         string
	kept         string // final answer saved before a harness gate reopened the turn
	failed       bool   // that gate ended the turn as failed (GateFailed)
	steps        int
	tools        int
	// Extra: fields added to the result object (outcome, checkpoint,
	// handoff, resume; obs.go). Set before Finish.
	Extra map[string]any
}

func NewJSONUI(w io.Writer, stream bool) *JSONUI { return &JSONUI{w: w, stream: stream} }

// emit writes one event line (j.mu held).
func (j *JSONUI) emit(v map[string]any) {
	b, err := json.Marshal(v)
	if err != nil {
		b, _ = json.Marshal(map[string]any{"type": "error", "text": "json: " + err.Error()})
	}
	_, _ = j.w.Write(append(b, '\n'))
}

func (j *JSONUI) event(v map[string]any) {
	if !j.stream {
		return
	}
	j.mu.Lock()
	j.emit(v)
	j.mu.Unlock()
}

func (j *JSONUI) StreamText(s string) {
	if s == "" {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.cur.WriteString(s)
	if j.stream {
		j.emit(map[string]any{"type": "text", "delta": jsonValidUTF8(sanitizeTerm(s))})
	}
}
func (j *JSONUI) StreamReasoning(string) {}

// Thinking/StopThinking are the headless status line (G10): the TUI shows
// what the turn is doing, stream-json reports it as a status event so
// integrations keep the same heartbeat. Buffered json stays silent.
func (j *JSONUI) Thinking(label string) {
	j.event(map[string]any{"type": "status", "state": "running", "text": jsonValidUTF8(sanitizeTerm(label))})
}

func (j *JSONUI) StopThinking() {
	j.event(map[string]any{"type": "status", "state": "idle"})
}

// KeepAnswer: a harness gate reopened the turn after the final answer; the
// result "text" keeps that answer (answer.go). Stream events are unchanged.
func (j *JSONUI) KeepAnswer() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.flushText()
	j.kept = acMergeAnswer(j.kept, j.last)
	j.last = ""
}

// GateFailed: the gate that reopened the turn still fails and ends it; the
// result "text" keeps the answer with the reply (answer.go).
func (j *JSONUI) GateFailed() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.failed = true
}

// endAnswer folds the kept answer into last at the end of a turn (j.mu held).
func (j *JSONUI) endAnswer() {
	if j.kept != "" {
		if j.failed {
			j.last = acMergeFailed(j.kept, j.last)
		} else {
			j.last = acMergeAnswer(j.kept, j.last)
		}
		j.kept = ""
	}
	j.failed = false
}

// flushText ends the current assistant message (j.mu held).
func (j *JSONUI) flushText() {
	if t := strings.TrimSpace(j.cur.String()); t != "" {
		j.last = t
	}
	j.cur.Reset()
}

func (j *JSONUI) ToolStart(id, name, detail string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.flushText()
	if j.stream {
		j.emit(map[string]any{"type": "tool_start", "id": id, "name": name, "args": jsonValidUTF8(detail)})
	}
}

func (j *JSONUI) ToolEnd(id, name string, out ToolOutput, d time.Duration) {
	if !j.stream {
		return
	}
	sum := out.Display.Summary
	if sum == "" {
		sum = firstSentence(out.Text)
	}
	j.event(map[string]any{"type": "tool_end", "id": id, "name": name, "is_error": out.IsErr,
		"summary": jsonValidUTF8(sum), "output": jsonClip(out.Text, jsonOutputMax), "duration_ms": d.Milliseconds()})
}

func (j *JSONUI) Notice(m string) { j.event(map[string]any{"type": "notice", "text": m}) }
func (j *JSONUI) Warn(m string)   { j.event(map[string]any{"type": "warn", "text": m}) }
func (j *JSONUI) Error(m string)  { j.event(map[string]any{"type": "error", "text": m}) }

type jsonApproveLine struct {
	msg map[string]any
	err error
}

func (j *JSONUI) startApproveInput() {
	j.approveOnce.Do(func() {
		j.approveLines = make(chan jsonApproveLine, 8)
		go func() {
			defer close(j.approveLines)
			dec := json.NewDecoder(j.approveIn)
			for {
				var m map[string]any
				if err := dec.Decode(&m); err != nil {
					j.approveLines <- jsonApproveLine{err: err}
					return
				}
				j.approveLines <- jsonApproveLine{msg: m}
			}
		}()
	})
}

// Approve denies by default in headless mode. With a machine approval channel
// (JAZZ_APPROVE_STDIN=1, used by jazz acp) it emits permission_request and
// waits for {"type":"permission_response","id":...,"decision":"allow|allow_always|deny","feedback"?}.
// EOF, cancellation or an invalid answer deny; they never silently allow.
func (j *JSONUI) Approve(ctx context.Context, tool, detail, reason string) (Approval, string) {
	if j.approveIn == nil {
		j.event(map[string]any{"type": "denied", "name": tool, "args": jsonValidUTF8(detail), "reason": reason})
		return Deny, ""
	}
	j.approveMu.Lock()
	defer j.approveMu.Unlock()
	j.startApproveInput()
	id := "ap" + strconv.FormatUint(j.approveSeq.Add(1), 10)
	j.event(map[string]any{"type": "permission_request", "id": id, "name": tool,
		"args": jsonClip(detail, 8<<10), "reason": jsonValidUTF8(reason)})
	for {
		select {
		case line, ok := <-j.approveLines:
			if !ok || line.err != nil {
				j.event(map[string]any{"type": "denied", "name": tool, "args": jsonValidUTF8(detail), "reason": "approval input fechado"})
				return Deny, ""
			}
			m := line.msg
			if m["type"] != "permission_response" || m["id"] != id {
				continue
			}
			feedback, _ := m["feedback"].(string)
			decision, _ := m["decision"].(string)
			j.event(map[string]any{"type": "permission_result", "id": id, "decision": decision})
			switch decision {
			case "allow":
				return Allow, ""
			case "allow_always":
				return AllowAlways, ""
			case "deny":
				return Deny, strings.TrimSpace(feedback)
			default:
				return Deny, ""
			}
		case <-ctx.Done():
			j.event(map[string]any{"type": "permission_result", "id": id, "decision": "cancelled"})
			return Deny, ""
		}
	}
}

func (j *JSONUI) TurnEnd(st TurnStats) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.flushText()
	j.endAnswer()
	j.steps += st.Steps
	j.tools += st.Tools
}

func (j *JSONUI) SetMode(string) {}
func (j *JSONUI) Jobs(int)       {}
func (j *JSONUI) Bell()          {}

func (j *JSONUI) Begin(info RunInfo) {
	tools := info.Tools
	if tools == nil {
		tools = []string{}
	}
	j.event(map[string]any{"type": "init", "session_id": info.SessionID, "model": info.Model, "cwd": info.Cwd, "tools": tools})
}

// Finish writes the result object (both modes). Turns and Tools fall back to
// the totals seen in TurnEnd when the result leaves them at zero.
func (j *JSONUI) Finish(res RunResult) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.flushText()
	j.endAnswer()
	text := res.Text
	if text == "" {
		text = j.last
	}
	if res.Turns == 0 {
		res.Turns = j.steps
	}
	if res.Tools == 0 {
		res.Tools = j.tools
	}
	status := string(res.Status)
	if status == "" {
		status = string(StopDone)
	}
	obj := map[string]any{"type": "result", "status": status, "text": jsonValidUTF8(sanitizeTerm(text)), "error": res.Err,
		"usage": res.Usage, "cost": res.Cost, "turns": res.Turns, "tools": res.Tools,
		"duration_ms": res.Duration.Milliseconds(), "session_id": res.SessionID, "model": res.Model}
	for k, v := range j.Extra {
		if _, taken := obj[k]; !taken {
			obj[k] = v
		}
	}
	if res.Recover != "" {
		obj["recover"] = res.Recover // --recover handed the turn off: loop | until_repeat | tool_errors
	}
	j.emit(obj)
}

// jsonClip keeps at most max bytes, cut on a rune boundary, with a marker.
func jsonClip(s string, max int) string {
	s = jsonValidUTF8(s)
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n…[truncated]"
}

func jsonValidUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "�")
}
