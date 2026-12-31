package main

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// scanCache keeps the last scan; a stat-only WalkDir fingerprint decides when to rescan.
type scanCache struct {
	mu    sync.Mutex
	fp    string
	files []string
	ov    overview
	valid bool
}

func (c *scanCache) get(root *os.Root, now time.Time) ([]string, overview, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fp := fingerprint(root)
	if c.valid && fp == c.fp {
		return c.files, c.ov, nil
	}
	files, ov, err := scan(root, now)
	if err != nil {
		return nil, ov, err
	}
	c.files, c.ov, c.fp, c.valid = files, ov, fp, true
	return files, ov, nil
}

func fingerprint(root *os.Root) string {
	h := sha256.New()
	fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if info, e := d.Info(); e == nil {
			fmt.Fprintf(h, "%s|%d|%d;", path, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil))
}

// files.go owns the read side of the Vault: the file index, the overview
// scan and raw content serving.
func registerFiles(mux *http.ServeMux, a *app, cache *scanCache) {
	index := func(w http.ResponseWriter, r *http.Request) {
		files, summary, err := cache.get(a.root, time.Now())
		if err != nil {
			http.Error(w, "无法读取文件目录", 500)
			return
		}
		etag := fmt.Sprintf("%x", sha256.Sum256([]byte(files[0]+fmt.Sprint(len(summary.Events)))))
		w.Header().Set("ETag", etag[:16])
		if match := r.Header.Get("If-None-Match"); match == etag[:16] {
			w.WriteHeader(304)
			return
		}
		if r.URL.Path == "/api/overview" {
			respond(w, summary)
			return
		}
		w.Header().Set("ETag", etag[:16])
		respond(w, map[string]any{"id": a.id, "files": files, "overview": summary})
	}
	mux.HandleFunc("GET /api/files", index)
	mux.HandleFunc("GET /api/overview", index)
	mux.HandleFunc("GET /api/files/content", func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("path")
		if !visible(p) {
			http.NotFound(w, r)
			return
		}
		f, err := a.root.Open(filepath.FromSlash(p))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Vault-Mtime", fmt.Sprint(info.ModTime().UnixNano()))
		typ := map[string]string{".md": "text/plain; charset=utf-8", ".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif"}[strings.ToLower(path.Ext(p))]
		if typ == "" {
			typ = "application/octet-stream"
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.Header().Set("Content-Type", typ)
		http.ServeContent(w, r, path.Base(p), info.ModTime(), f)
	})
}
