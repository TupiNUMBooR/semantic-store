package main

import (
	"context"
	"path/filepath"
	"testing"
)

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
		if _, err = s.ingest(ctx, p.ns, p.text, p.v); err != nil {
			t.Fatal(err)
		}
	}
	results, err := s.search(ctx, "default", []float32{1, 0, 0}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 || results[0].Text != "near" || results[1].Text != "near" || results[2].Text != "far" {
		t.Fatalf("unexpected results: %+v", results)
	}
	id := results[0].ID
	if id <= 0 || id == results[1].ID {
		t.Fatal("invalid duplicate IDs")
	}
	n, err := s.remove(ctx, "private", id)
	if err != nil || n != 0 {
		t.Fatalf("namespace removal: %d %v", n, err)
	}
	n, err = s.remove(ctx, "default", id)
	if err != nil || n != 1 {
		t.Fatalf("remove %d: %v", n, err)
	}
	results, err = s.search(ctx, "default", []float32{1, 0, 0}, 5)
	if err != nil || len(results) != 2 || results[0].Text != "near" || results[0].ID == id {
		t.Fatalf("duplicate removal: %+v %v", results, err)
	}
	n, err = s.remove(ctx, "default", id)
	if err != nil || n != 0 {
		t.Fatalf("repeat removal: %d %v", n, err)
	}
	last, err := s.ingest(ctx, "default", "last", []float32{1, 0, 0})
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
	next, err := s.ingest(ctx, "default", "new", []float32{1, 0, 0})
	if err != nil || next <= last {
		t.Fatalf("reused ID: %d %v", next, err)
	}
	results, err = s.search(ctx, "private", []float32{1, 0, 0}, 5)
	if err != nil || len(results) != 1 || results[0].Text != "secret" {
		t.Fatalf("isolation: %+v %v", results, err)
	}
	s.db.Close()
	if other, err := openStore(ctx, path, "different", 3); err == nil {
		other.db.Close()
		t.Fatal("accepted different model")
	}
}
