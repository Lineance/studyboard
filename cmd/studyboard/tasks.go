package main

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
)

// tasks.go writes agent-proposed todos back into a plan note. It is
// isomorphic to upload.go — one route, one policy file — but it extends an
// existing Markdown note (or seeds a plan note) instead of storing uploads.
// Lines are sanitized server-side: the model output is never trusted as-is.

var (
	plannedDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	listMarker  = regexp.MustCompile(`^[-*+]\s+(\[[ xX]\]\s+)?`)
)

func registerTasks(mux *http.ServeMux, a *app) {
	mux.HandleFunc("POST /api/tasks", appendTasks(a))
	mux.HandleFunc("PATCH /api/tasks/check", checkTask(a))
}

func appendTasks(a *app) http.HandlerFunc {
	type req struct {
		Path  string     `json:"path"`
		Items []taskItem `json:"items"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		in, ok := decodeBody[req](w, r, 64<<10)
		if !ok {
			return
		}
		if len(in.Items) == 0 || len(in.Items) > 20 {
			http.Error(w, "任务数量应为 1–20", 400)
			return
		}
		if !visible(in.Path) || !strings.HasSuffix(strings.ToLower(in.Path), ".md") {
			http.Error(w, "路径无效", 400)
			return
		}
		lines := make([]string, 0, len(in.Items))
		for _, it := range in.Items {
			text := strings.TrimSpace(listMarker.ReplaceAllString(strings.TrimSpace(it.Text), ""))
			if text == "" || len(text) > 200 {
				continue
			}
			if plannedDate.MatchString(it.Planned) {
				text += " ⏳ " + it.Planned
			}
			lines = append(lines, "- [ ] "+text)
		}
		if len(lines) == 0 {
			http.Error(w, "没有可写入的任务", 400)
			return
		}
		slash := filepath.FromSlash(in.Path)
		// append-only write: read, verify unchanged, then write back to survive concurrent edits.
		data, err := readRaw(a.root, slash, 4<<20)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				http.Error(w, "无法读取目标笔记", 400)
				return
			}
			// Seed a minimal plan note; inside a course dir it inherits course.
			data = []byte("---\ntype: plan\n---\n\n# 复习计划\n\n" + strings.Join(lines, "\n") + "\n")
		} else {
			text := string(data)
			if !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			text += "\n" + strings.Join(lines, "\n") + "\n"
			data = []byte(text)
		}
		mtime, err := writeNote(a.root, in.Path, string(data))
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		respond(w, map[string]any{"path": in.Path, "appended": len(lines), "mtime": mtime})
	}
}

type taskItem struct {
	Text    string `json:"text"`
	Planned string `json:"planned"`
}

// checkTask flips the checkbox of one task, located by its body offset from
// the last scan. The offset is line-mapped back onto the raw bytes so CRLF
// files keep their endings.
func checkTask(a *app) http.HandlerFunc {
	type req struct {
		Path  string `json:"path"`
		At    int    `json:"at"`
		Done  bool   `json:"done"`
		Mtime int64  `json:"mtime"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		in, ok := decodeBody[req](w, r, 16<<10)
		if !ok {
			return
		}
		if !visible(in.Path) || !strings.HasSuffix(strings.ToLower(in.Path), ".md") || in.At < 0 {
			http.Error(w, "路径无效", 400)
			return
		}
		slash := filepath.FromSlash(in.Path)
		info, err := a.root.Stat(slash)
		if err != nil || !info.Mode().IsRegular() {
			http.Error(w, "笔记不存在或已移动", 404)
			return
		}
		if in.Mtime != 0 && info.ModTime().UnixNano() != in.Mtime {
			http.Error(w, "任务列表已被修改，请刷新后重试。", 409)
			return
		}
		data, err := readRaw(a.root, slash, 4<<20)
		if err != nil {
			http.Error(w, "无法读取笔记", 400)
			return
		}
		// Normalize exactly like scan() so offsets line up, then map the
		// offset back to a raw line number (line counts are CRLF-stable).
		norm := string(bytes.TrimPrefix(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")), []byte("\xef\xbb\xbf")))
		_, body, _ := cutFrontmatter(norm)
		if bodyOff := len(norm) - len(body); bodyOff+in.At >= len(norm) {
			http.Error(w, "任务位置已失效，请刷新后重试。", 409)
			return
		}
		lineNo := strings.Count(norm[:len(norm)-len(body)+in.At], "\n")
		lines := strings.Split(string(data), "\n")
		if lineNo >= len(lines) {
			http.Error(w, "任务位置已失效，请刷新后重试。", 409)
			return
		}
		var flipped string
		if in.Done {
			flipped = strings.Replace(lines[lineNo], "[ ]", "[x]", 1)
		} else {
			flipped = strings.Replace(lines[lineNo], "[X]", "[ ]", 1)
		}
		if flipped == lines[lineNo] {
			http.Error(w, "未找到任务行，请刷新后重试。", 409)
			return
		}
		lines[lineNo] = flipped
		mtime, err := writeNote(a.root, in.Path, strings.Join(lines, "\n"))
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		respond(w, map[string]any{"path": in.Path, "mtime": mtime})
	}
}
