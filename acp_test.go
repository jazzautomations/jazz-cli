package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type acpTestHarness struct {
	t      *testing.T
	srv    *acpServer
	stdin  io.WriteCloser
	out    *io.PipeReader
	done   chan int
	events chan acpWire
	nextID int
	seen   []acpWire
}

// init re-exec: quando o filho ACP fake é o próprio binário de teste
// (portável — script sh não executa em Windows), ele encena e sai.
func init() {
	if os.Getenv("JAZZ_ACP_FAKE") != "" {
		acpFakeChildMain()
	}
}

func acpFakeChildMain() {
	scenario := os.Getenv("JAZZ_ACP_FAKE")
	log := os.Getenv("JAZZ_ACP_FAKE_LOG")
	appendLog := func(path, data string) {
		if path == "" {
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			f.WriteString(data)
			f.Close()
		}
	}
	switch scenario {
	case "streams":
		appendLog(log, strings.Join(os.Args[1:], " ")+"\n")
		if pf := os.Getenv("JAZZ_PROMPT_FILE"); pf != "" {
			if b, err := os.ReadFile(pf); err == nil {
				appendLog(log+".prompt", string(b))
			}
		}
		for _, l := range []string{
			`{"type":"init","session_id":"jazz-test-1","model":"fake","cwd":"x","tools":[]}`,
			`{"type":"text","delta":"olá"}`,
			`{"type":"tool_start","id":"t1","name":"read","args":"a.txt"}`,
			`{"type":"tool_end","id":"t1","name":"read","is_error":false,"summary":"ok","output":"conteúdo"}`,
			`{"type":"result","status":"done","text":"olá","usage":{},"cost":0,"turns":1,"tools":1,"duration_ms":1,"session_id":"jazz-test-1","model":"fake"}`,
		} {
			fmt.Println(l)
		}
	case "permission":
		fmt.Println(`{"type":"init","session_id":"jazz-test-perm","model":"fake","cwd":"x","tools":[]}`)
		fmt.Println(`{"type":"permission_request","id":"ap1","name":"bash","args":"echo ok > x","reason":"escreve arquivo"}`)
		sc := bufio.NewScanner(os.Stdin)
		line := ""
		if sc.Scan() {
			line = sc.Text()
		}
		appendLog(log, line+"\n")
		fmt.Println(`{"type":"tool_start","id":"t1","name":"bash","args":"echo ok > x"}`)
		fmt.Println(`{"type":"tool_end","id":"t1","name":"bash","is_error":false,"summary":"ok","output":""}`)
		fmt.Println(`{"type":"result","status":"done","text":"feito","usage":{},"cost":0,"turns":1,"tools":1,"duration_ms":1,"session_id":"jazz-test-perm","model":"fake"}`)
	case "slow":
		fmt.Println(`{"type":"init","session_id":"jazz-test-slow","model":"fake","cwd":"x","tools":[]}`)
		time.Sleep(30 * time.Second)
	}
	os.Exit(0)
}

func acpFakeChildSetup(t *testing.T, scenario, log string) {
	t.Helper()
	t.Setenv("JAZZ_ACP_FAKE", scenario)
	t.Setenv("JAZZ_ACP_FAKE_LOG", log)
	old := acpExecutable
	acpExecutable = func() (string, error) { return os.Args[0], nil }
	t.Cleanup(func() { acpExecutable = old })
}

func newACPTestHarness(t *testing.T) *acpTestHarness {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	s := newACPServer(inR, outW)
	s.storePath = filepath.Join(t.TempDir(), "acp-sessions.json")
	h := &acpTestHarness{t: t, srv: s, stdin: inW, out: outR, done: make(chan int, 1), events: make(chan acpWire, 128)}
	go func() { h.done <- s.run() }()
	go func() {
		dec := json.NewDecoder(outR)
		for {
			var m acpWire
			if err := dec.Decode(&m); err != nil {
				close(h.events)
				return
			}
			h.events <- m
		}
	}()
	return h
}

func (h *acpTestHarness) write(v map[string]any) {
	h.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.stdin.Write(append(b, '\n')); err != nil {
		h.t.Fatal(err)
	}
}

func (h *acpTestHarness) wait(match func(acpWire) bool) acpWire {
	h.t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-h.events:
			if !ok {
				h.t.Fatal("saída do servidor fechou")
			}
			h.seen = append(h.seen, m)
			if match(m) {
				return m
			}
		case <-deadline:
			h.t.Fatal("timeout esperando mensagem ACP")
		}
	}
}

func acpIDString(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

func (h *acpTestHarness) request(method string, params any) acpWire {
	h.t.Helper()
	h.nextID++
	id := fmt.Sprintf("c%d", h.nextID)
	h.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return h.wait(func(m acpWire) bool { return acpIDString(m.ID) == id && m.Method == "" })
}

func (h *acpTestHarness) close() {
	_ = h.stdin.Close()
	select {
	case <-h.done:
	case <-time.After(3 * time.Second):
		h.t.Fatal("servidor ACP não saiu no EOF")
	}
}

func acpNewTestSession(t *testing.T, h *acpTestHarness, cwd string) string {
	t.Helper()
	resp := h.request("session/new", map[string]any{"cwd": cwd, "mcpServers": []any{}})
	if resp.Error != nil {
		t.Fatalf("session/new erro: %+v", resp.Error)
	}
	var out struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(resp.Result, &out); err != nil || out.SessionID == "" {
		t.Fatalf("session/new resultado %s erro %v", resp.Result, err)
	}
	return out.SessionID
}

func acpWriteTestSession(t *testing.T, root string) string {
	t.Helper()
	js, err := NewSession(root, "fake", "")
	if err != nil {
		t.Fatal(err)
	}
	js.Append(Message{Role: "user", Content: "pergunta de teste"})
	tc := ToolCall{ID: "t1", Name: "read", Args: "a.txt"}
	js.Append(Message{Role: "assistant", ToolCalls: []ToolCall{tc}})
	js.ToolStart(tc, 1)
	js.ToolResult(tc, 1, ToolOutput{Text: "conteúdo do arquivo"}, time.Millisecond)
	js.Append(Message{Role: "tool", ToolCallID: tc.ID, ToolName: tc.Name, Content: "conteúdo do arquivo"})
	js.Append(Message{Role: "assistant", Content: "resposta de teste"})
	js.Close()
	return js.ID
}

func TestACPLoadSessionRestoresJazzID(t *testing.T) {
	t.Setenv("JAZZ_HOME", t.TempDir())
	root := t.TempDir()
	jazzID := acpWriteTestSession(t, root)
	store := filepath.Join(t.TempDir(), "acp-sessions.json")
	s1 := newACPServer(strings.NewReader(""), io.Discard)
	s1.storePath = store
	res, e := s1.newSession(mustJSON(map[string]any{"cwd": root, "mcpServers": []any{}}))
	if e != nil {
		t.Fatalf("newSession: %+v", e)
	}
	sid := res.(map[string]any)["sessionId"].(string)
	if err := s1.rememberSession(sid, root, jazzID); err != nil {
		t.Fatal(err)
	}

	s2 := newACPServer(strings.NewReader(""), io.Discard)
	s2.storePath = store
	_, e = s2.loadSession(mustJSON(map[string]any{"cwd": root, "mcpServers": []any{}, "sessionId": sid}))
	if e != nil {
		t.Fatalf("loadSession: %+v", e)
	}
	ss := s2.session(sid)
	if ss == nil || ss.jazzID != jazzID || ss.cwd != root {
		t.Fatalf("sessão carregada: %+v", ss)
	}
	_, e = s2.loadSession(mustJSON(map[string]any{"cwd": t.TempDir(), "mcpServers": []any{}, "sessionId": sid}))
	if e == nil {
		t.Fatal("loadSession aceitou cwd diferente")
	}
}

func TestACPLoadSessionReplaysHistory(t *testing.T) {
	t.Setenv("JAZZ_HOME", t.TempDir())
	root := t.TempDir()
	jazzID := acpWriteTestSession(t, root)
	store := filepath.Join(t.TempDir(), "acp-sessions.json")

	s1 := newACPServer(strings.NewReader(""), io.Discard)
	s1.storePath = store
	res, e := s1.newSession(mustJSON(map[string]any{"cwd": root, "mcpServers": []any{}}))
	if e != nil {
		t.Fatalf("newSession: %+v", e)
	}
	sid := res.(map[string]any)["sessionId"].(string)
	if err := s1.rememberSession(sid, root, jazzID); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	s2 := newACPServer(strings.NewReader(""), &out)
	s2.storePath = store
	if _, e = s2.loadSession(mustJSON(map[string]any{"cwd": root, "mcpServers": []any{}, "sessionId": sid})); e != nil {
		t.Fatalf("loadSession: %+v", e)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("replay lines=%d out=%s", len(lines), out.String())
	}
	kinds := make([]string, 0, len(lines))
	for _, line := range lines {
		var m acpWire
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		if m.Method != "session/update" {
			t.Fatalf("mensagem fora de session/update: %s", line)
		}
		b, _ := json.Marshal(m.Params)
		line := string(b)
		switch {
		case strings.Contains(line, "user_message_chunk") && strings.Contains(line, "pergunta de teste"):
			kinds = append(kinds, "user")
		case strings.Contains(line, "tool_call") && strings.Contains(line, "conteúdo do arquivo") && strings.Contains(line, "completed"):
			kinds = append(kinds, "tool")
		case strings.Contains(line, "agent_message_chunk") && strings.Contains(line, "resposta de teste"):
			kinds = append(kinds, "agent")
		default:
			kinds = append(kinds, "?")
		}
	}
	if strings.Join(kinds, ",") != "user,tool,agent" {
		t.Fatalf("replay kinds=%v out=%s", kinds, out.String())
	}
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return json.RawMessage(b)
}

func TestACPInitializeAnswersBeforeEOF(t *testing.T) {
	in := bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}` + "\n")
	var out bytes.Buffer
	s := newACPServer(in, &out)
	if rc := s.run(); rc != 0 {
		t.Fatalf("run rc %d", rc)
	}
	var m acpWire
	if err := json.Unmarshal(bytesTrimSpace(out.Bytes()), &m); err != nil {
		t.Fatalf("sem resposta initialize: %q (%v)", out.String(), err)
	}
	if m.Error != nil || string(m.ID) != "1" || !bytes.Contains(m.Result, []byte(`"protocolVersion":1`)) {
		t.Fatalf("resposta initialize: %+v", m)
	}
}

func TestACPInitializeAndNewSession(t *testing.T) {
	h := newACPTestHarness(t)
	defer h.close()
	resp := h.request("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}})
	if resp.Error != nil {
		t.Fatalf("initialize erro: %+v", resp.Error)
	}
	var init struct {
		ProtocolVersion int `json:"protocolVersion"`
		AgentInfo       struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
	}
	if err := json.Unmarshal(resp.Result, &init); err != nil {
		t.Fatal(err)
	}
	if init.ProtocolVersion != 1 || init.AgentInfo.Name != "jazz-cli" || init.AgentInfo.Version == "" {
		t.Fatalf("initialize inesperado: %+v", init)
	}
	_ = acpNewTestSession(t, h, t.TempDir())
}

func TestACPPromptStreamsAndResumes(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "args.log")
	acpFakeChildSetup(t, "streams", log)

	h := newACPTestHarness(t)
	defer h.close()
	sid := acpNewTestSession(t, h, root)
	prompt := map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "- começa com dash"}}}
	resp := h.request("session/prompt", prompt)
	if resp.Error != nil {
		t.Fatalf("prompt erro: %+v", resp.Error)
	}
	var pr struct {
		StopReason string `json:"stopReason"`
	}
	if err := json.Unmarshal(resp.Result, &pr); err != nil || pr.StopReason != "end_turn" {
		t.Fatalf("prompt resultado %s erro %v", resp.Result, err)
	}
	var gotText, gotTool bool
	for _, m := range h.seen {
		if m.Method != "session/update" {
			continue
		}
		b, _ := json.Marshal(m.Params)
		if strings.Contains(string(b), "agent_message_chunk") && strings.Contains(string(b), "olá") {
			gotText = true
		}
		if strings.Contains(string(b), "tool_call") {
			gotTool = true
		}
	}
	if !gotText || !gotTool {
		t.Fatalf("updates streaming não chegaram: texto=%v tool=%v", gotText, gotTool)
	}
	pb, err := os.ReadFile(log + ".prompt")
	if err != nil || string(pb) != "- começa com dash" {
		t.Fatalf("prompt file %q erro %v", pb, err)
	}
	resp = h.request("session/prompt", prompt)
	if resp.Error != nil {
		t.Fatalf("segundo prompt erro: %+v", resp.Error)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		t.Fatalf("args log: %q", b)
	}
	if strings.Contains(lines[0], " -r ") || !strings.Contains(lines[1], " -r jazz-test-1") {
		t.Fatalf("resume não entrou na segunda execução: %q", lines)
	}
}

func TestACPPermissionRoundTrip(t *testing.T) {
	root := t.TempDir()
	log := filepath.Join(root, "permission.log")
	acpFakeChildSetup(t, "permission", log)

	h := newACPTestHarness(t)
	defer h.close()
	sid := acpNewTestSession(t, h, root)
	h.nextID++
	reqID := fmt.Sprintf("c%d", h.nextID)
	h.write(map[string]any{"jsonrpc": "2.0", "id": reqID, "method": "session/prompt", "params": map[string]any{
		"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "pode escrever"}},
	}})
	perm := h.wait(func(m acpWire) bool { return m.Method == "session/request_permission" })
	if !acpHasID(perm.ID) {
		t.Fatalf("pedido de permissão sem id: %+v", perm)
	}
	var params struct {
		SessionID string `json:"sessionId"`
		Options   []struct {
			OptionID string `json:"optionId"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	if err := json.Unmarshal(perm.Params, &params); err != nil {
		t.Fatal(err)
	}
	if params.SessionID != sid || len(params.Options) != 3 {
		t.Fatalf("permissão params: %s", perm.Params)
	}
	var serverReqID string
	if err := json.Unmarshal(perm.ID, &serverReqID); err != nil {
		t.Fatal(err)
	}
	h.write(map[string]any{"jsonrpc": "2.0", "id": serverReqID, "result": map[string]any{
		"outcome": map[string]any{"outcome": "selected", "optionId": "allow"},
	}})
	resp := h.wait(func(m acpWire) bool { return acpIDString(m.ID) == reqID && m.Method == "" })
	if resp.Error != nil {
		t.Fatalf("prompt erro: %+v", resp.Error)
	}
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Type     string `json:"type"`
		ID       string `json:"id"`
		Decision string `json:"decision"`
	}
	if err := json.Unmarshal(bytesTrimSpace(b), &answer); err != nil {
		t.Fatalf("resposta do filho %q: %v", b, err)
	}
	if answer.Type != "permission_response" || answer.ID != "ap1" || answer.Decision != "allow" {
		t.Fatalf("resposta ao filho: %+v", answer)
	}
}

func TestACPCancelKillsPrompt(t *testing.T) {
	root := t.TempDir()
	acpFakeChildSetup(t, "slow", "")

	h := newACPTestHarness(t)
	defer h.close()
	sid := acpNewTestSession(t, h, root)
	h.nextID++
	reqID := fmt.Sprintf("c%d", h.nextID)
	h.write(map[string]any{"jsonrpc": "2.0", "id": reqID, "method": "session/prompt", "params": map[string]any{
		"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "demora"}},
	}})
	h.write(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": sid}})
	resp := h.wait(func(m acpWire) bool { return acpIDString(m.ID) == reqID && m.Method == "" })
	if resp.Error != nil {
		t.Fatalf("cancel retornou erro: %+v", resp.Error)
	}
	var pr struct {
		StopReason string `json:"stopReason"`
	}
	if err := json.Unmarshal(resp.Result, &pr); err != nil || pr.StopReason != "cancelled" {
		t.Fatalf("stopReason %q erro %v", resp.Result, err)
	}
}

func bytesTrimSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\n' || b[0] == '\t' || b[0] == '\r') {
		b = b[1:]
	}
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\n' || b[len(b)-1] == '\t' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}
