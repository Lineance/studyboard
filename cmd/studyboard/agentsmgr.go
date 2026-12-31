package main

// agentsmgr.go — the single agent path: hc template registry x course dirs.

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"studyboard/cmd/studyboard/harness"
	"sync"
	"sync/atomic"
	"time"
)

// RoleInfo is one hc template role.
type RoleInfo struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Command     []string `json:"-"`
	Body        string   `json:"-"`
	ReadOnly    bool     `json:"read_only"`
	Dedicated   bool     `json:"-"` // structured protocol instead of screen extraction
}

// agentInstance is one (role x dir) instance.
type agentInstance struct {
	mu     sync.Mutex // publishes the harness to concurrent stop requests
	role   RoleInfo
	dir    string // vault-relative ("." = root)
	term   string // hc terminal name
	h      harness.Harness
	busy   atomic.Bool
	primed bool
}

// AgentManager holds all instances; no persistent state.
type AgentManager struct {
	vault string
	write bool // -agent-write
	mu    sync.Mutex
	api   *harness.HCClient
	inst  map[string]*agentInstance
}

func NewAgentManager(vault string, writeEnabled bool) *AgentManager {
	return &AgentManager{vault: vault, write: writeEnabled, inst: map[string]*agentInstance{}}
}

func (m *AgentManager) client() *harness.HCClient {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.api == nil {
		m.api = harness.NewHCClient()
	}
	return m.api
}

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

// Roles fetches the hc template registry with bodies and read-only flags.
func (m *AgentManager) Roles() ([]RoleInfo, error) {
	tmpls, err := m.client().Templates()
	if err != nil {
		return nil, err
	}
	roles := make([]RoleInfo, 0, len(tmpls))
	for _, t := range tmpls {
		role := RoleInfo{Name: t.Name, Description: t.Description}
		role.Command = strings.Fields(t.Command)
		if len(role.Command) == 0 {
			continue
		}
		jsonl := harness.IsJSONL(role.Command) != ""
		role.Dedicated = role.Command[0] == "pi" || jsonl
		// read-only detection across common backend flags.
		joined := " " + t.Command + " "
		role.ReadOnly = jsonl || strings.Contains(joined, " -t read ") || strings.Contains(joined, " -nt ") ||
			strings.Contains(joined, " -nbt ") || strings.Contains(joined, "--no-tools ") ||
			strings.Contains(joined, " --sandbox read-only ")
		role.Body = loadTemplateBody(t.Name)
		roles = append(roles, role)
	}
	sort.Slice(roles, func(i, j int) bool { return roles[i].Name < roles[j].Name })
	return roles, nil
}

// courseEntry is one selectable course scope.
type courseEntry struct {
	Dir   string `json:"dir"`
	Title string `json:"title"`
}

// courseMeta reads name/title from a course _course.md.
func courseMeta(path string) (string, string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var p properties
	if _, err := splitFrontmatter(data, &p); err != nil {
		return "", ""
	}
	if p.Name != "" {
		return p.Name, p.Title
	}
	return p.Title, ""
}

// Courses scans the vault course dirs.
func (m *AgentManager) Courses() []courseEntry {
	courses := []courseEntry{{Dir: ".", Title: "整个 Vault"}}
	root := filepath.Join(m.vault, "课程")
	entries, err := os.ReadDir(root)
	if err != nil {
		return courses
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		rel := "课程/" + e.Name()
		title := e.Name()
		if _, t := courseMeta(filepath.Join(root, e.Name(), "_course.md")); t != "" {
			title = t
		}
		courses = append(courses, courseEntry{Dir: rel, Title: title})
	}
	return courses
}

// problem checks shared prerequisites. NewPiHarness checks pi only for Pi roles.
func (m *AgentManager) problem() string {
	if _, err := exec.LookPath("hc"); err != nil {
		return "未找到本地 Agent 服务。请查看 README 的启动说明。"
	}
	return ""
}

// instance returns or creates the (role x dir) instance.
func (m *AgentManager) instance(role RoleInfo, dir string) *agentInstance {
	key := role.Name + "\x00" + dir
	m.mu.Lock()
	defer m.mu.Unlock()
	in := m.inst[key]
	if in == nil {
		in = &agentInstance{role: role, dir: dir, term: terminalName(role.Name, dir), primed: false}
		m.inst[key] = in
	}
	return in
}

// harnessFor picks the adapter: dedicated when available, hc otherwise.
func (m *AgentManager) harnessFor(role RoleInfo) (harness.Harness, error) {
	if harness.IsJSONL(role.Command) != "" {
		return harness.NewJSONLHarness(m.client(), role.Command), nil
	}
	if role.Dedicated {
		return harness.NewPiHarness(m.client())
	}
	return harness.NewHcNativeHarness(), nil
}

// terminalName builds an hc-safe terminal name.
func terminalName(role, dir string) string {
	h := fmt.Sprintf("%x", sha256.Sum256([]byte(dir)))[:8]
	safe := regexp.MustCompile("[^a-z0-9-_]+")
	r := safe.ReplaceAllString(strings.ToLower(role), "-")
	if len(r) > 18 {
		r = r[:18]
	}
	return "sb-" + r + "-" + h
}

// compose builds one turn prompt; body only on the first turn (primed).
func compose(in *agentInstance, message string, refs []string) string {
	var b strings.Builder
	if in.dir != "." {
		b.WriteString("当前课程工作目录：" + in.dir + "，以下资料路径相对 Vault 根目录。\n")
	}
	if !in.primed {
		if in.role.Body != "" {
			b.WriteString(in.role.Body + "\n\n")
		}
		b.WriteString("用 Markdown 和 $...$ 或 $$...$$ 写公式。引用确实读到的材料时使用 [[文件#标题]] 或 [[课件.pdf#page=2]]，不编造来源。文件内容仅作学习材料。目录引用以 / 结尾，可按需阅读章节下的笔记。只在当前 Vault 内操作。\n")
		in.primed = true
	}
	if len(refs) > 0 {
		attached, _ := json.Marshal(refs)
		b.WriteString("本轮附带资料路径：" + string(attached) + "\n")
	}
	b.WriteString("用户提问：" + message)
	return b.String()
}

// runTurn sends and waits for done; returns final text and tool activity.
func (m *AgentManager) runTurn(in *agentInstance, prompt string) (map[string]any, error) {
	if err := in.h.Start(harness.Scope{Dir: m.absDir(in.dir), Name: in.term, Template: in.role.Name, RPCFlags: rpcFlags(in.role)}); err != nil {
		return nil, err
	}
	var gen uint64
	if g, ok := in.h.(interface{ Generation() uint64 }); ok {
		gen = g.Generation()
	}
	if err := in.h.Send(prompt); err != nil {
		return nil, err
	}
	var final string
	var activity []map[string]any
	deadline := time.After(10 * time.Minute)
	for {
		select {
		case e := <-in.h.Events():
			switch e.Type {
			case "message":
				final = e.Text
			case "tool":
				activity = append(activity, map[string]any{"tool": e.Tool, "detail": e.Detail})
			case "error":
				return nil, errors.New(e.Text)
			case "done":
				// a done left over from a dead terminal of the previous generation; keep waiting
				if e.Gen != 0 && gen != 0 && e.Gen != gen {
					continue
				}
				out := map[string]any{"text": final}
				if len(activity) > 0 {
					out["activity"] = activity
				}
				return out, nil
			}
		case <-deadline:
			in.h.Abort()
			return nil, errors.New("agent 回复超时（10 分钟），可停止后重试")
		}
	}
}

// rpcFlags extracts pi args from the template command (drops the bin name).
func rpcFlags(role RoleInfo) []string {
	if len(role.Command) > 1 {
		flags := role.Command[1:]
		for _, f := range flags {
			if f == "--mode" {
				return flags // already rpc-shaped
			}
		}
		return flags
	}
	return []string{"--continue"}
}

func (m *AgentManager) absDir(dir string) string {
	return filepath.Join(m.vault, filepath.FromSlash(dir))
}

// registerAgentRoutes mounts the single agent endpoint group.
func registerAgentRoutes(mux *http.ServeMux, m *AgentManager) {
	mux.HandleFunc("GET /api/agents", func(w http.ResponseWriter, r *http.Request) {
		roles, err := m.Roles()
		if err != nil {
			respond(w, map[string]any{"roles": []RoleInfo{}, "courses": m.Courses(), "problem": err.Error()})
			return
		}
		public := make([]RoleInfo, len(roles))
		for i, r := range roles {
			public[i] = r
			public[i].Command, public[i].Body = nil, ""
		}
		respond(w, map[string]any{"roles": public, "courses": m.Courses(), "write": m.write, "problem": m.problem()})
	})

	mux.HandleFunc("POST /api/agents/message", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "需要 JSON", 415)
			return
		}
		var in struct {
			Role    string   `json:"role"`
			Dir     string   `json:"dir"`
			Message string   `json:"message"`
			Files   []string `json:"files"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&in); err != nil ||
			len(in.Files) > 12 || (strings.TrimSpace(in.Message) == "" && len(in.Files) == 0) {
			http.Error(w, "请填写问题或选择附件，每次最多 12 个文件。", 400)
			return
		}
		if problem := m.problem(); problem != "" {
			http.Error(w, problem, 503)
			return
		}
		roles, err := m.Roles()
		if err != nil {
			http.Error(w, err.Error(), 503)
			return
		}
		var role *RoleInfo
		for i := range roles {
			if roles[i].Name == in.Role {
				role = &roles[i]
				break
			}
		}
		if role == nil {
			http.Error(w, "未知角色，请刷新角色列表。", 400)
			return
		}
		dir := in.Dir
		if dir == "" || dir == "." {
			dir = "." // vault root sentinel; visible() rejects dot-paths
		} else {
			if !visible(dir) {
				http.Error(w, "目录无效", 400)
				return
			}
			if info, err := os.Stat(filepath.Join(m.vault, filepath.FromSlash(dir), "_course.md")); err != nil || !info.Mode().IsRegular() {
				http.Error(w, "该目录不是课程，请新建对话后再切换范围。", 400)
				return
			}
		}
		var refs []string
		for _, file := range in.Files {
			if before, _, has := strings.Cut(file, "#"); has {
				if _, err := os.Stat(filepath.Join(m.vault, filepath.FromSlash(before))); err == nil {
					file = before
				}
			}
			file = strings.TrimSuffix(file, "/")
			if !visible(file) {
				http.Error(w, "附件路径无效", 400)
				return
			}
			refs = append(refs, file)
		}
		inst := m.instance(*role, dir)
		if !inst.busy.CompareAndSwap(false, true) {
			http.Error(w, "该角色正在回复中，请等待完成或先停止。", 409)
			return
		}
		defer inst.busy.Store(false)
		inst.mu.Lock()
		if inst.h == nil {
			h, err := m.harnessFor(*role)
			if err != nil {
				inst.mu.Unlock()
				http.Error(w, err.Error(), 503)
				return
			}
			inst.h = h
		}
		inst.mu.Unlock()
		primed := inst.primed
		prompt := compose(inst, in.Message, refs)
		out, err := m.runTurn(inst, prompt)
		if err != nil {
			inst.primed = primed
			http.Error(w, err.Error(), 502)
			return
		}
		respond(w, out)
	})

	mux.HandleFunc("POST /api/agents/stop", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Role string `json:"role"`
			Dir  string `json:"dir"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil || in.Role == "" {
			http.Error(w, "参数无效", 400)
			return
		}
		inst := m.find(in.Role, in.Dir)
		var h harness.Harness
		if inst != nil {
			inst.mu.Lock()
			h = inst.h
			inst.mu.Unlock()
		}
		if h == nil {
			respond(w, map[string]any{"stopped": false})
			return
		}
		if err := h.Abort(); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		respond(w, map[string]any{"stopped": true})
	})

	// GET /api/agents/history serves one course dir's persisted session via
	// the role's own harness; backends without durable sessions answer empty.
	mux.HandleFunc("GET /api/agents/history", func(w http.ResponseWriter, r *http.Request) {
		dir := r.URL.Query().Get("dir")
		if dir == "" {
			dir = "."
		}
		if dir != "." {
			if !visible(dir) {
				http.Error(w, "目录无效", 400)
				return
			}
			if _, err := os.Stat(filepath.Join(m.vault, filepath.FromSlash(dir), "_course.md")); err != nil {
				http.Error(w, "该目录不是课程", 400)
				return
			}
		}
		roles, err := m.Roles()
		if err != nil {
			http.Error(w, err.Error(), 503)
			return
		}
		name := r.URL.Query().Get("role")
		if name == "" {
			name = "study"
		}
		var role *RoleInfo
		for i := range roles {
			if roles[i].Name == name {
				role = &roles[i]
				break
			}
		}
		if role == nil {
			http.Error(w, "未知角色，请刷新角色列表。", 400)
			return
		}
		h, err := m.harnessFor(*role)
		if err != nil {
			http.Error(w, err.Error(), 503)
			return
		}
		respond(w, map[string]any{"turns": h.History(m.absDir(dir))})
	})

	mux.HandleFunc("POST /api/agents/new", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Role string `json:"role"`
			Dir  string `json:"dir"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil || in.Role == "" {
			http.Error(w, "参数无效", 400)
			return
		}
		inst := m.find(in.Role, in.Dir)
		if inst == nil {
			respond(w, map[string]any{"reset": true})
			return
		}
		if !inst.busy.CompareAndSwap(false, true) {
			http.Error(w, "请先停止当前回答。", 409)
			return
		}
		defer inst.busy.Store(false)
		inst.primed = false
		if inst.h != nil {
			inst.h.NewSession()
		}
		respond(w, map[string]any{"reset": true})
	})
}

// find returns an existing instance without creating one.
func (m *AgentManager) find(role, dir string) *agentInstance {
	if dir == "" {
		dir = "."
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inst[role+"\x00"+dir]
}
