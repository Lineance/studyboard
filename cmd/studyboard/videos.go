package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sync"
	"time"
)

const videoFile = ".studyboard-videos.json"
const videoLimit = 4 << 20

var bvID = regexp.MustCompile(`^BV[0-9A-Za-z]{10}$`)

type videoPart struct {
	Page     int    `json:"page"`
	CID      int64  `json:"cid"`
	Part     string `json:"part"`
	Duration int    `json:"duration"`
}

type videoLink struct {
	videoPart
	BV      string   `json:"bv"`
	Course  string   `json:"course"`
	Targets []string `json:"targets"`
	Watched bool     `json:"watched"`
}

func (p videoPart) valid() bool {
	return p.Page > 0 && p.Page <= 10000 && p.CID >= 0 && p.CID < 1<<53 && p.Duration >= 0 && len(p.Part) > 0 && len(p.Part) <= 2048
}

// Accept an ID only. Never forward user URLs, cookies or upstream redirects.
func videoParts(client *http.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("bvid")
		if !bvID.MatchString(id) {
			http.Error(w, "BV 号无效", 400)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), "GET", "https://api.bilibili.com/x/player/pagelist?bvid="+id, nil)
		if err != nil {
			http.Error(w, "无法创建目录请求", 500)
			return
		}
		res, err := client.Do(req)
		if err != nil {
			http.Error(w, "无法连接哔哩哔哩，可手动粘贴目录", 502)
			return
		}
		defer res.Body.Close()
		var data struct {
			Code int
			Data []videoPart
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, videoLimit+1))
		if res.StatusCode != 200 || err != nil || len(b) > videoLimit || json.Unmarshal(b, &data) != nil || data.Code != 0 || len(data.Data) == 0 {
			http.Error(w, "未获取到公开视频分 P，请检查链接或手动粘贴目录", 502)
			return
		}
		seen := map[int]bool{}
		for _, p := range data.Data {
			if !p.valid() || seen[p.Page] {
				http.Error(w, "视频目录格式异常", 502)
				return
			}
			seen[p.Page] = true
		}
		respond(w, data.Data)
	}
}

func readVideos(root *os.Root) ([]videoLink, string, error) {
	data, err := readRaw(root, videoFile, videoLimit)
	if errors.Is(err, os.ErrNotExist) {
		return []videoLink{}, "new", nil
	}
	var links []videoLink
	if err != nil || json.Unmarshal(data, &links) != nil || !validVideos(links) {
		return nil, "", errors.New("视频记录无法读取，请检查 " + videoFile)
	}
	return links, fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func validVideos(links []videoLink) bool {
	if links == nil {
		return false
	}
	for _, v := range links {
		if !v.valid() || !bvID.MatchString(v.BV) || !visible(v.Course) || len(v.Targets) == 0 {
			return false
		}
		for _, target := range v.Targets {
			if !visible(target) {
				return false
			}
		}
	}
	return true
}

func registerVideos(mux *http.ServeMux, a *app) {
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	mux.HandleFunc("GET /api/videos/parts", videoParts(client))
	var mu sync.Mutex
	mux.HandleFunc("GET /api/videos", func(w http.ResponseWriter, r *http.Request) {
		links, rev, err := readVideos(a.root)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		respond(w, map[string]any{"links": links, "revision": rev})
	})
	mux.HandleFunc("POST /api/videos", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "需要 JSON", 415)
			return
		}
		in, ok := decodeBody[struct {
			Links    []videoLink
			Revision string
		}](w, r, videoLimit)
		if !ok {
			return
		}
		if !validVideos(in.Links) {
			http.Error(w, "视频记录格式无效", 400)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_, rev, err := readVideos(a.root)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if rev != in.Revision {
			http.Error(w, "视频记录已更新，请重新加载后再试", 409)
			return
		}
		b, err := json.Marshal(in.Links)
		if err != nil || len(b) > videoLimit {
			http.Error(w, "视频记录过大", 400)
			return
		}
		if _, err = writeNote(a.root, videoFile, string(b)); err != nil {
			http.Error(w, "保存视频记录失败", 500)
			return
		}
		respond(w, map[string]any{"revision": fmt.Sprintf("%x", sha256.Sum256(b))})
	})
}
