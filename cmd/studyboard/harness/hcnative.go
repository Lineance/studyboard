package harness

// hcnative.go — fallback adapter: drives unregistered backends through hc and
// extracts replies from the terminal screen.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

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
