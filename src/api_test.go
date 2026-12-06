// api_test.go

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAPI(t *testing.T) {
	var embeds atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"test:latest"}]}`))
		case "/api/embed":
			embeds.Add(1)
			w.Write([]byte(`{"embeddings":[[1,0,0]]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	s, e := openStore(context.Background(), filepath.Join(t.TempDir(), "api.sqlite"), "test", 3)
	if e != nil {
		t.Fatal(e)
	}
	defer s.db.Close()
	handler := (&application{s, newOllama(upstream.URL, "test")}).routes()
	request := func(method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != status {
			t.Fatalf("%s %s: %d: %s", method, path, w.Code, w.Body)
		}
		return w
	}
	request("GET", "/v1/health", "", 200)
	created := request("POST", "/v1/ingest", `{"text":"public"}`, 201)
	var entry struct {
		ID      int64 `json:"id"`
		Created bool  `json:"created"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &entry); err != nil || entry.ID <= 0 || !entry.Created {
		t.Fatalf("ingest: %s", created.Body)
	}
	before := embeds.Load()
	duplicate := request("POST", "/v1/ingest", `{"namespace":"default","text":"public"}`, 200)
	var repeated struct {
		ID      int64 `json:"id"`
		Created bool  `json:"created"`
	}
	if err := json.Unmarshal(duplicate.Body.Bytes(), &repeated); err != nil || repeated.ID != entry.ID || repeated.Created || embeds.Load() != before {
		t.Fatalf("duplicate: %s", duplicate.Body)
	}
	request("POST", "/v1/ingest", `{"namespace":"private","text":"public"}`, 201)
	w := request("POST", "/v1/search", `{"query":"test"}`, 200)
	var response struct{ Results []result }
	if e = json.Unmarshal(w.Body.Bytes(), &response); e != nil || len(response.Results) != 1 || response.Results[0].Text != "public" || response.Results[0].ID != entry.ID {
		t.Fatalf("search result: %s", w.Body)
	}
	request("POST", "/v1/ingest", `{"namespace":"other","text":"other"}`, 201)
	for _, tc := range []struct {
		body  string
		count int
	}{
		{`{"query":"test","namespaces":["default","private"]}`, 2},
		{`{"query":"test","namespaces":["*"]}`, 3},
		{`{"query":"test","namespace":"*"}`, 3},
		{`{"query":"test","namespaces":["private","private"]}`, 1},
		{`{"query":"test","namespaces":["missing"]}`, 0},
		{`{"query":"test","namespaces":["*"],"limit":1}`, 1},
	} {
		before := embeds.Load()
		w := request("POST", "/v1/search", tc.body, 200)
		var got struct{ Results []result }
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Results) != tc.count || embeds.Load() != before+1 {
			t.Fatalf("search %s: %s", tc.body, w.Body)
		}
		for _, r := range got.Results {
			if r.Namespace == "" {
				t.Fatal("missing namespace")
			}
		}
	}
	for _, bad := range []string{`{"query":"x","namespaces":[]}`, `{"query":"x","namespace":"default","namespaces":["private"]}`, `{"query":"x","namespaces":["*","private"]}`, `{"query":"x","namespaces":[""]}`} {
		before := embeds.Load()
		request("POST", "/v1/search", bad, 400)
		if embeds.Load() != before {
			t.Fatal("invalid search called Ollama")
		}
	}
	// Seed mixed content without requiring FFmpeg for the JSON filter tests.
	for _, ns := range []string{"default", "private"} {
		for _, kind := range []string{"image/avif", "audio/ogg"} {
			data := []byte(kind)
			if _, _, err := s.ingestContent(context.Background(), ns, kind, data, contentHash(kind, data), []float32{1, 0, 0}, "sample"); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		body, kind string
		count      int
	}{
		{`{"query":"x","namespaces":["*"],"content_type":"*"}`, "", 5},
		{`{"query":"x","namespaces":["*"],"content_type":"text/*"}`, "text/plain", 3},
		{`{"query":"x","namespaces":["*"],"content_type":"image/*","limit":1}`, "image/avif", 1},
		{`{"query":"x","namespaces":["default","private"],"content_type":"audio/ogg"}`, "audio/ogg", 2},
		{`{"query":"x","namespace":"private","content_type":"IMAGE/AVIF"}`, "image/avif", 1},
		{`{"query":"x","namespace":"missing","content_type":"image/*"}`, "", 0},
		{`{"query":"x","namespaces":["*"],"content_type":"video/*"}`, "", 0},
	} {
		w := request("POST", "/v1/search", tc.body, 200)
		var got struct{ Results []result }
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Results) != tc.count {
			t.Fatalf("filter %s: %s", tc.body, w.Body)
		}
		for _, r := range got.Results {
			if tc.kind != "" && r.ContentType != tc.kind {
				t.Fatalf("wrong type: %+v", r)
			}
		}
	}
	for _, value := range []string{"image", "*/avif", "image/a*", "image/", "image/*;x=y", "image/*/x"} {
		before := embeds.Load()
		request("POST", "/v1/search", fmt.Sprintf(`{"query":"x","content_type":%q}`, value), 400)
		if embeds.Load() != before {
			t.Fatal("invalid filter called Ollama")
		}
	}
	// Remove synthetic media so the remaining existing assertions are unchanged.
	if _, err := s.db.Exec(`DELETE FROM chunks WHERE content_type != 'text/plain'`); err != nil {
		t.Fatal(err)
	}
	removeBody := fmt.Sprintf(`{"id":%d}`, entry.ID)
	w = request("POST", "/v1/remove", fmt.Sprintf(`{"namespace":"private","id":%d}`, entry.ID), 200)
	if w.Body.String() != "{\"removed\":0}\n" {
		t.Fatal(w.Body.String())
	}
	w = request("POST", "/v1/remove", removeBody, 200)
	if w.Body.String() != "{\"removed\":1}\n" {
		t.Fatal(w.Body.String())
	}
	w = request("POST", "/v1/remove", removeBody, 200)
	if w.Body.String() != "{\"removed\":0}\n" {
		t.Fatal(w.Body.String())
	}
	for _, bad := range []string{`{"text":"public"}`, `{}`, `{"id":0}`, `{"id":-1}`, `{"id":1.5}`, `{"id":"1"}`} {
		request("POST", "/v1/remove", bad, 400)
	}
	w = request("POST", "/v1/search", `{"query":"test"}`, 200)
	if !strings.Contains(w.Body.String(), `"results":[]`) {
		t.Fatal(w.Body.String())
	}
	request("POST", "/v1/ingest", `{"text":""}`, 400)
	request("POST", "/v1/search", `{"query":"x","limit":-1}`, 400)
	request("GET", "/v1/search", "", 405)
}
