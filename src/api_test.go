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
