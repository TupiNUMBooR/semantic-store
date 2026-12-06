// media_test.go

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMediaRequestValidation(t *testing.T) {
	handler := (&application{}).routes()
	for _, tc := range []struct {
		name, path, filename, message string
		fields                        [][2]string
	}{
		{name: "missing file", path: "/v1/ingest", message: "invalid multipart request: file required"},
		{name: "duplicate field", path: "/v1/ingest", fields: [][2]string{{"namespace", "one"}, {"namespace", "two"}}, message: "invalid multipart request: duplicate field namespace"},
		{name: "oversized field", path: "/v1/ingest", fields: [][2]string{{"namespace", strings.Repeat("x", 65537)}}, message: "invalid multipart request: field too large"},
		{name: "unexpected field", path: "/v1/ingest", fields: [][2]string{{"limit", "1"}}, message: "invalid multipart request: unexpected field limit"},
		{name: "invalid namespaces", path: "/v1/search", filename: "query.png", fields: [][2]string{{"namespaces", "null"}}, message: "namespaces must be a JSON array"},
		{name: "invalid limit", path: "/v1/search", filename: "query.png", fields: [][2]string{{"limit", "many"}}, message: "invalid limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			m := multipart.NewWriter(&body)
			for _, field := range tc.fields {
				if err := m.WriteField(field[0], field[1]); err != nil {
					t.Fatal(err)
				}
			}
			if tc.filename != "" {
				part, err := m.CreateFormFile("file", tc.filename)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write([]byte("query")); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.Close(); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodPost, tc.path, &body)
			r.Header.Set("Content-Type", m.FormDataContentType())
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			assertAPIError(t, w, 400, tc.message)
		})
	}
}

func TestMediaAPI(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe unavailable")
	}
	var embeds atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input map[string]string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		for kind, b64 := range req.Input {
			b, err := base64.StdEncoding.DecodeString(b64)
			if err != nil || len(b) < 12 {
				t.Error("invalid media input")
				continue
			}
			if kind == "image" && !bytes.HasPrefix(b, []byte("\x89PNG")) {
				t.Error("expected PNG")
			}
			if kind == "audio" && (!bytes.HasPrefix(b, []byte("RIFF")) || string(b[8:12]) != "WAVE") {
				t.Error("expected WAV")
			}
		}
		embeds.Add(1)
		w.Write([]byte(`{"embeddings":[[1,0,0]]}`))
	}))
	defer upstream.Close()
	s, err := openStore(context.Background(), filepath.Join(t.TempDir(), "media.sqlite"), "test", 3)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	handler := (&application{s, newOllama(upstream.URL, "test")}).routes()
	var img bytes.Buffer
	if err = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 32, 32))); err != nil {
		t.Fatal(err)
	}
	wavPath := filepath.Join(t.TempDir(), "tone.wav")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.2", wavPath).CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		t.Fatal(err)
	}
	upload := func(path string, b []byte, search bool, status int, filename string, filters ...string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		if search {
			m.WriteField("namespaces", `["*"]`)
			if len(filters) > 0 {
				m.WriteField("content_type", filters[0])
			}
		} else {
			m.WriteField("namespace", "media")
		}
		p, e := m.CreateFormFile("file", filename)
		if e != nil {
			t.Fatal(e)
		}
		p.Write(b)
		m.Close()
		r := httptest.NewRequest("POST", path, &body)
		r.Header.Set("Content-Type", m.FormDataContentType())
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w
	}
	for _, tc := range []struct {
		data []byte
		kind string
	}{{img.Bytes(), "image/avif"}, {wav, "audio/ogg"}} {
		w := upload("/v1/ingest", tc.data, false, 201, "original.jpg")
		var a struct {
			ID      int64
			Created bool
		}
		if json.Unmarshal(w.Body.Bytes(), &a) != nil || !a.Created || a.ID <= 0 {
			t.Fatal(w.Body.String())
		}
		// Simulate a migrated entry without filename; re-ingest must only fill metadata.
		if _, err := s.db.Exec(`UPDATE chunks SET filename=NULL WHERE id=?`, a.ID); err != nil {
			t.Fatal(err)
		}
		before := embeds.Load()
		w = upload("/v1/ingest", tc.data, false, 200, "renamed.jpg")
		var dup struct {
			ID      int64
			Created bool
		}
		if json.Unmarshal(w.Body.Bytes(), &dup) != nil || dup.ID != a.ID || dup.Created || before != embeds.Load() {
			t.Fatal("duplicate", w.Body.String())
		}
		upload("/v1/ingest", tc.data, false, 200, "another.jpg")
		if embeds.Load() != before {
			t.Fatal("duplicate recomputed embedding")
		}
		path := fmt.Sprintf("/v1/content/%d?namespace=media", a.ID)
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 200 || w.Header().Get("Content-Type") != tc.kind || w.Body.Len() == 0 {
			t.Fatal("get content", w.Code)
		}
		w = upload("/v1/search", tc.data, true, 200, "query")
		var res struct{ Results []result }
		if json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Results) != 1 || res.Results[0].ID != a.ID || res.Results[0].ContentType != tc.kind || res.Results[0].Text != "" || res.Results[0].Filename != "renamed.jpg" {
			t.Fatal(w.Body.String())
		}
		w = upload("/v1/search", tc.data, true, 200, "query", tc.kind)
		if json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Results) != 1 || res.Results[0].ID != a.ID {
			t.Fatal(w.Body.String())
		}
		w = upload("/v1/search", tc.data, true, 200, "query", "text/*")
		if json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Results) != 0 {
			t.Fatal(w.Body.String())
		}
		before = embeds.Load()
		upload("/v1/search", tc.data, true, 400, "query", "*/bad")
		if embeds.Load() != before {
			t.Fatal("invalid filter called Ollama")
		}
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("POST", "/v1/remove", bytes.NewBufferString(fmt.Sprintf(`{"namespace":"media","id":%d}`, a.ID))))
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatal("expected 404")
		}
	}
	upload("/v1/ingest", []byte("not media"), false, 422, "invalid")
	upload("/v1/search", []byte("not media"), true, 422, "invalid")
}

func TestMediaPassthrough(t *testing.T) {
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	ctx := context.Background()
	for _, tc := range []struct {
		name, mime, kind string
		args             []string
	}{
		{"image.avif", "image/avif", "image", []string{"-f", "lavfi", "-i", "color=red:s=32x32", "-frames:v", "1", "-c:v", "libaom-av1", "-still-picture", "1"}},
		{"sound.opus", "audio/ogg", "audio", []string{"-f", "lavfi", "-i", "sine=frequency=440:duration=0.2", "-c:a", "libopus", "-f", "ogg"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			args := append([]string{"-v", "error"}, tc.args...)
			if out, err := exec.Command("ffmpeg", append(args, path)...).CombinedOutput(); err != nil {
				t.Fatalf("fixture: %v %s", err, out)
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			mime, stored, input, err := processMedia(ctx, original, true)
			if err != nil {
				t.Fatal(err)
			}
			if mime != tc.mime || !bytes.Equal(stored, original) {
				t.Fatal("expected byte-identical stored media")
			}
			decoded, err := base64.StdEncoding.DecodeString(input[tc.kind])
			if err != nil {
				t.Fatal(err)
			}
			if tc.kind == "image" && !bytes.HasPrefix(decoded, []byte("\x89PNG")) {
				t.Fatal("expected PNG")
			}
			if tc.kind == "audio" && (len(decoded) < 12 || string(decoded[:4]) != "RIFF" || string(decoded[8:12]) != "WAVE") {
				t.Fatal("expected WAV")
			}
			_, stored, _, err = processMedia(ctx, original, false)
			if err != nil || stored != nil {
				t.Fatalf("search: %v", err)
			}
		})
	}
}
