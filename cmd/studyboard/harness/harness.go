package harness

// harness.go — the Harness abstraction: one adapter interface plus shared types.

// AgentEvent is one normalized event from a harness adapter.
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

// Harness is a persistent-conversation adapter: dedicated registration gets its own adapter, everything else rides hc.
type Harness interface {
	Start(scope Scope) error
	Send(userMsg string) error
	Events() <-chan AgentEvent
	Abort() error
	NewSession() error
	Close() error
	// History reduces this backend's own persisted session for cwd into chat turns; nil when none.
	History(cwd string) []map[string]any
}
