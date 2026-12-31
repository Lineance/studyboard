package harness

// pirpc.go — the dedicated pi adapter: drives pi --mode rpc inside an hc terminal.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// PiHarness runs pi --mode rpc under hc and speaks rpc over the attach stream.
type PiHarness struct {
	scope  Scope
	bin    string
	api    *HCClient
	mu     sync.Mutex
	stream *hcStream
	events chan AgentEvent
	seq    int
	gen    uint64 // bumped on every Start/reconnect to tag live events
}

func NewPiHarness(api *HCClient) (*PiHarness, error) {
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
