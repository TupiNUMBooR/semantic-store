// ollama_test.go

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestOllama(t *testing.T) {
	var loaded atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			if loaded.Load() {
				w.Write([]byte(`{"models":[{"name":"test:latest"}]}`))
			} else {
				w.Write([]byte(`{"models":[]}`))
			}
		case "/api/pull":
			if loaded.Swap(true) {
				t.Error("pulled an already available model")
			}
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
	if e := o.prepare(context.Background()); e != nil {
		t.Fatal(e)
	}
	v, e := o.embed(context.Background(), "test")
	if e != nil || len(v) != 3 {
		t.Fatalf("%v %v", v, e)
	}
}

func TestOllamaPrepareFailure(t *testing.T) {
	for _, tc := range []struct {
		name, path, reply, message string
		status                     int
	}{
		{"tags unavailable", "/api/tags", "", "Ollama /api/tags: HTTP 503", 503},
		{"pull unavailable", "/api/pull", "", "Ollama /api/pull: HTTP 503", 503},
		{"pull rejected", "/api/pull", `{"status":"error","error":"model not found"}`, "model pull failed: model not found", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == tc.path {
					w.WriteHeader(tc.status)
					fmt.Fprint(w, tc.reply)
					return
				}
				if r.URL.Path == "/api/tags" {
					fmt.Fprint(w, `{"models":[]}`)
					return
				}
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				http.NotFound(w, r)
			}))
			defer server.Close()
			if err := newOllama(server.URL, "test").prepare(context.Background()); err == nil || err.Error() != tc.message {
				t.Fatalf("expected %q, got %v", tc.message, err)
			}
		})
	}
}

func TestOllamaInvalidEmbedding(t *testing.T) {
	for _, reply := range []string{`{"embeddings":[]}`, `{"embeddings":[[]]}`, `{"embeddings":[[1],[2]]}`} {
		t.Run(reply, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, reply)
			}))
			defer server.Close()
			got, err := newOllama(server.URL, "test").embed(context.Background(), "query")
			if got != nil || err == nil || err.Error() != "invalid embedding response" {
				t.Fatalf("expected invalid embedding error, got %v, %v", got, err)
			}
		})
	}
}
