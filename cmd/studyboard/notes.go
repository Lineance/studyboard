package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// notes.go owns the two controlled write paths into the Vault: mastery taps
// and note saving. Both refuse anything outside the visible Vault, and both
// return the new modification time so the browser can take an optimistic
// lock before its next write.

var masteryField = regexp.MustCompile(`(?m)^mastery:[^\r\n]*`)

// patchMastery rewrites or creates the mastery line inside frontmatter,
// preserving the rest of the file byte for byte.
func patchMastery(data []byte, value int) string {
	n := strconv.Itoa(value)
	if head, tail, has := cutFrontmatter(string(data)); has {
		fields := head[3 : len(head)-4]
		if masteryField.MatchString(fields) {
			fields = masteryField.ReplaceAllString(fields, "mastery: "+n)
		} else {
			fields += "\nmastery: " + n
		}
		return head[:3] + fields + head[len(head)-4:] + tail
	}
	return "---\nmastery: " + n + "\n---\n\n" + string(data)
}

func registerNotes(mux *http.ServeMux, a *app) {
	mux.HandleFunc("POST /api/notes/mastery", setMastery(a.root))
	mux.HandleFunc("POST /api/files/content", saveNote(a.root))
}

func decodeBody[T any](w http.ResponseWriter, r *http.Request, limit int64) (T, bool) {
	var body T
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "请求格式无效", 400)
		return body, false
	}
	return body, true
}

// head spans the opening and closing "---" lines (any line ending); tail
// starts right after the closing dashes.
func cutFrontmatter(s string) (string, string, bool) {
	if !strings.HasPrefix(s, "---") {
		return "", s, false
	}
	rest := s[3:]
	nl := strings.IndexByte(rest, '\n')
	if nl < 0 || strings.TrimRight(rest[:nl], "\r") != "" {
		return "", s, false
	}
	start := 3 + nl + 1
	i := strings.Index(s[start:], "\n---")
	if i < 0 {
		return "", s, false
	}
	end := start + i + 4
	return s[:end], s[end:], true
}

func setMastery(root *os.Root) http.HandlerFunc {
	type req struct {
		Path  string `json:"path"`
		Value int    `json:"value"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		in, ok := decodeBody[req](w, r, 16<<10)
		if !ok {
			return
		}
		if in.Value < 0 || in.Value > 4 {
			http.Error(w, "掌握度应为 0–4", 400)
			return
		}
		if !visible(in.Path) || !strings.EqualFold(path.Ext(in.Path), ".md") {
			http.Error(w, "路径无效", 400)
			return
		}
		slash := filepath.FromSlash(in.Path)
		// no client-side lock: the server CAS-retries (read, patch, verify mtime, write back) on conflict.
		var mtime int64
		applied := false
		for attempt := 0; attempt < 3 && !applied; attempt++ {
			info, err := root.Stat(slash)
			if err != nil || !info.Mode().IsRegular() {
				http.Error(w, "笔记不存在", 404)
				return
			}
			m0 := info.ModTime().UnixNano()
			data, err := readRaw(root, slash, 4<<20)
			if err != nil {
				http.Error(w, "无法读取笔记", 400)
				return
			}
			info2, err := root.Stat(slash)
			if err != nil || info2.ModTime().UnixNano() != m0 {
				continue
			}
			mtime, err = writeNote(root, in.Path, patchMastery(data, in.Value))
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			applied = true
		}
		if !applied {
			http.Error(w, "笔记修改过于频繁，请稍后重试。", 409)
			return
		}
		respond(w, map[string]any{"mtime": mtime})
	}
}

func saveNote(root *os.Root) http.HandlerFunc {
	type req struct {
		Path  string `json:"path"`
		Text  string `json:"text"`
		Mtime int64  `json:"mtime"`
	}
	return func(w http.ResponseWriter, r *http.Request) {
		in, ok := decodeBody[req](w, r, 5<<20)
		if !ok {
			return
		}
		if !visible(in.Path) || !strings.EqualFold(path.Ext(in.Path), ".md") {
			http.Error(w, "路径无效", 400)
			return
		}
		if len(in.Text) > 4<<20 {
			http.Error(w, "超过 4 MiB 上限", 400)
			return
		}
		info, err := root.Stat(filepath.FromSlash(in.Path))
		if err != nil || !info.Mode().IsRegular() {
			http.Error(w, "笔记不存在或已移动", 404)
			return
		}
		if in.Mtime != 0 && info.ModTime().UnixNano() != in.Mtime {
			http.Error(w, "笔记已在 Obsidian 或其他窗口被修改，请取消编辑后重新打开。", 409)
			return
		}
		mtime, err := writeNote(root, in.Path, in.Text)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		respond(w, map[string]any{"mtime": mtime})
	}
}
