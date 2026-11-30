package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/TupiNUMBooR/semantic-store/logger"
)

var version = "dev"

const appName = "semantic-store"
const listenAddr = ":8080"

type application struct {
	storage *store
	ollama  *ollama
}
type textRequest struct {
	Namespace string `json:"namespace"`
	Text      string `json:"text"`
}
type removeRequest struct {
	Namespace string `json:"namespace"`
	ID        int64  `json:"id"`
}
type searchRequest struct {
	Namespaces  []string `json:"namespaces"`
	Namespace   string   `json:"namespace"`
	Query       string   `json:"query"`
	Limit       int      `json:"limit"`
	ContentType string   `json:"content_type"`
}

func namespace(s string) string {
	if s == "" {
		return "default"
	}
	return s
}
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		var max *http.MaxBytesError
		if errors.As(e, &max) {
			problem(w, 413, "request too large")
		} else {
			problem(w, 400, "invalid JSON")
		}
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		problem(w, 400, "expected one JSON object")
		return false
	}
	return true
}
func (a *application) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/ingest", a.ingest)
	mux.HandleFunc("POST /v1/remove", a.remove)
	mux.HandleFunc("POST /v1/search", a.search)
	mux.HandleFunc("GET /v1/health", a.health)
	mux.HandleFunc("GET /v1/content/{id}", a.getContent)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.Debug("%s %s", r.Method, r.URL.Path)
		mux.ServeHTTP(w, r)
	})
}
func (a *application) ingest(w http.ResponseWriter, r *http.Request) {
	if isMultipart(r) {
		a.ingestMedia(w, r)
		return
	}
	var p textRequest
	if !decode(w, r, &p) {
		return
	}
	if strings.TrimSpace(p.Text) == "" {
		problem(w, 400, "text required")
		return
	}
	ns := namespace(p.Namespace)
	id, e := a.storage.find(r.Context(), ns, p.Text)
	if e != nil {
		logger.Error("ingest lookup: %v", e)
		problem(w, 500, "storage failed")
		return
	}
	if id != 0 {
		reply(w, 200, map[string]any{"id": id, "created": false})
		return
	}
	v, e := a.ollama.embed(r.Context(), p.Text)
	if e != nil {
		logger.Error("ingest embedding: %v", e)
		problem(w, 502, "embedding failed")
		return
	}
	id, created, e := a.storage.ingest(r.Context(), ns, p.Text, v)
	if e != nil {
		logger.Error("ingest: %v", e)
		problem(w, 500, "storage failed")
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	reply(w, status, map[string]any{"id": id, "created": created})
}
func (a *application) remove(w http.ResponseWriter, r *http.Request) {
	var p removeRequest
	if !decode(w, r, &p) {
		return
	}
	if p.ID <= 0 {
		problem(w, 400, "positive id required")
		return
	}
	n, e := a.storage.remove(r.Context(), namespace(p.Namespace), p.ID)
	if e != nil {
		logger.Error("remove: %v", e)
		problem(w, 500, "storage failed")
		return
	}
	reply(w, 200, map[string]int64{"removed": n})
}
func (a *application) search(w http.ResponseWriter, r *http.Request) {
	var p searchRequest
	var file []byte
	var filename string
	if isMultipart(r) {
		fields, data, name, ok := readMedia(w, r, true)
		if !ok {
			return
		}
		file, filename = data, name
		p.Namespace = fields["namespace"]
		p.ContentType = fields["content_type"]
		if raw, exists := fields["namespaces"]; exists {
			if json.Unmarshal([]byte(raw), &p.Namespaces) != nil || p.Namespaces == nil {
				problem(w, 400, "namespaces must be a JSON array")
				return
			}
		}
		if raw, exists := fields["limit"]; exists {
			var err error
			p.Limit, err = strconv.Atoi(raw)
			if err != nil {
				problem(w, 400, "invalid limit")
				return
			}
		}
	} else if !decode(w, r, &p) {
		return
	}
	if p.Limit == 0 {
		p.Limit = 5
	}
	if (file == nil && strings.TrimSpace(p.Query) == "") || p.Limit < 1 || p.Limit > 100 {
		problem(w, 400, "query required; limit must be 1–100")
		return
	}
	ns := p.Namespaces
	if ns == nil {
		ns = []string{namespace(p.Namespace)}
	} else if p.Namespace != "" || len(ns) == 0 || len(ns) > 100 {
		problem(w, 400, "use namespace or 1–100 namespaces")
		return
	}
	for _, name := range ns {
		if strings.TrimSpace(name) == "" || (name == "*" && len(ns) != 1) {
			problem(w, 400, "invalid namespaces; wildcard must be alone")
			return
		}
	}
	if len(ns) == 1 && ns[0] == "*" {
		ns = nil
	}
	if !validContentType(p.ContentType) {
		problem(w, 400, "invalid content_type; expected MIME type, type/* or *")
		return
	}
	p.ContentType = strings.ToLower(p.ContentType)
	var input any = p.Query
	if file != nil {
		_, _, mediaInput, err := processMedia(r.Context(), filename, file, false)
		if err != nil {
			logger.Error("search media: %v", err)
			problem(w, 422, "media conversion failed or unsupported format")
			return
		}
		input = mediaInput
	}
	v, e := a.ollama.embed(r.Context(), input)
	if e != nil {
		logger.Error("search embedding: %v", e)
		problem(w, 502, "embedding failed")
		return
	}
	out, e := a.storage.search(r.Context(), ns, v, p.Limit, p.ContentType)
	if e != nil {
		logger.Error("search: %v", e)
		problem(w, 500, "storage failed")
		return
	}
	reply(w, 200, map[string]any{"results": out})
}
func (a *application) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	var one int
	if e := a.storage.db.QueryRowContext(ctx, "SELECT 1").Scan(&one); e != nil {
		problem(w, 503, "SQLite unavailable")
		return
	}
	ok, e := a.ollama.available(ctx)
	if e != nil || !ok {
		problem(w, 503, "Ollama or model unavailable")
		return
	}
	reply(w, 200, map[string]string{"status": "ready"})
}
func run(ctx context.Context) error {
	logger.Info("Starting %s (version=%s)", appName, version)
	raw, model := os.Getenv("OLLAMA_URL"), os.Getenv("EMBEDDING_MODEL")
	u, e := url.Parse(raw)
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || strings.TrimSpace(model) == "" {
		return fmt.Errorf("OLLAMA_URL and EMBEDDING_MODEL required")
	}
	name := os.Getenv("SQLITE_FILENAME")
	if name == "" {
		name = "semantic-store.sqlite"
	}
	if filepath.Base(name) != name || name == "." || name == ".." || strings.ContainsAny(name, "?\\#\x00") {
		return fmt.Errorf("invalid SQLITE_FILENAME")
	}
	if e = os.MkdirAll("/data", 0755); e != nil {
		return e
	}
	o := newOllama(raw, model)
	var v []float32
	for {
		e = o.prepare(ctx)
		if e == nil {
			v, e = o.embed(ctx, "initialization")
		}
		if e == nil {
			break
		}
		logger.Warn("waiting for Ollama: %v", e)
		select {
		case <-ctx.Done():
			logger.Info("Stopped %s (version=%s)", appName, version)
			return nil
		case <-time.After(4 * time.Second):
		}
	}
	s, e := openStore(ctx, filepath.Join("/data", name), model, len(v))
	if e != nil {
		return e
	}
	defer s.db.Close()
	a := &application{s, o}
	server := &http.Server{Addr: listenAddr, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	listener, e := net.Listen("tcp", server.Addr)
	if e != nil {
		return e
	}
	go func() { done <- server.Serve(listener) }()
	logger.Info("Listening on %s", listenAddr)
	select {
	case e = <-done:
		if errors.Is(e, http.ErrServerClosed) {
			return nil
		}
		return e
	case <-ctx.Done():
		logger.Info("Shutting down %s (version=%s)", appName, version)
		shutdown, cancel := context.WithTimeout(context.Background(), 9*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		logger.Info("Stopped %s (version=%s)", appName, version)
		return nil
	}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e := run(ctx); e != nil {
		logger.Error("%v", e)
		os.Exit(1)
	}
}

func isMultipart(r *http.Request) bool {
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return kind == "multipart/form-data"
}
func (a *application) getContent(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if e != nil || id <= 0 {
		problem(w, 400, "positive id required")
		return
	}
	kind, data, e := a.storage.content(r.Context(), namespace(r.URL.Query().Get("namespace")), id)
	if errors.Is(e, sql.ErrNoRows) {
		problem(w, 404, "content not found")
		return
	}
	if e != nil {
		logger.Error("content: %v", e)
		problem(w, 500, "storage failed")
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Write(data)
}

// Accept exact MIME types and a wildcard only in the subtype position.
func validContentType(value string) bool {
	if value == "" || value == "*" {
		return true
	}
	major, minor, ok := strings.Cut(value, "/")
	if !ok || major == "" || minor == "" || strings.Contains(major, "*") || (minor != "*" && strings.Contains(minor, "*")) {
		return false
	}
	for _, token := range []string{major, minor} {
		for _, c := range token {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("!#$&^_.+-*", c)) {
				return false
			}
		}
	}
	return true
}
