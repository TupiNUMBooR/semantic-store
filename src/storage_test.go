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
		if _, _, err = s.ingest(ctx, p.ns, p.text, p.v); err != nil {
			t.Fatal(err)
		}
	}
	results, err := s.search(ctx, []string{"default"}, []float32{1, 0, 0}, 3)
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
	results, err = s.search(ctx, []string{"default"}, []float32{1, 0, 0}, 5)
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
	results, err = s.search(ctx, []string{"private"}, []float32{1, 0, 0}, 5)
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
