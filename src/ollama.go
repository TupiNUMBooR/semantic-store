package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/TupiNUMBooR/semantic-store/logger"
	"net/http"
	"strings"
	"time"
)

type ollama struct {
	url, model string
	client     *http.Client
}

func newOllama(url, model string) *ollama {
	return &ollama{strings.TrimRight(url, "/"), model, &http.Client{Timeout: 30 * time.Minute}}
}
func (o *ollama) call(ctx context.Context, method, path string, input, output any) error {
	var body io.Reader
	if input != nil {
		b, e := json.Marshal(input)
		if e != nil {
			return e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, o.url+path, body)
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := o.client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Ollama %s: HTTP %d", path, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(output)
}
func (o *ollama) available(ctx context.Context) (bool, error) {
	var r struct {
		Models []struct {
			Name  string
			Model string
		}
	}
	if e := o.call(ctx, "GET", "/api/tags", nil, &r); e != nil {
		return false, e
	}
	name := o.model
	if !strings.Contains(strings.Split(name, "/")[len(strings.Split(name, "/"))-1], ":") {
		name += ":latest"
	}
	for _, m := range r.Models {
		if m.Name == name || m.Model == name || m.Name == o.model {
			return true, nil
		}
	}
	return false, nil
}
func (o *ollama) prepare(ctx context.Context) error {
	ok, e := o.available(ctx)
	if e != nil {
		return e
	}
	if ok {
		return nil
	}
	logger.Info("Downloading embedding model %s", o.model)
	var r struct{ Status, Error string }
	if e = o.call(ctx, "POST", "/api/pull", map[string]any{"model": o.model, "stream": false}, &r); e != nil {
		return e
	}
	if r.Status != "success" || r.Error != "" {
		return fmt.Errorf("model pull failed: %s", r.Error)
	}
	return nil
}
func (o *ollama) embed(ctx context.Context, text string) ([]float32, error) {
	var r struct{ Embeddings [][]float32 }
	e := o.call(ctx, "POST", "/api/embed", map[string]any{"model": o.model, "input": text, "truncate": false}, &r)
	if e != nil {
		return nil, e
	}
	if len(r.Embeddings) != 1 || len(r.Embeddings[0]) == 0 {
		return nil, fmt.Errorf("invalid embedding response")
	}
	return r.Embeddings[0], nil
}
