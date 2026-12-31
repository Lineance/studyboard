package harness

import "testing"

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
