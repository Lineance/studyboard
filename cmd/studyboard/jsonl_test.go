package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

const codexReply = `{"type":"thread.started","thread_id":"thread-1"}
{"type":"item.completed","item":{"type":"reasoning","text":"private"}}
{"type":"item.completed","item":{"type":"agent_message","text":"first\n\n$x^2$"}}
{"type":"turn.completed"}`
const dshReply = `{"type":"session","sessionId":"session-1"}
{"type":"thinking","text":"private"}
{"type":"final","reason":{"kind":"completed"},"text":"first\n\n$x^2$","sessionId":"session-1"}`

func TestJSONLInvalidTurns(t *testing.T) {
	for _, line := range []string{
		"not json", strings.Split(codexReply, "{\"type\":\"turn.completed\"}")[0],
		codexReply + "\n" + `{"type":"turn.failed"}`,
		strings.Replace(dshReply, "completed", "error", 1),
		strings.Replace(dshReply, "session-1", "", -1),
	} {
		for _, backend := range []string{"codex", "dsh"} {
			if _, _, err := parseTurn(strings.NewReader(line), backend); err == nil {
				t.Fatalf("accepted %s: %s", backend, line)
			}
		}
	}
}

type fakeTurnHost struct {
	reply, prompt, args, killed string
}

func (f *fakeTurnHost) Run(args []string, dir, name string) (string, error) {
	input, err := os.ReadFile(args[4])
	if err != nil {
		return "", err
	}
	f.prompt = string(input)
	f.args = strings.Join(args, " ")
	return "t1", os.WriteFile(args[5], []byte(f.reply), 0600)
}
func (f *fakeTurnHost) exitCode(string) (*int, error) { return new(int), nil }
func (f *fakeTurnHost) Kill(addr string) error        { f.killed = addr; return nil }

func TestJSONLHarness(t *testing.T) {
	for _, tc := range []struct{ cmd, reply, resume string }{
		{"codex --no-daemon exec --sandbox read-only --json", codexReply, "resume thread-1"},
		{"dsh --profile headless --permission-mode read-only --json", dshReply, "--session-id session-1"},
	} {
		m := NewAgentManager(t.TempDir(), false)
		role := RoleInfo{Command: strings.Fields(tc.cmd)}
		selected, err := m.harnessFor(role)
		if err != nil {
			t.Fatal(err)
		}
		h := selected.(*jsonlHarness)
		host := &fakeTurnHost{reply: tc.reply}
		h.host = host
		in := &agentInstance{role: role, dir: ".", h: h}
		const prompt = "user ' $(echo hello)\n第二行"
		result, err := m.runTurn(in, prompt)
		if err != nil || result["text"] != "first\n\n$x^2$" {
			t.Fatalf("result=%v err=%v", result, err)
		}
		if host.prompt != prompt || strings.Contains(host.args, "echo hello") || !strings.Contains(host.args, "read-only") {
			t.Fatal(host.args)
		}
		if err := h.Send(prompt); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(host.args, tc.resume) {
			t.Fatal(host.args)
		}
		if err := h.Abort(); err != nil || host.killed != "t1" {
			t.Fatal("did not kill turn")
		}
		select {
		case e := <-h.Events():
			if e.Type != "error" {
				t.Fatal(e)
			}
		case <-time.After(time.Second):
			t.Fatal("abort did not unblock waiter")
		}
		if err := h.NewSession(); err != nil || strings.Contains(strings.Join(h.argv(), " "), tc.resume) {
			t.Fatal("session not reset")
		}
		if jsonlBackend(append(role.Command, "--other")) != "" {
			t.Fatal("unexpected template intercepted")
		}
	}
}
