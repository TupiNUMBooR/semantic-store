// ollama_test.go

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOllama(t *testing.T) {
	loaded := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			if loaded {
				w.Write([]byte(`{"models":[{"name":"test:latest"}]}`))
			} else {
				w.Write([]byte(`{"models":[]}`))
			}
		case "/api/pull":
			loaded = true
			w.Write([]byte(`{"status":"success"}`))
		case "/api/embed":
			var p map[string]any
			json.NewDecoder(r.Body).Decode(&p)
			if p["truncate"] != false {
				t.Error("truncate must be false")
			}
			w.Write([]byte(`{"embeddings":[[1,0,0]]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	o := newOllama(server.URL, "test")
	if e := o.prepare(context.Background()); e != nil {
		t.Fatal(e)
	}
	v, e := o.embed(context.Background(), "test")
	if e != nil || len(v) != 3 {
		t.Fatalf("%v %v", v, e)
	}
}
