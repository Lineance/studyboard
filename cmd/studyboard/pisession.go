package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// pisession.go reads the latest on-disk pi session (~/.pi/agent/sessions)
// for one working directory and reduces it to chat turns for the history endpoint.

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
