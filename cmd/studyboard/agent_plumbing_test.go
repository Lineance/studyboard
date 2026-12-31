package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestNonPiRoleWithoutPi(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	hc := "hc"
	if runtime.GOOS == "windows" {
		hc += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, hc), nil, 0755); err != nil {
		t.Fatal(err)
	}
	m := NewAgentManager(dir, false)
	if problem := m.problem(); problem != "" {
		t.Fatalf("hc-only setup blocked: %s", problem)
	}
	if _, err := m.harnessFor(RoleInfo{Command: []string{"codex", "--sandbox", "read-only"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.harnessFor(RoleInfo{Dedicated: true, Command: []string{"pi"}}); err == nil {
		t.Fatal("expected missing pi to block the Pi role")
	}
}

func TestParseRPCEvent(t *testing.T) {
	type caseT struct {
		line string
		want AgentEvent
		ok   bool
	}
	cases := []caseT{
		{`{"type":"message_update","assistantMessageEvent":{"type":"text_delta","delta":"你好"}}`, AgentEvent{Type: "delta", Text: "你好"}, true},
		{`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta","delta":"…"}}`, AgentEvent{Type: "thinking", Text: "…"}, true},
		{`{"type":"agent_settled","aborted":false}`, AgentEvent{Type: "done"}, true},
		{`{"type":"agent_settled","aborted":true}`, AgentEvent{Type: "done", Done: true}, true},
		{`{"type":"response","success":false,"error":"boom"}`, AgentEvent{Type: "error", Text: "boom"}, true},
		{`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"答案"},{"type":"thinking","thinking":"x"}]}}`, AgentEvent{Type: "message", Text: "答案"}, true},
		// echo and noise: no events
		{`{"id":"m1","type":"prompt","message":"用户提问：x"}`, AgentEvent{}, false},
		{`{"type":"session","id":"abc"}`, AgentEvent{}, false},
		{`not json at all`, AgentEvent{}, false},
		{``, AgentEvent{}, false},
		{"\x1b[2J", AgentEvent{}, false},
	}
	for _, c := range cases {
		got, ok := parseRPCEvent([]byte(c.line))
		if ok != c.ok {
			t.Fatalf("parseRPCEvent(%q) ok=%v want %v", c.line, ok, c.ok)
		}
		if ok && got != c.want {
			t.Fatalf("parseRPCEvent(%q) = %+v want %+v", c.line, got, c.want)
		}
	}
}

func TestParseRPCEventCRLF(t *testing.T) {
	if _, ok := parseRPCEvent([]byte("{\"type\":\"agent_settled\"}\r")); !ok {
		t.Fatal("trailing \\r must still parse (pty CRLF)")
	}
}

func TestParseRPCEventUserEndIgnored(t *testing.T) {
	if _, ok := parseRPCEvent([]byte(`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"hi"}]}}`)); ok {
		t.Fatal("user message_end must not emit")
	}
}

func TestExtractReply(t *testing.T) {
	screen := " ── 旧内容 ──\n用户提问：解释一下贝叶斯\n好的，这里是解释。\n第二行。\n────────────\n↑2.1k ↓115 $0.000 (zai-coding-cn)\n"
	if got := extractReply(screen); got != "好的，这里是解释。\n第二行。" {
		t.Fatalf("extractReply = %q", got)
	}
	if got := extractReply("no marker here\njust text"); got != "no marker here\njust text" {
		t.Fatal("without marker, return text as-is")
	}
}

func TestTerminalName(t *testing.T) {
	n := terminalName("Study", "课程/数字逻辑与计算机组成原理")
	if !strings.HasPrefix(n, "sb-study-") || len(n) > 32 {
		t.Fatalf("terminalName = %q", n)
	}
	for _, c := range n {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			t.Fatalf("illegal char %q in %q", c, n)
		}
	}
	if terminalName("study", "a") == terminalName("study", "b") {
		t.Fatal("different dirs must hash differently")
	}
}

func TestRPCFlags(t *testing.T) {
	if got := rpcFlags(RoleInfo{Command: []string{"pi", "-t", "read", "--continue"}}); strings.Join(got, " ") != "-t read --continue" {
		t.Fatalf("rpcFlags = %v", got)
	}
	if got := rpcFlags(RoleInfo{Command: []string{"pi", "--mode", "rpc"}}); strings.Join(got, " ") != "--mode rpc" {
		t.Fatalf("rpc-shaped command must pass through, got %v", got)
	}
	if got := rpcFlags(RoleInfo{Command: []string{"pi"}}); strings.Join(got, " ") != "--continue" {
		t.Fatalf("bare pi gets --continue, got %v", got)
	}
}

func TestComposePrimed(t *testing.T) {
	in := &agentInstance{role: RoleInfo{Name: "study", Body: "角色正文"}, dir: "课程/测试"}
	first := compose(in, "问题一", []string{"a.md"})
	if !strings.Contains(first, "角色正文") || !strings.Contains(first, "写公式") || !strings.Contains(first, "用户提问：问题一") || !strings.Contains(first, "a.md") {
		t.Fatalf("first prompt missing parts: %q", first)
	}
	second := compose(in, "问题二", nil)
	if strings.Contains(second, "角色正文") || strings.Contains(second, "写公式") {
		t.Fatalf("follow-up must not repeat the body: %q", second)
	}
	if !strings.Contains(second, "当前课程工作目录") {
		t.Fatalf("follow-up must keep the course context: %q", second)
	}
}

// fakeHarness replays a scripted event feed; implements the full Harness.
type fakeHarness struct {
	mu      sync.Mutex
	scope   Scope
	sends   []string
	script  []AgentEvent
	ch      chan AgentEvent
	stopped bool
	reset   bool
}

func newFake(script ...AgentEvent) *fakeHarness {
	return &fakeHarness{ch: make(chan AgentEvent, 16), script: script}
}

func (f *fakeHarness) Start(s Scope) error {
	f.mu.Lock()
	f.scope = s
	f.mu.Unlock()
	return nil
}

func (f *fakeHarness) Send(msg string) error {
	f.mu.Lock()
	f.sends = append(f.sends, msg)
	script := append([]AgentEvent(nil), f.script...)
	f.mu.Unlock()
	for _, e := range script {
		f.ch <- e
	}
	return nil
}

func (f *fakeHarness) Events() <-chan AgentEvent { return f.ch }

func (f *fakeHarness) History(cwd string) []map[string]any { return nil }
func (f *fakeHarness) Abort() error                        { f.stopped = true; return nil }
func (f *fakeHarness) NewSession() error                   { f.reset = true; return nil }
func (f *fakeHarness) Close() error                        { return nil }

func TestRunTurnWithFake(t *testing.T) {
	mgr := NewAgentManager(t.TempDir(), false)
	inst := mgr.instance(RoleInfo{Name: "study", Body: "正文"}, ".")
	fh := newFake(AgentEvent{Type: "message", Text: "答案"}, AgentEvent{Type: "done"})
	inst.h = fh
	out, err := mgr.runTurn(inst, "用户提问：问题")
	if err != nil {
		t.Fatal(err)
	}
	if out["text"] != "答案" {
		t.Fatalf("runTurn text = %v", out["text"])
	}
	if len(fh.sends) != 1 || fh.sends[0] != "用户提问：问题" {
		t.Fatalf("sends = %v", fh.sends)
	}
	if fh.scope.Name != inst.term || fh.scope.Dir == "" {
		t.Fatalf("scope not propagated: %+v", fh.scope)
	}
}

func TestRunTurnStopSurfaces(t *testing.T) {
	mgr := NewAgentManager(t.TempDir(), false)
	inst := mgr.instance(RoleInfo{Name: "study"}, ".")
	fh := newFake(AgentEvent{Type: "error", Text: "已中止"})
	inst.h = fh
	if _, err := mgr.runTurn(inst, "x"); err == nil || !strings.Contains(err.Error(), "已中止") {
		t.Fatalf("want error surfaced, got %v", err)
	}
	if !fh.stopped {
		_ = inst.h.Abort()
	}
}

func TestDefaultProtocolOverridden(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	cfg := "---\ntypes:\n  quiz: {view: exam, date_field: when}\nexclude: [Secret]\n---\n"
	f, err := root.OpenFile("protocol.config.yaml", os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(cfg)
	f.Close()
	var o overview
	p := o.loadConfig(root)
	if _, ok := p.Types["quiz"]; !ok {
		t.Fatal("custom type missing")
	}
	if p.Types["quiz"].Date != "when" {
		t.Fatalf("date_field = %q", p.Types["quiz"].Date)
	}
	if p.Types["deadline"].Date != "due" {
		t.Fatal("built-in rules must survive")
	}
	if len(p.Exclude) != 1 || p.Exclude[0] != "Secret" {
		t.Fatalf("exclude must be replaced wholesale, got %v", p.Exclude)
	}
}
