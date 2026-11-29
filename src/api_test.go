package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPI(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"test:latest"}]}`))
		case "/api/embed":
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
	request("POST", "/v1/ingest", `{"text":"public"}`, 200)
	request("POST", "/v1/ingest", `{"namespace":"private","text":"private"}`, 200)
	w := request("POST", "/v1/search", `{"query":"test"}`, 200)
	var response struct{ Results []result }
	if e = json.Unmarshal(w.Body.Bytes(), &response); e != nil || len(response.Results) != 1 || response.Results[0].Text != "public" {
		t.Fatalf("search result: %s", w.Body)
	}
	request("POST", "/v1/remove", `{"text":"public"}`, 200)
	w = request("POST", "/v1/search", `{"query":"test"}`, 200)
	if !strings.Contains(w.Body.String(), `"results":[]`) {
		t.Fatal(w.Body.String())
	}
	request("POST", "/v1/ingest", `{"text":""}`, 400)
	request("POST", "/v1/search", `{"query":"x","limit":-1}`, 400)
	request("GET", "/v1/search", "", 405)
}
