package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/TupiNUMBooR/semantic-store/logger"
)

const maxMediaBytes = 32 << 20
const maxConvertedBytes = 64 << 20

func readMedia(w http.ResponseWriter, r *http.Request, search bool) (map[string]string, []byte, string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMediaBytes+(64<<10))
	fail := func(err error) (map[string]string, []byte, string, bool) {
		var max *http.MaxBytesError
		if errors.As(err, &max) {
			problem(w, 413, "request too large")
		} else {
			problem(w, 400, "invalid multipart request: "+err.Error())
		}
		return nil, nil, "", false
	}
	reader, err := r.MultipartReader()
	if err != nil {
		return fail(err)
	}
	fields := map[string]string{}
	var data []byte
	var filename string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(err)
		}
		name := part.FormName()
		if name == "file" && part.FileName() != "" && data == nil {
			filename = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, maxMediaBytes+1))
			if len(data) > maxMediaBytes {
				problem(w, 413, "file too large")
				return nil, nil, "", false
			}
		} else if part.FileName() == "" && (name == "namespace" || search && (name == "namespaces" || name == "limit" || name == "content_type")) {
			if _, exists := fields[name]; exists {
				return fail(fmt.Errorf("duplicate field %s", name))
			}
			var b []byte
			b, err = io.ReadAll(io.LimitReader(part, 65537))
			if len(b) > 65536 {
				return fail(fmt.Errorf("field too large"))
			}
			fields[name] = string(b)
		} else {
			return fail(fmt.Errorf("unexpected field %s", name))
		}
		if err != nil {
			return fail(err)
		}
		part.Close()
	}
	if len(data) == 0 {
		return fail(fmt.Errorf("file required"))
	}
	return fields, data, filename, true
}

// Probe actual media, rather than trusting the multipart Content-Type or filename.
func mediaKind(ctx context.Context, path string) (kind string, passthrough bool, err error) {
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file,pipe", "-show_entries", "format=format_name:format_tags=major_brand:stream=codec_type,codec_name:stream_disposition=attached_pic", "-of", "json", path)
	out, err := cmd.Output()
	if err != nil {
		return "", false, fmt.Errorf("ffprobe: %w", err)
	}
	var p struct {
		Format struct {
			Name string `json:"format_name"`
			Tags struct {
				Brand string `json:"major_brand"`
			} `json:"tags"`
		} `json:"format"`
		Streams []struct {
			Type        string `json:"codec_type"`
			Codec       string `json:"codec_name"`
			Disposition struct {
				Attached int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err = json.Unmarshal(out, &p); err != nil {
		return "", false, err
	}
	audio, video := false, false
	for _, s := range p.Streams {
		if s.Type == "audio" {
			audio = true
		}
		if s.Type == "video" && s.Disposition.Attached == 0 {
			video = true
		}
	}
	format := p.Format.Name
	if audio && !video {
		return "audio", format == "ogg" && len(p.Streams) == 1 && p.Streams[0].Codec == "opus", nil
	}
	if video && !audio && (strings.HasSuffix(format, "_pipe") || format == "image2" || format == "gif" || format == "apng" || format == "ico" || p.Format.Tags.Brand == "avif" || p.Format.Tags.Brand == "avis") {
		return "image", p.Format.Tags.Brand == "avif" && len(p.Streams) == 1 && p.Streams[0].Codec == "av1", nil
	}
	return "", false, fmt.Errorf("unsupported media format %s", format)
}

func convert(ctx context.Context, src, dst string, args ...string) ([]byte, error) {
	flags := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-xerror", "-protocol_whitelist", "file,pipe", "-i", src, "-map_metadata", "-1", "-map_chapters", "-1"}
	flags = append(flags, args...)
	flags = append(flags, "-fs", fmt.Sprint(maxConvertedBytes), "-y", dst)
	cmd := exec.CommandContext(ctx, "ffmpeg", flags...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %.1000s", err, out)
	}
	info, err := os.Stat(dst)
	if err != nil {
		return nil, err
	}
	if info.Size() == 0 || info.Size() >= maxConvertedBytes {
		return nil, fmt.Errorf("converted file empty or too large")
	}
	return os.ReadFile(dst)
}

func processMedia(ctx context.Context, filename string, data []byte, store bool) (string, []byte, map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "semantic-media-")
	if err != nil {
		return "", nil, nil, err
	}
	defer os.RemoveAll(dir)
	// The extension is not needed for FFmpeg probing; never use user-controlled paths.
	_ = filename
	source := filepath.Join(dir, "input")
	if err = os.WriteFile(source, data, 0600); err != nil {
		return "", nil, nil, err
	}
	kind, passthrough, err := mediaKind(ctx, source)
	if err != nil {
		return "", nil, nil, err
	}
	var contentType string
	var stored []byte
	var input []byte
	if kind == "image" {
		contentType = "image/avif"
		if store && passthrough {
			stored = data
		} else if store {
			dst := filepath.Join(dir, "stored.avif")
			stored, err = convert(ctx, source, dst, "-map", "0:v:0", "-an", "-frames:v", "1", "-c:v", "libaom-av1", "-still-picture", "1", "-pix_fmt", "yuv420p")
			source = dst
		}
		if err == nil {
			input, err = convert(ctx, source, filepath.Join(dir, "embedding.png"), "-map", "0:v:0", "-an", "-frames:v", "1", "-c:v", "png", "-threads", "1")
		}
	} else {
		contentType = "audio/ogg"
		if store && passthrough {
			stored = data
		} else if store {
			dst := filepath.Join(dir, "stored.opus")
			stored, err = convert(ctx, source, dst, "-map", "0:a:0", "-vn", "-c:a", "libopus", "-f", "ogg")
			source = dst
		}
		if err == nil {
			input, err = convert(ctx, source, filepath.Join(dir, "embedding.wav"), "-map", "0:a:0", "-vn", "-c:a", "pcm_s16le")
		}
	}
	if err != nil {
		return "", nil, nil, err
	}
	return contentType, stored, map[string]string{kind: base64.StdEncoding.EncodeToString(input)}, nil
}

func (a *application) ingestMedia(w http.ResponseWriter, r *http.Request) {
	fields, data, filename, ok := readMedia(w, r, false)
	if !ok {
		return
	}
	ns := namespace(fields["namespace"])
	hash := contentHash("media", data)
	id, err := a.storage.findHash(r.Context(), ns, hash)
	if err != nil {
		logger.Error("media lookup: %v", err)
		problem(w, 500, "storage failed")
		return
	}
	if id != 0 {
		if err = a.storage.fillFilename(r.Context(), ns, id, filename); err != nil {
			logger.Error("media filename: %v", err)
			problem(w, 500, "storage failed")
			return
		}
		reply(w, 200, map[string]any{"id": id, "created": false})
		return
	}
	kind, stored, input, err := processMedia(r.Context(), filename, data, true)
	if err != nil {
		logger.Error("ingest media: %v", err)
		problem(w, 422, "media conversion failed or unsupported format")
		return
	}
	v, err := a.ollama.embed(r.Context(), input)
	if err != nil {
		logger.Error("media embedding: %v", err)
		problem(w, 502, "embedding failed")
		return
	}
	id, created, err := a.storage.ingestContent(r.Context(), ns, kind, stored, hash, v, filename)
	if err != nil {
		logger.Error("media ingest: %v", err)
		problem(w, 500, "storage failed")
		return
	}
	status := 200
	if created {
		status = 201
	}
	reply(w, status, map[string]any{"id": id, "created": created})
}
