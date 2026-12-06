// storage_test.go

package main

import (
	"context"
	"math"
	"path/filepath"
	"testing"
)

func TestStorageRejectsInvalidEmbeddings(t *testing.T) {
	ctx := context.Background()
	s, err := openStore(ctx, filepath.Join(t.TempDir(), "vectors.sqlite"), "test", 3)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()

	for _, tc := range []struct {
		name, message string
		vector        []float32
	}{
		{"wrong dimensions", "embedding dimension mismatch", []float32{1, 0}},
		{"zero", "zero embedding", []float32{0, 0, 0}},
		{"NaN", "invalid embedding", []float32{1, float32(math.NaN()), 0}},
		{"infinite", "invalid embedding", []float32{1, 0, float32(math.Inf(1))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, created, err := s.ingest(ctx, "default", tc.name, tc.vector)
			if id != 0 || created || err == nil || err.Error() != tc.message {
				t.Fatalf("ingest: expected %q, got id=%d, created=%v, err=%v", tc.message, id, created, err)
			}
			id, err = s.find(ctx, "default", tc.name)
			if id != 0 || err != nil {
				t.Fatalf("invalid embedding left a record: id=%d, err=%v", id, err)
			}
			results, err := s.search(ctx, []string{"default"}, tc.vector, 5, "")
			if results != nil || err == nil || err.Error() != tc.message {
				t.Fatalf("search: expected %q, got results=%+v, err=%v", tc.message, results, err)
			}
		})
	}
}

func TestStorage(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.sqlite")
	s, err := openStore(ctx, path, "test", 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		ns, text string
		v        []float32
	}{{"default", "near", []float32{1, 0, 0}}, {"default", "far", []float32{0, 1, 0}}, {"private", "secret", []float32{1, 0, 0}}, {"default", "near", []float32{1, 0, 0}}} {
		if _, _, err = s.ingest(ctx, p.ns, p.text, p.v); err != nil {
			t.Fatal(err)
		}
	}
	results, err := s.search(ctx, []string{"default"}, []float32{1, 0, 0}, 3, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Text != "near" || results[1].Text != "far" {
		t.Fatalf("unexpected results: %+v", results)
	}
	id := results[0].ID
	if id <= 0 || id == results[1].ID {
		t.Fatal("invalid IDs")
	}
	n, err := s.remove(ctx, "private", id)
	if err != nil || n != 0 {
		t.Fatalf("namespace removal: %d %v", n, err)
	}
	n, err = s.remove(ctx, "default", id)
	if err != nil || n != 1 {
		t.Fatalf("remove %d: %v", n, err)
	}
	results, err = s.search(ctx, []string{"default"}, []float32{1, 0, 0}, 5, "")
	if err != nil || len(results) != 1 || results[0].Text != "far" {
		t.Fatalf("removal: %+v %v", results, err)
	}
	n, err = s.remove(ctx, "default", id)
	if err != nil || n != 0 {
		t.Fatalf("repeat removal: %d %v", n, err)
	}
	last, _, err := s.ingest(ctx, "default", "last", []float32{1, 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	if n, err = s.remove(ctx, "default", last); err != nil || n != 1 {
		t.Fatalf("remove last: %d %v", n, err)
	}
	s.db.Close()
	s, err = openStore(ctx, path, "test", 3)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	next, _, err := s.ingest(ctx, "default", "new", []float32{1, 0, 0})
	if err != nil || next <= last {
		t.Fatalf("reused ID: %d %v", next, err)
	}
	results, err = s.search(ctx, []string{"private"}, []float32{1, 0, 0}, 5, "")
	if err != nil || len(results) != 1 || results[0].Text != "secret" {
		t.Fatalf("isolation: %+v %v", results, err)
	}
	s.db.Close()
	if other, err := openStore(ctx, path, "different", 3); err == nil {
		other.db.Close()
		t.Fatal("accepted different model")
	}
}

func TestConcurrentDeduplication(t *testing.T) {
	ctx := context.Background()
	s, err := openStore(ctx, filepath.Join(t.TempDir(), "dedup.sqlite"), "test", 3)
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	type outcome struct {
		id      int64
		created bool
		err     error
	}
	outcomes := make(chan outcome, 12)
	for i := 0; i < cap(outcomes); i++ {
		go func() {
			id, created, err := s.ingest(ctx, "default", "same", []float32{1, 0, 0})
			outcomes <- outcome{id, created, err}
		}()
	}
	var id int64
	count := 0
	for i := 0; i < cap(outcomes); i++ {
		o := <-outcomes
		if o.err != nil || o.id <= 0 {
			t.Errorf("ingest: %+v", o)
			continue
		}
		if id == 0 {
			id = o.id
		}
		if id != o.id {
			t.Errorf("different IDs: %d and %d", id, o.id)
		}
		if o.created {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("created %d records", count)
	}
	other, created, err := s.ingest(ctx, "private", "same", []float32{1, 0, 0})
	if err != nil || !created || other == id {
		t.Fatalf("namespace: %d %v %v", other, created, err)
	}
}

func TestFilenameMigration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "old.sqlite")
	s, err := openStore(ctx, path, "test", 3)
	if err != nil {
		t.Fatal(err)
	}
	hash := contentHash("media", []byte("original"))
	id, _, err := s.ingestContent(ctx, "media", "image/avif", []byte("stored"), hash, []float32{1, 0, 0}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`ALTER TABLE chunks DROP COLUMN filename`); err != nil {
		t.Fatal(err)
	}
	s.db.Close()
	for i := 0; i < 2; i++ {
		s, err = openStore(ctx, path, "test", 3)
		if err != nil {
			t.Fatal(err)
		}
		found, err := s.findHash(ctx, "media", hash)
		if err != nil || found != id {
			t.Fatalf("lost ID: %d %v", found, err)
		}
		if err = s.fillFilename(ctx, "media", id, "original.png"); err != nil {
			t.Fatal(err)
		}
		if err = s.fillFilename(ctx, "media", id, "other.png"); err != nil {
			t.Fatal(err)
		}
		results, err := s.search(ctx, []string{"media"}, []float32{1, 0, 0}, 5, "")
		if err != nil || len(results) != 1 || results[0].Filename != "original.png" || results[0].ID != id || results[0].Score != 1 {
			t.Fatalf("migration: %+v %v", results, err)
		}
		_, data, err := s.content(ctx, "media", id)
		if err != nil || string(data) != "stored" {
			t.Fatalf("content: %s %v", data, err)
		}
		s.db.Close()
	}
}
