package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// NewJSONLHarness adapts jsonl-style backends (codex, dsh) driven via hc exec.
func NewJSONLHarness(host Host, command []string) Harness {
	return &jsonlHarness{host: host, command: command}
}

// Match complete, read-only command shapes. Never silently discard options
// from a user's interactive hc template or accept a second sandbox override.
func IsJSONL(command []string) string {
	switch strings.Join(command, " ") {
	case "codex exec --sandbox read-only --json", "codex --no-daemon exec --sandbox read-only --json":
		return "codex"
	case "dsh --profile headless --permission-mode read-only --json":
		return "dsh"
	}
	return ""
}

// Host is the hc surface a jsonl adapter needs: run a turn, poll its exit, kill it.
type Host interface {
	Run(args []string, cwd, name string) (string, error)
	Kill(addr string) error
	ExitCode(addr string) (*int, error)
}

// ExitCode polls the exit code of a finished terminal.
func (c *HCClient) ExitCode(addr string) (*int, error) {
	data, err := c.call("terminal.get", map[string]any{"terminal": addr})
	if err != nil {
		return nil, err
	}
	var term struct {
		State string
		Exit  *int `json:"exit_code"`
	}
	if err := json.Unmarshal(data, &term); err != nil {
		return nil, err
	}
	if term.State == "live" {
		return nil, nil
	}
	if term.State != "finished" || term.Exit == nil {
		return nil, errors.New("hc 终端意外结束")
	}
	return term.Exit, nil
}

// Each role/course instance owns its last successfully completed conversation.
type jsonlHarness struct {
	host    Host
	command []string
	mu      sync.Mutex
	scope   Scope
	session string
	addr    string
	cancel  chan struct{}
	events  chan AgentEvent
}

func (h *jsonlHarness) Start(s Scope) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.addr != "" {
		return errors.New("Agent 正忙")
	}
	if s.Dir != h.scope.Dir || s.Template != h.scope.Template {
		h.session = ""
	}
	h.scope = s
	return nil
}

func (h *jsonlHarness) argv() []string {
	if h.command[0] == "dsh" {
		args := append([]string{}, h.command...)
		args = append(args, "--approval-policy", "never")
		if h.session != "" {
			args = append(args, "--session-id", h.session)
		}
		return append(args, "-")
	}
	args := []string{"codex"}
	if h.command[1] == "--no-daemon" {
		args = append(args, "--no-daemon")
	}
	args = append(args, "--ask-for-approval", "never", "exec", "--sandbox", "read-only")
	if h.session != "" {
		args = append(args, "resume", h.session)
	}
	return append(args, "--json", "--skip-git-repo-check", "-")
}

func (h *jsonlHarness) Send(prompt string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.addr != "" || h.scope.Dir == "" {
		return errors.New("Agent 未就绪")
	}
	// A PTY can echo stdin, merge diagnostics and reflow long lines (ConPTY).
	// Redirect before exec so hc owns the CLI and JSONL stays byte-exact.
	dir, err := os.MkdirTemp("", "studyboard-turn-*")
	if err != nil {
		return err
	}
	input, output := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err = os.WriteFile(input, []byte(prompt), 0600); err != nil {
		os.RemoveAll(dir)
		return err
	}
	args := []string{"sh", "-c", `in=$1; out=$2; shift 2; exec "$@" <"$in" >"$out" 2>/dev/null`, "studyboard", filepath.ToSlash(input), filepath.ToSlash(output)}
	addr, err := h.host.Run(append(args, h.argv()...), h.scope.Dir, h.scope.Name)
	if err != nil {
		os.RemoveAll(dir)
		return err
	}
	h.addr = addr
	h.events = make(chan AgentEvent, 2)
	h.cancel = make(chan struct{})
	go h.collect(addr, dir, output, h.cancel)
	return nil
}

func (h *jsonlHarness) collect(addr, dir, output string, cancel <-chan struct{}) {
	defer os.RemoveAll(dir)
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-cancel:
			return
		case <-ticker.C:
		}
		code, err := h.host.ExitCode(addr)
		if err == nil && code == nil {
			continue
		}
		var id, text string
		if err != nil {
			h.host.Kill(addr)
		} else if *code != 0 {
			err = fmt.Errorf("%s 退出码 %d，请检查 hc 环境中的 CLI、登录及模型配置", h.command[0], *code)
		} else {
			var f *os.File
			f, err = os.Open(output)
			if err == nil {
				id, text, err = parseTurn(f, h.command[0])
				f.Close()
			}
		}
		h.mu.Lock()
		if h.cancel == cancel {
			h.addr = ""
			if err != nil {
				h.events <- AgentEvent{Type: "error", Text: err.Error()}
			} else {
				h.session = id
				h.events <- AgentEvent{Type: "message", Text: text}
				h.events <- AgentEvent{Type: "done"}
			}
		}
		h.mu.Unlock()
		return
	}
}

func (h *jsonlHarness) Events() <-chan AgentEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.events
}

// History: codex and dsh journal inside their own tools; nothing to read here yet.
func (h *jsonlHarness) History(cwd string) []map[string]any { return nil }

func (h *jsonlHarness) stop(reset bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if reset {
		h.session = ""
	}
	if h.addr == "" {
		return nil
	}
	err := h.host.Kill(h.addr)
	close(h.cancel)
	h.cancel = nil
	h.addr = ""
	h.events <- AgentEvent{Type: "error", Text: "Agent 已停止"}
	return err
}

func (h *jsonlHarness) Abort() error      { return h.stop(false) }
func (h *jsonlHarness) NewSession() error { return h.stop(true) }
func (h *jsonlHarness) Close() error      { return h.stop(true) }

// Only accept a committed assistant answer, never tool output or reasoning.
func parseTurn(r io.Reader, backend string) (string, string, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(nil, 16<<20)
	var id, text string
	var done bool
	for scanner.Scan() {
		var e struct {
			Type, SessionID, Text string
			ThreadID              string `json:"thread_id"`
			Item                  struct{ Type, Text string }
			Reason                struct{ Kind string }
		}

		if len(bytes.TrimSpace(scanner.Bytes())) == 0 {
			continue
		}
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			return "", "", errors.New("无效的 Agent JSONL")
		}
		switch backend + "/" + e.Type {
		case "codex/thread.started":
			id = e.ThreadID
		case "codex/item.completed":
			if e.Item.Type == "agent_message" {
				text = e.Item.Text
			}
		case "codex/turn.completed":
			done = true
		case "dsh/final":
			id, text, done = e.SessionID, e.Text, e.Reason.Kind == "completed"
		case "codex/turn.failed", "dsh/error":
			return "", "", errors.New("Agent 请求失败")
		}
	}
	if err := scanner.Err(); err != nil {
		return "", "", err
	}
	if !done || id == "" || strings.TrimSpace(text) == "" {
		return "", "", errors.New("Agent 未返回完整答案")
	}
	return id, text, nil
}
