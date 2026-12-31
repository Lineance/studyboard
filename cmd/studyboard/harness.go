package main

// harness.go — agent transport adapters.
//
// Roles live in the hc template registry (file-state). Backends with a
// dedicated adapter use an attached RPC stream (Pi) or one hc terminal per
// JSONL turn (Codex, DSH). Other templates use hc-native run/send/read.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// AgentEvent is a normalized event; delta/thinking may drop under backpressure.
type AgentEvent struct {
	Type   string `json:"type,omitempty"` // delta | thinking | tool | message | done | error
	Text   string `json:"text,omitempty"`
	Tool   string `json:"tool,omitempty"`
	Detail string `json:"detail,omitempty"`
	Done   bool   `json:"done,omitempty"`
	Gen    uint64 `json:"-"` // terminal generation; stale events never match the live one
}

// Scope is one agent instance: dir is the session key, Name the hc terminal name.
type Scope struct {
	Dir      string
	Name     string
	Template string
	// RPCFlags are pi args from the template command (agentsmgr fills this).
	RPCFlags []string
}

// Harness is a persistent-conversation adapter. Backends with dedicated
// registration implement their own protocol; everything else rides hc.
type Harness interface {
	Start(scope Scope) error
	Send(userMsg string) error
	Events() <-chan AgentEvent
	Abort() error
	NewSession() error
	Close() error
	// History reduces this backend's own persisted session for one working
	// directory into chat turns; backends without durable sessions return nil.
	History(cwd string) []map[string]any
}

// ---------- dedicated adapter: pi rpc over an hc terminal ----------

// PiHarness runs pi --mode rpc under hc and speaks rpc over the attach stream.
type PiHarness struct {
	scope  Scope
	bin    string
	api    *hcClient
	mu     sync.Mutex
	stream *hcStream
	events chan AgentEvent
	seq    int
	gen    uint64 // bumped on every Start/reconnect to tag live events
}

func NewPiHarness(api *hcClient) (*PiHarness, error) {
	bin, err := exec.LookPath("pi")
	if err != nil {
		return nil, errors.New("未找到 pi 命令行，请检查安装及 PATH")
	}
	return &PiHarness{bin: bin, api: api, events: make(chan AgentEvent, 256)}, nil
}

// Start is idempotent: reattaches a live same-name terminal, else spawns one.
func (h *PiHarness) Start(scope Scope) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scope = scope
	if h.stream != nil {
		if closed, _ := h.stream.closedReason(); !closed {
			return nil
		}
	}
	args := append([]string{h.bin, "--mode", "rpc"}, scope.RPCFlags...)
	var addr string
	terminals, err := h.api.List()
	if err != nil {
		return err
	}
	for _, t := range terminals {
		if t.Name == scope.Name && t.State == "live" {
			addr = t.Address
			break
		}
	}
	if addr == "" {
		if addr, err = h.api.Run(args, scope.Dir, scope.Name); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond) // brief warmup before first paint
	}
	stream, err := h.api.Attach(addr, 400, 60)
	if err != nil {
		return err
	}
	h.stream = stream
	// new terminal generation: bump gen and drop stale channel events
	h.gen++
	gen := h.gen
drain:
	for {
		select {
		case <-h.events:
		default:
			break drain
		}
	}
	go h.readLoop(stream, gen)
	return nil
}

// Send writes one JSONL prompt to pi stdin (protocol-level, not hc send).
// Generation reports the terminal generation; callers drop leftovers from dead terminals by it.
func (h *PiHarness) Generation() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gen
}

func (h *PiHarness) Send(userMsg string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stream == nil {
		return errors.New("agent 未启动")
	}
	h.seq++
	rec, _ := json.Marshal(map[string]any{
		"id":      fmt.Sprintf("m%d", h.seq),
		"type":    "prompt",
		"message": userMsg,
	})
	return h.stream.write(h.api, append(rec, '\n'))
}

func (h *PiHarness) Events() <-chan AgentEvent { return h.events }

// History reduces the newest on-disk pi session for cwd into chat turns;
// pi journals one jsonl per directory under ~/.pi/agent/sessions.
func (h *PiHarness) History(cwd string) []map[string]any {
	return piSessionTurns(cwd, 40)
}

func (h *PiHarness) Abort() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stream == nil {
		return nil
	}
	return h.stream.write(h.api, []byte(`{"type":"abort"}`+"\n"))
}

func (h *PiHarness) NewSession() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stream == nil {
		return nil
	}
	return h.stream.write(h.api, []byte(`{"type":"new_session"}`+"\n"))
}

// Close detaches only; the terminal stays hc-managed for later reattach.
func (h *PiHarness) Close() error {
	h.mu.Lock()
	stream := h.stream
	h.stream = nil
	h.mu.Unlock()
	if stream != nil {
		return h.api.writeFrame(stream.channel, frameCLOSE, nil)
	}
	return nil
}

// readLoop splits the pty stream into JSONL lines and normalizes events.
func (h *PiHarness) readLoop(stream *hcStream, gen uint64) {
	var pending []byte
	push := func(e AgentEvent) {
		e.Gen = gen
		for {
			select {
			case h.events <- e:
				return
			case <-time.After(5 * time.Second):
				if e.Type == "delta" || e.Type == "thinking" {
					return
				}
			}
		}
	}
	for {
		data := stream.read(h.api, time.Second)
		if data == nil {
			if closed, _ := stream.closedReason(); closed {
				// only the current generation's close ends this turn; older ones are gen-filtered
				push(AgentEvent{Type: "done", Done: true})
				return
			}
			continue
		}
		pending = append(pending, data...)
		for {
			i := indexByte(pending, '\n')
			if i < 0 {
				break
			}
			line := strings.TrimSuffix(string(pending[:i]), "\r")
			pending = pending[i+1:]
			if e, ok := parseRPCEvent([]byte(line)); ok {
				push(e)
			}
		}
	}
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

// parseRPCEvent normalizes one pi JSONL line; non-event lines return false.
func parseRPCEvent(line []byte) (AgentEvent, bool) {
	line = []byte(strings.TrimSpace(string(line)))
	if len(line) == 0 || line[0] != '{' {
		return AgentEvent{}, false
	}
	var evt struct {
		Type    string `json:"type"`
		Success bool   `json:"success"`
		Error   string `json:"error"`
		Aborted bool   `json:"aborted"`
		Message *struct {
			Role    string `json:"role"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
		AssistantMessageEvent *struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
		} `json:"assistantMessageEvent"`
	}
	if err := json.Unmarshal(line, &evt); err != nil {
		return AgentEvent{}, false
	}
	switch evt.Type {
	case "prompt": // echo of our own input
		return AgentEvent{}, false
	case "message_update":
		if evt.AssistantMessageEvent == nil {
			return AgentEvent{}, false
		}
		switch evt.AssistantMessageEvent.Type {
		case "text_delta":
			return AgentEvent{Type: "delta", Text: evt.AssistantMessageEvent.Delta}, true
		case "thinking_delta":
			return AgentEvent{Type: "thinking", Text: evt.AssistantMessageEvent.Delta}, true
		}
		return AgentEvent{}, false
	case "message_end":
		if evt.Message != nil && evt.Message.Role == "assistant" {
			var b strings.Builder
			for _, part := range evt.Message.Content {
				if part.Type == "text" {
					b.WriteString(part.Text)
				}
			}
			if s := strings.TrimSpace(b.String()); s != "" {
				return AgentEvent{Type: "message", Text: s}, true
			}
		}
		return AgentEvent{}, false
	case "agent_settled":
		return AgentEvent{Type: "done", Done: evt.Aborted}, true
	case "response":
		if !evt.Success {
			return AgentEvent{Type: "error", Text: evt.Error}, true
		}
		return AgentEvent{}, false
	}
	return AgentEvent{}, false
}

// ---------- fallback: hc-native run / send / wait / read / interrupt ----------

// HcNativeHarness drives non-adapted backends via hc-native commands; best-effort reply extraction from screen text.
type HcNativeHarness struct {
	scope  Scope
	mu     sync.Mutex
	addr   string
	sent   string // last sent text, for screen-text reply extraction
	events chan AgentEvent
}

func NewHcNativeHarness() *HcNativeHarness {
	return &HcNativeHarness{events: make(chan AgentEvent, 16)}
}

func (h *HcNativeHarness) Start(scope Scope) error {
	h.mu.Lock()
	h.scope = scope
	h.mu.Unlock()
	return nil
}

func (h *HcNativeHarness) hcName() string { return h.scope.Name }

// Send launches the template via hc run on first turn, then hc send.
func (h *HcNativeHarness) Send(userMsg string) error {
	h.mu.Lock()
	addr := h.addr
	h.mu.Unlock()
	if addr == "" {
		cmd := exec.Command("hc", "run", "--bg", "--json", "--name", h.hcName(), "--cwd", h.scope.Dir, h.scope.Template, userMsg)
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("hc 启动失败：%w", err)
		}
		var run struct {
			Address string `json:"address"`
		}
		if err := json.Unmarshal(out, &run); err != nil || run.Address == "" {
			return errors.New("hc 未返回终端地址")
		}
		h.mu.Lock()
		h.addr = run.Address
		h.mu.Unlock()
	} else {
		cmd := exec.Command("hc", "send", addr, userMsg)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("hc send 失败：%s", strings.TrimSpace(string(out)))
		}
	}
	// poll the OSC status machine until the turn ends, then extract
	go h.collect()
	return nil
}

// collect waits for turn completion, then extracts the reply from screen text.
func (h *HcNativeHarness) collect() {
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		time.Sleep(4 * time.Second)
		status, state := h.snapshot()
		if state == "finished" {
			break
		}
		switch status {
		case "working":
			continue
		case "blocked", "error":
			h.push(AgentEvent{Type: "error", Text: "后端需要人工处理（" + status + "），可在 hc 终端查看。"})
			return
		case "", "idle", "done":
			text := h.readReply()
			if strings.TrimSpace(text) != "" {
				h.push(AgentEvent{Type: "message", Text: text})
			}
			h.push(AgentEvent{Type: "done"})
			return
		}
	}
	h.push(AgentEvent{Type: "error", Text: "hc 后端回复超时（10 分钟）"})
}

func (h *HcNativeHarness) snapshot() (status, state string) {
	out, err := exec.Command("hc", "get", "--json", h.hcName()).Output()
	if err != nil {
		return "", ""
	}
	var t struct {
		State  string `json:"state"`
		Status *struct {
			State string `json:"state"`
		} `json:"status"`
	}
	if json.Unmarshal(out, &t) != nil {
		return "", ""
	}
	st := ""
	if t.Status != nil {
		st = t.Status.State
	}
	return st, t.State
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")

// readReply extracts the last reply after the final question marker.
func (h *HcNativeHarness) readReply() string {
	out, err := exec.Command("hc", "read", "--lines", "400", h.hcName()).Output()
	if err != nil {
		return ""
	}
	return extractReply(ansiRe.ReplaceAllString(string(out), ""))
}

// extractReply picks the text after the final question marker, minus TUI footer decor.
func extractReply(text string) string {
	const marker = "用户提问："
	i := strings.LastIndex(text, marker)
	if i < 0 {
		return strings.TrimSpace(text)
	}
	var reply []string
	rest := text[i+len(marker):]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[nl+1:] // skip the remainder of the marker line
	} else {
		rest = ""
	}
	for _, l := range strings.Split(rest, "\n") {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "─") || strings.HasPrefix(t, "↑") || strings.HasPrefix(t, "↓") || strings.HasPrefix(t, "$") || strings.HasPrefix(t, "(") {
			if len(reply) > 0 {
				break
			}
			continue
		}
		reply = append(reply, l)
	}
	return strings.TrimSpace(strings.Join(reply, "\n"))
}

func (h *HcNativeHarness) Events() <-chan AgentEvent { return h.events }

// History: hc-native backends keep no durable session this adapter can read.
func (h *HcNativeHarness) History(cwd string) []map[string]any { return nil }

func (h *HcNativeHarness) Abort() error {
	cmd := exec.Command("hc", "interrupt", h.hcName())
	cmd.Run()
	return nil
}

// NewSession kills the terminal; next Send runs a fresh one.
func (h *HcNativeHarness) NewSession() error {
	h.mu.Lock()
	addr := h.addr
	h.addr = ""
	h.mu.Unlock()
	if addr != "" {
		exec.Command("hc", "kill", addr).Run()
	}
	return nil
}

func (h *HcNativeHarness) Close() error { return nil }

// push delivers an event with backpressure.
func (h *HcNativeHarness) push(e AgentEvent) {
	select {
	case h.events <- e:
	case <-time.After(5 * time.Second):
	}
}

// ---------- helpers ----------

// loadTemplateBody reads a hc template body from the config directory.
func loadTemplateBody(name string) string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(base + "/herdr-core/templates/" + name + ".md")
	if err != nil {
		return ""
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if head, body, ok := strings.Cut(text, "\n---\n"); ok {
		_ = head
		return strings.TrimSpace(body)
	}
	return ""
}

// piSessionTurns pairs user questions with final answers from the newest pi
// session whose first-line cwd matches; tool-call intermediates never pair.
func piSessionTurns(cwd string, keep int) []map[string]any {
	home, err := os.UserHomeDir()
	if err != nil {
		return []map[string]any{}
	}
	base := filepath.Join(home, ".pi", "agent", "sessions")
	entries, err := os.ReadDir(base)
	if err != nil {
		return []map[string]any{}
	}
	var newest string
	var newestMod time.Time
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(base, e.Name()))
		if err != nil {
			continue
		}
		for _, f := range files {
			if !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			path := filepath.Join(base, e.Name(), f.Name())
			info, err := f.Info()
			if err != nil || info.ModTime().Before(newestMod) {
				continue
			}
			if b, err := os.ReadFile(path); err == nil {
				line := b
				if i := indexByte(b, '\n'); i >= 0 {
					line = b[:i]
				}
				var head struct {
					Type string `json:"type"`
					Cwd  string `json:"cwd"`
				}
				if json.Unmarshal(line, &head) != nil || head.Type != "session" || filepath.Clean(head.Cwd) != filepath.Clean(cwd) {
					continue
				}
				newest, newestMod = path, info.ModTime()
			}
		}
	}
	if newest == "" {
		return []map[string]any{}
	}
	data, err := os.ReadFile(newest)
	if err != nil {
		return []map[string]any{}
	}
	type part struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	type msg struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	text := func(raw json.RawMessage) string {
		if len(raw) == 0 {
			return ""
		}
		if raw[0] == '"' {
			var str string
			if json.Unmarshal(raw, &str) == nil {
				return str
			}
			return ""
		}
		var parts []part
		if json.Unmarshal(raw, &parts) != nil {
			return ""
		}
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "text" {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	}
	var window []map[string]any // keep at most `keep` turns (sliding window)
	var pending map[string]any
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var evt struct {
			Type    string `json:"type"`
			Message *msg   `json:"message"`
		}
		if json.Unmarshal([]byte(line), &evt) != nil || evt.Type != "message" || evt.Message == nil {
			continue
		}
		switch evt.Message.Role {
		case "user":
			// the composed prompt carries a 用户提问 marker; keep only the user input
			q := strings.TrimSpace(text(evt.Message.Content))
			if i := strings.Index(q, "用户提问："); i >= 0 {
				q = strings.TrimSpace(q[i+len("用户提问："):])
			}
			if q != "" {
				// keep an unanswered question as-is instead of overwriting it
				if pending != nil {
					window = append(window, pending)
					pending = nil
					if len(window) > keep {
						window = window[len(window)-keep:]
					}
				}
				pending = map[string]any{"question": q, "files": []any{}}
			}
		case "assistant":
			a := strings.TrimSpace(text(evt.Message.Content))
			// tool-call intermediates carry no text; only a final text answer pairs
			if a == "" || pending == nil {
				continue
			}
			pending["reply"] = a
			window = append(window, pending)
			pending = nil
			if len(window) > keep {
				window = window[len(window)-keep:]
			}
		}
	}
	if pending != nil && len(window) < keep {
		window = append(window, pending)
	}
	if window == nil {
		window = []map[string]any{}
	}
	return window
}
