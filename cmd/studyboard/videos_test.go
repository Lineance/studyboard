package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

type videoTransport func(*http.Request) (*http.Response, error)

func (f videoTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVideoDirectory(t *testing.T) {
	var body string
	client := &http.Client{Transport: videoTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://api.bilibili.com/x/player/pagelist?bvid=BV1234567890" || r.Header.Get("Cookie") != "" {
			t.Fatal("unexpected upstream request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	get := func(id string) int {
		req := httptest.NewRequest("GET", "/?bvid="+id, nil)
		req.Header.Set("Cookie", "private=1")
		w := httptest.NewRecorder()
		videoParts(client)(w, req)
		return w.Code
	}
	if get("https://example.org") != 400 {
		t.Fatal("accepted URL")
	}
	body = `{"code":0,"data":[{"cid":42,"page":2,"part":"第二节","duration":65}]}`
	if get("BV1234567890") != 200 {
		t.Fatal("valid directory failed")
	}
	for _, body = range []string{`{"code":-1}`, `{"code":0,"data":[]}`, `{"code":0,"data":[{"page":1,"part":"a"},{"page":1,"part":"b"}]}`, "not json"} {
		if get("BV1234567890") != 502 {
			t.Fatal("accepted invalid directory", body)
		}
	}
}

func TestVideoCatalog(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	mux := http.NewServeMux()
	registerVideos(mux, &app{root: root})
	post := func(body string) int {
		req := httptest.NewRequest("POST", "/api/videos", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w.Code
	}
	const input = `{"revision":"new","links":[{"bv":"BV1234567890","course":"课程/数学/_course.md","page":2,"part":"概率","targets":["课程/数学/概率.md"],"watched":true}]}`
	if post(strings.Replace(input, "课程/数学/概率.md", "../outside", 1)) != 400 {
		t.Fatal("invalid target")
	}
	if post(input) != 200 || post(input) != 409 {
		t.Fatal("expected conflict on stale revision")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/videos", nil))
	var data struct {
		Revision string
		Links    []videoLink
	}
	if json.Unmarshal(w.Body.Bytes(), &data) != nil || len(data.Links) != 1 || !data.Links[0].Watched || data.Links[0].Page != 2 || data.Revision == "new" {
		t.Fatalf("round trip failed: %s", w.Body.String())
	}
}
