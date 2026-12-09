package main

// acp.go: Agent Client Protocol server over NDJSON stdin/stdout (ACP v1).
// Owner: platform. The server is intentionally a supervisor around the same
// audited headless engine users get with `jazz -p`: every prompt is a child
// jazz process, streamed as stream-json, and later prompts resume the child's
// persisted session. Approvals never inherit a local yolo config: children
// run in ask mode and their machine approval channel is proxied to the ACP
// client as session/request_permission.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const acpProtocolVersion = 1

var acpExecutable = os.Executable

type acpWire struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acpError       `json:"error,omitempty"`
}

type acpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func acpErr(code int, msg string) *acpError { return &acpError{Code: code, Message: msg} }

type acpServer struct {
	in  io.Reader
	out io.Writer

	storePath string // ACP session id -> jazz session id/cwd (session/load)

	outMu sync.Mutex
	seq   atomic.Uint64

	pendingMu sync.Mutex
	pending   map[string]chan acpWire

	sessionsMu sync.Mutex
	sessions   map[string]*acpSession

	done      chan struct{}
	closeOnce sync.Once
}

type acpSession struct {
	id  string
	cwd string

	turnMu sync.Mutex // one prompt at a time; held for the whole turn

	stateMu         sync.Mutex
	jazzID          string
	cancel          context.CancelFunc
	cancelRequested bool // session/cancel raced the async prompt handler
}

func newACPServer(in io.Reader, out io.Writer) *acpServer {
	return &acpServer{
		in:        in,
		out:       out,
		storePath: filepath.Join(dataDir(), "acp-sessions.json"),
		pending:   map[string]chan acpWire{},
		sessions:  map[string]*acpSession{},
		done:      make(chan struct{}),
	}
}

func (s *acpServer) close() {
	s.closeOnce.Do(func() {
		close(s.done)
		s.sessionsMu.Lock()
		for _, ss := range s.sessions {
			ss.stateMu.Lock()
			if ss.cancel != nil {
				ss.cancel()
			}
			ss.stateMu.Unlock()
		}
		s.sessionsMu.Unlock()
		s.pendingMu.Lock()
		for id, ch := range s.pending {
			close(ch)
			delete(s.pending, id)
		}
		s.pendingMu.Unlock()
	})
}

func cmdACP() int {
	s := newACPServer(os.Stdin, os.Stdout)
	return s.run()
}

func (s *acpServer) run() int {
	defer s.close()
	dec := json.NewDecoder(s.in)
	for {
		var m acpWire
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				return 0
			}
			_ = s.writeMessage(map[string]any{"jsonrpc": "2.0", "id": nil,
				"error": acpErr(-32700, "JSON inválido: "+err.Error())})
			return 2
		}
		if m.Method == "" {
			if acpHasID(m.ID) {
				s.routeResponse(m)
			}
			continue
		}
		if !acpHasID(m.ID) {
			s.handleNotification(m)
			continue
		}
		m.Params = append(json.RawMessage(nil), m.Params...)
		if m.Method == "session/prompt" {
			go s.handleRequest(m) // long turn; stdin must keep reading cancel/permission responses
		} else {
			s.handleRequest(m) // handshake and session setup answer even when stdin is a one-shot pipe
		}
	}
}

func acpHasID(id json.RawMessage) bool {
	return len(id) != 0 && string(id) != "null"
}

func (s *acpServer) writeMessage(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	_, err = s.out.Write(append(b, '\n'))
	return err
}

func (s *acpServer) writeResult(id json.RawMessage, result any) {
	_ = s.writeMessage(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "result": result})
}

func (s *acpServer) writeError(id json.RawMessage, e *acpError) {
	_ = s.writeMessage(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(id), "error": e})
}

func acpResponseKey(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func (s *acpServer) routeResponse(m acpWire) {
	key := acpResponseKey(m.ID)
	s.pendingMu.Lock()
	ch := s.pending[key]
	if ch != nil {
		delete(s.pending, key)
	}
	s.pendingMu.Unlock()
	if ch != nil {
		ch <- m
		close(ch)
	}
}

func (s *acpServer) handleRequest(m acpWire) {
	if m.JSONRPC != "" && m.JSONRPC != "2.0" {
		s.writeError(m.ID, acpErr(-32600, "jsonrpc deve ser 2.0"))
		return
	}
	var result any
	var e *acpError
	switch m.Method {
	case "initialize":
		result, e = s.initialize(m.Params)
	case "session/new":
		result, e = s.newSession(m.Params)
	case "session/load":
		result, e = s.loadSession(m.Params)
	case "session/prompt":
		result, e = s.prompt(m.Params)
	case "authenticate":
		result = map[string]any{} // jazz credentials are local to the host, not ACP auth
	default:
		e = acpErr(-32601, "método não implementado: "+m.Method)
	}
	if e != nil {
		s.writeError(m.ID, e)
		return
	}
	s.writeResult(m.ID, result)
}

func (s *acpServer) handleNotification(m acpWire) {
	if m.Method != "session/cancel" {
		return
	}
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if json.Unmarshal(m.Params, &p) == nil {
		s.cancelSession(p.SessionID)
	}
}

func (s *acpServer) initialize(_ json.RawMessage) (any, *acpError) {
	return map[string]any{
		"protocolVersion": acpProtocolVersion,
		"agentCapabilities": map[string]any{
			"loadSession": true,
			"promptCapabilities": map[string]any{
				"image": false, "audio": false, "embeddedContext": false,
			},
			"mcpCapabilities":     map[string]any{"http": false, "sse": false, "acp": false},
			"sessionCapabilities": map[string]any{},
		},
		"authMethods": []any{},
		"agentInfo":   map[string]any{"name": "jazz-cli", "title": "jazz", "version": version},
	}, nil
}

type acpSessionParams struct {
	Cwd                   string   `json:"cwd"`
	AdditionalDirectories []string `json:"additionalDirectories"`
	MCPServers            []any    `json:"mcpServers"`
}

func acpValidateSessionParams(method string, params json.RawMessage, p *acpSessionParams) *acpError {
	if err := json.Unmarshal(params, p); err != nil {
		return acpErr(-32602, method+" inválido: "+err.Error())
	}
	if !filepath.IsAbs(p.Cwd) {
		return acpErr(-32602, method+": cwd precisa ser absoluto")
	}
	if st, err := os.Stat(p.Cwd); err != nil || !st.IsDir() {
		return acpErr(-32602, method+": cwd não é uma pasta acessível")
	}
	if len(p.AdditionalDirectories) != 0 {
		return acpErr(-32602, "additionalDirectories ainda não é suportado pelo jazz")
	}
	if len(p.MCPServers) != 0 {
		// capabilities do handshake já anunciam mcp acp/http/sse=false;
		// clientes reais (OpenBot) injetam mesmo assim — tolera e ignora
		// em vez de matar a sessão, senão o agente nunca inicia.
		p.MCPServers = nil
	}
	return nil
}

func (s *acpServer) newSession(params json.RawMessage) (any, *acpError) {
	var p acpSessionParams
	if e := acpValidateSessionParams("session/new", params, &p); e != nil {
		return nil, e
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return nil, acpErr(-32603, err.Error())
	}
	id := hex.EncodeToString(b[:])
	ss := &acpSession{id: id, cwd: p.Cwd}
	s.sessionsMu.Lock()
	s.sessions[id] = ss
	s.sessionsMu.Unlock()
	if err := s.rememberSession(id, p.Cwd, ""); err != nil {
		return nil, acpErr(-32603, "salvando sessão ACP: "+err.Error())
	}
	return map[string]any{"sessionId": id}, nil
}

func (s *acpServer) loadSession(params json.RawMessage) (any, *acpError) {
	var base acpSessionParams
	if e := acpValidateSessionParams("session/load", params, &base); e != nil {
		return nil, e
	}
	var p struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, acpErr(-32602, "session/load inválido: "+err.Error())
	}
	if p.SessionID == "" {
		return nil, acpErr(-32602, "session/load: sessionId vazio")
	}
	if ss := s.session(p.SessionID); ss != nil {
		if ss.cwd != base.Cwd {
			return nil, acpErr(-32602, "session/load: cwd diferente da sessão")
		}
		if err := s.replayJazzSession(ss); err != nil {
			return nil, acpErr(-32603, "lendo histórico da sessão jazz: "+err.Error())
		}
		return map[string]any{}, nil
	}
	rec, ok := s.loadSessionRecord(p.SessionID)
	if !ok {
		return nil, acpErr(-32602, "sessão ACP desconhecida: "+p.SessionID)
	}
	if rec.Cwd != base.Cwd {
		return nil, acpErr(-32602, "session/load: cwd diferente da sessão")
	}
	ss := &acpSession{id: p.SessionID, cwd: rec.Cwd, jazzID: rec.JazzID}
	s.sessionsMu.Lock()
	s.sessions[p.SessionID] = ss
	s.sessionsMu.Unlock()
	if err := s.replayJazzSession(ss); err != nil {
		s.sessionsMu.Lock()
		delete(s.sessions, p.SessionID)
		s.sessionsMu.Unlock()
		return nil, acpErr(-32603, "lendo histórico da sessão jazz: "+err.Error())
	}
	return map[string]any{}, nil
}

// replayJazzSession streams the active branch of the underlying jazz session
// before session/load answers, as ACP requires. Each complete message is one
// chunk; tool calls are replayed in their final state, with the output already
// attached. Reasoning blobs are deliberately not replayed: providers can treat
// them as private model state and the live ACP slice does not stream them.
func (s *acpServer) replayJazzSession(ss *acpSession) error {
	ss.stateMu.Lock()
	jazzID := ss.jazzID
	ss.stateMu.Unlock()
	if jazzID == "" {
		return nil // a session that never prompted has an empty history
	}
	if strings.ContainsAny(jazzID, `/\`) {
		return fmt.Errorf("session_id interno inválido")
	}
	path := filepath.Join(sessionsDir(ss.cwd), jazzID+".jsonl")
	ents, err := sessReadEntries(path)
	if err != nil {
		return err
	}
	rep := sessReplay(sessPath(ents, ""))
	fallback := map[string]Message{}
	for _, m := range rep.msgs {
		if m.Role == "tool" && m.ToolCallID != "" {
			fallback[m.ToolCallID] = m
		}
	}
	for i, m := range rep.msgs {
		mid := ""
		if i < len(rep.ids) && rep.ids[i] != "" {
			mid = "jazz-" + rep.ids[i]
		}
		content := func(text string) map[string]any {
			return map[string]any{"type": "text", "text": truncateHeadTail(text, 64<<10)}
		}
		put := func(update map[string]any) {
			if mid != "" {
				update["messageId"] = mid
			}
			s.notifyUpdate(ss.id, update)
		}
		switch m.Role {
		case "user":
			if strings.TrimSpace(m.Content) != "" {
				put(map[string]any{"sessionUpdate": "user_message_chunk", "content": content(m.Content)})
			}
		case "assistant":
			if strings.TrimSpace(m.Content) != "" {
				put(map[string]any{"sessionUpdate": "agent_message_chunk", "content": content(m.Content)})
			}
			for _, tc := range m.ToolCalls {
				out, isErr, finished := "", true, false
				if wal, ok := rep.wal[tc.ID]; ok {
					out, isErr, finished = wal.Result, wal.IsErr, true
				} else if tm, ok := fallback[tc.ID]; ok {
					out, finished = tm.Content, true
				}
				status := "failed"
				if finished && !isErr {
					status = "completed"
				}
				title := strings.TrimSpace(tc.Name + " " + oneLine(tc.Args, 120))
				up := map[string]any{
					"sessionUpdate": "tool_call",
					"toolCallId":    tc.ID,
					"title":         title,
					"name":          tc.Name,
					"kind":          acpToolKind(tc.Name),
					"status":        status,
					"rawInput":      truncateHeadTail(tc.Args, 64<<10),
				}
				if out != "" {
					out = truncateHeadTail(out, 64<<10)
					up["content"] = []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": out}}}
					up["rawOutput"] = out
				}
				// ToolCall has no messageId field in ACP; only user/agent chunks do.
				s.notifyUpdate(ss.id, up)
			}
		}
	}
	return nil
}

type acpSessionRecord struct {
	Cwd       string `json:"cwd"`
	JazzID    string `json:"jazz_session_id,omitempty"`
	UpdatedAt string `json:"updated_at"`
}

var acpStoreMu sync.Mutex

func (s *acpServer) loadSessionRecords() map[string]acpSessionRecord {
	out := map[string]acpSessionRecord{}
	if s.storePath == "" {
		return out
	}
	b, err := os.ReadFile(s.storePath)
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (s *acpServer) loadSessionRecord(id string) (acpSessionRecord, bool) {
	acpStoreMu.Lock()
	defer acpStoreMu.Unlock()
	rec, ok := s.loadSessionRecords()[id]
	return rec, ok
}

func (s *acpServer) rememberSession(id, cwd, jazzID string) error {
	if s.storePath == "" {
		return nil
	}
	acpStoreMu.Lock()
	defer acpStoreMu.Unlock()
	all := s.loadSessionRecords()
	rec := all[id]
	rec.Cwd = cwd
	if jazzID != "" {
		rec.JazzID = jazzID
	}
	rec.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	all[id] = rec
	if err := os.MkdirAll(filepath.Dir(s.storePath), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.storePath + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.storePath)
}

func (s *acpServer) session(id string) *acpSession {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	return s.sessions[id]
}

func (s *acpServer) cancelSession(id string) {
	ss := s.session(id)
	if ss == nil {
		return
	}
	ss.stateMu.Lock()
	if ss.cancel != nil {
		ss.cancel()
	} else {
		ss.cancelRequested = true
	}
	ss.stateMu.Unlock()
}

func acpPromptText(blocks []map[string]any) string {
	var b strings.Builder
	for _, blk := range blocks {
		switch blk["type"] {
		case "text":
			if t, ok := blk["text"].(string); ok {
				if b.Len() > 0 && t != "" {
					b.WriteByte('\n')
				}
				b.WriteString(t)
			}
		case "resource_link":
			name, _ := blk["name"].(string)
			uri, _ := blk["uri"].(string)
			if uri != "" {
				if b.Len() > 0 {
					b.WriteByte('\n')
				}
				fmt.Fprintf(&b, "Recurso citado pelo cliente: %s — %s", name, uri)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

func (s *acpServer) prompt(params json.RawMessage) (any, *acpError) {
	var p struct {
		SessionID string           `json:"sessionId"`
		Prompt    []map[string]any `json:"prompt"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, acpErr(-32602, "session/prompt inválido: "+err.Error())
	}
	ss := s.session(p.SessionID)
	if ss == nil {
		return nil, acpErr(-32602, "sessão desconhecida: "+p.SessionID)
	}
	text := acpPromptText(p.Prompt)
	if text == "" {
		return nil, acpErr(-32602, "prompt vazio ou sem bloco de texto suportado")
	}
	if !ss.turnMu.TryLock() {
		return nil, acpErr(-32603, "já existe um prompt rodando nesta sessão")
	}
	defer ss.turnMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	ss.stateMu.Lock()
	ss.cancel = cancel
	if ss.cancelRequested {
		cancel()
	}
	ss.stateMu.Unlock()
	defer func() {
		ss.stateMu.Lock()
		ss.cancel = nil
		ss.cancelRequested = false
		ss.stateMu.Unlock()
		cancel()
	}()
	go func() {
		select {
		case <-s.done:
			cancel()
		case <-ctx.Done():
		}
	}()

	stop, e := s.runPromptChild(ctx, ss, text)
	if e != nil {
		return nil, e
	}
	return map[string]any{"stopReason": stop}, nil
}

func (s *acpServer) runPromptChild(ctx context.Context, ss *acpSession, prompt string) (string, *acpError) {
	exe, err := acpExecutable()
	if err != nil {
		return "", acpErr(-32603, "não achei o executável do jazz: "+err.Error())
	}
	promptFile, err := acpPromptFile(prompt)
	if err != nil {
		return "", acpErr(-32603, "preparando prompt: "+err.Error())
	}
	defer os.Remove(promptFile)
	args := []string{"-C", ss.cwd, "-p", "--ask", "--output-format", "stream-json", "--timeout", "10m"}
	ss.stateMu.Lock()
	resume := ss.jazzID
	ss.stateMu.Unlock()
	if resume != "" {
		args = append(args, "-r", resume)
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = ss.cwd
	cmd.Env = append(os.Environ(), "JAZZ_APPROVE_STDIN=1", "JAZZ_STDIN_PROMPT=0", "JAZZ_PROMPT_FILE="+promptFile)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return "", acpErr(-32603, err.Error())
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", acpErr(-32603, err.Error())
	}
	stderr := &acpCapWriter{max: 64 << 10}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return "cancelled", nil
		}
		return "", acpErr(-32603, "não consegui iniciar o jazz filho: "+err.Error())
	}
	defer stdin.Close()

	scanDone := make(chan error, 1)
	result := make(chan map[string]any, 1)
	go s.scanChildEvents(ctx, ss, stdout, stdin, result, scanDone)
	scanErr := <-scanDone // stdout closes when the child exits; then reap it
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return "cancelled", nil
	}
	var res map[string]any
	select {
	case res = <-result:
	default:
	}
	if res == nil {
		msg := "o jazz filho terminou sem resultado stream-json"
		if waitErr != nil {
			msg += ": " + waitErr.Error()
		}
		if scanErr != nil && !errors.Is(scanErr, io.EOF) {
			msg += "; " + scanErr.Error()
		}
		if tail := strings.TrimSpace(stderr.String()); tail != "" {
			msg += "; stderr: " + oneLine(tail, 160)
		}
		s.notifyText(ss.id, "erro do jazz: "+msg)
		return "end_turn", nil
	}
	if status, _ := res["status"].(string); status == string(StopInterrupted) {
		return "cancelled", nil
	}
	if errText, _ := res["error"].(string); errText != "" {
		s.notifyText(ss.id, "erro do jazz: "+errText)
	}
	return "end_turn", nil
}

func acpPromptFile(prompt string) (string, error) {
	f, err := os.CreateTemp("", "jazz-acp-prompt-*")
	if err != nil {
		return "", err
	}
	path := f.Name()
	if _, err := f.WriteString(prompt); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func (s *acpServer) scanChildEvents(ctx context.Context, ss *acpSession, stdout io.Reader, stdin io.Writer, result chan<- map[string]any, done chan<- error) {
	dec := json.NewDecoder(stdout)
	var scanErr error
	sentText := false
	for {
		var ev map[string]any
		if err := dec.Decode(&ev); err != nil {
			scanErr = err
			break
		}
		typ, _ := ev["type"].(string)
		switch typ {
		case "init":
			if id, _ := ev["session_id"].(string); id != "" {
				ss.stateMu.Lock()
				ss.jazzID = id
				ss.stateMu.Unlock()
				_ = s.rememberSession(ss.id, ss.cwd, id)
			}
		case "text":
			if delta, _ := ev["delta"].(string); delta != "" {
				sentText = true
				s.notifyUpdate(ss.id, map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": delta},
				})
			}
		case "tool_start":
			id, _ := ev["id"].(string)
			name, _ := ev["name"].(string)
			args, _ := ev["args"].(string)
			if id == "" {
				id = fmt.Sprintf("tool-%d", s.seq.Add(1))
			}
			title := strings.TrimSpace(name + " " + oneLine(args, 120))
			s.notifyUpdate(ss.id, map[string]any{
				"sessionUpdate": "tool_call",
				"toolCallId":    id,
				"title":         title,
				"name":          name,
				"kind":          acpToolKind(name),
				"status":        "in_progress",
				"rawInput":      args,
			})
		case "tool_end":
			id, _ := ev["id"].(string)
			out, _ := ev["output"].(string)
			isErr, _ := ev["is_error"].(bool)
			status := "completed"
			if isErr {
				status = "failed"
			}
			s.notifyUpdate(ss.id, map[string]any{
				"sessionUpdate": "tool_call_update",
				"toolCallId":    id,
				"status":        status,
				"content":       []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": out}}},
				"rawOutput":     out,
			})
		case "permission_request":
			s.proxyPermission(ctx, ss, ev, stdin)
		case "warn", "error", "notice":
			if t, _ := ev["text"].(string); strings.TrimSpace(t) != "" {
				s.notifyUpdate(ss.id, map[string]any{
					"sessionUpdate": "agent_thought_chunk",
					"content":       map[string]any{"type": "text", "text": t},
				})
			}
		case "result":
			if !sentText {
				if final, _ := ev["text"].(string); strings.TrimSpace(final) != "" {
					s.notifyText(ss.id, final)
				}
			}
			result <- ev
		}
		if ctx.Err() != nil && typ != "result" {
			// Keep draining until the killed child closes stdout; cancellation is
			// reported from wait/ctx, not by abandoning the pipe halfway.
		}
	}
	done <- scanErr
}

func acpToolKind(name string) string {
	switch name {
	case "read", "view":
		return "read"
	case "edit", "write", "multiedit", "multi_edit":
		return "edit"
	case "grep", "glob", "search", "list":
		return "search"
	case "fetch", "web", "docs":
		return "fetch"
	case "bash", "script", "task":
		return "execute"
	default:
		return "other"
	}
}

func (s *acpServer) notifyUpdate(sessionID string, update map[string]any) {
	_ = s.writeMessage(map[string]any{
		"jsonrpc": "2.0",
		"method":  "session/update",
		"params":  map[string]any{"sessionId": sessionID, "update": update},
	})
}

func (s *acpServer) notifyText(sessionID, text string) {
	s.notifyUpdate(sessionID, map[string]any{
		"sessionUpdate": "agent_message_chunk",
		"content":       map[string]any{"type": "text", "text": text},
	})
}

func (s *acpServer) proxyPermission(ctx context.Context, ss *acpSession, ev map[string]any, stdin io.Writer) {
	reqID, _ := ev["id"].(string)
	name, _ := ev["name"].(string)
	args, _ := ev["args"].(string)
	reason, _ := ev["reason"].(string)
	title := strings.TrimSpace(name + " " + oneLine(args, 160))
	params := map[string]any{
		"sessionId": ss.id,
		"toolCall": map[string]any{
			"toolCallId": reqID,
			"title":      title,
			"name":       name,
			"kind":       acpToolKind(name),
			"status":     "pending",
			"rawInput":   args,
		},
		"options": []any{
			map[string]any{"kind": "allow_once", "name": "Permitir uma vez", "optionId": "allow"},
			map[string]any{"kind": "allow_always", "name": "Sempre permitir", "optionId": "allow_always"},
			map[string]any{"kind": "reject_once", "name": "Negar", "optionId": "deny"},
		},
	}
	if reason != "" {
		params["_meta"] = map[string]any{"reason": reason}
	}
	resp, err := s.callClient(ctx, "session/request_permission", params)
	decision := "deny"
	if err == nil {
		var r struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		if json.Unmarshal(resp, &r) == nil && r.Outcome.Outcome == "selected" {
			switch r.Outcome.OptionID {
			case "allow", "allow_always", "deny":
				decision = r.Outcome.OptionID
			}
		}
	}
	_ = json.NewEncoder(stdin).Encode(map[string]any{
		"type": "permission_response", "id": reqID, "decision": decision,
	})
}

func (s *acpServer) callClient(ctx context.Context, method string, params any) (json.RawMessage, *acpError) {
	id := "jazz-" + strconv.FormatUint(s.seq.Add(1), 10)
	ch := make(chan acpWire, 1)
	s.pendingMu.Lock()
	s.pending[id] = ch
	s.pendingMu.Unlock()
	err := s.writeMessage(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
		return nil, acpErr(-32603, "escrevendo pedido ao cliente: "+err.Error())
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return nil, acpErr(-32603, "cliente desconectou durante "+method)
		}
		if m.Error != nil {
			return nil, m.Error
		}
		return m.Result, nil
	case <-ctx.Done():
		s.pendingMu.Lock()
		delete(s.pending, id)
		s.pendingMu.Unlock()
		return nil, acpErr(-32603, method+" cancelado")
	case <-s.done:
		return nil, acpErr(-32603, "cliente desconectou durante "+method)
	}
}

type acpCapWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (w *acpCapWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	room := w.max - w.buf.Len()
	if room > 0 {
		if len(p) > room {
			w.buf.Write(p[:room])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

func (w *acpCapWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}
