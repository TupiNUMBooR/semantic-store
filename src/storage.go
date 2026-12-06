// storage.go

package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"sync"

	sqlitevec "github.com/asg017/sqlite-vec-go-bindings/cgo"
	_ "github.com/mattn/go-sqlite3"
)

type store struct {
	db         *sql.DB
	dimensions int
}
type result struct {
	Namespace   string  `json:"namespace"`
	ID          int64   `json:"id"`
	ContentType string  `json:"content_type"`
	Filename    string  `json:"filename,omitempty"`
	Text        string  `json:"text,omitempty"`
	Score       float64 `json:"score"`
}

var registerVec sync.Once

func openStore(ctx context.Context, path, model string, dim int) (*store, error) {
	registerVec.Do(func() { sqlitevec.Auto() })
	db, e := sql.Open("sqlite3", path)
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	fail := func(e error) (*store, error) { db.Close(); return nil, e }
	if _, e = db.ExecContext(ctx, `PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; CREATE TABLE IF NOT EXISTS metadata (id INTEGER PRIMARY KEY CHECK(id=1), model TEXT NOT NULL, dimensions INTEGER NOT NULL);`); e != nil {
		return fail(e)
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return fail(e)
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `INSERT OR IGNORE INTO metadata VALUES (1,?,?)`, model, dim); e != nil {
		tx.Rollback()
		return fail(e)
	}
	var m string
	var d int
	if e = tx.QueryRowContext(ctx, `SELECT model,dimensions FROM metadata WHERE id=1`).Scan(&m, &d); e != nil || m != model || d != dim {
		tx.Rollback()
		return fail(fmt.Errorf("database embedding model or dimensions mismatch: %s/%d", m, d))
	}
	if _, e = tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS chunks (id INTEGER PRIMARY KEY AUTOINCREMENT, namespace TEXT NOT NULL, content_type TEXT NOT NULL, content BLOB NOT NULL, embedding BLOB NOT NULL, content_hash BLOB NOT NULL, filename TEXT); CREATE UNIQUE INDEX IF NOT EXISTS chunks_content_hash ON chunks(namespace,content_hash);`); e != nil {
		tx.Rollback()
		return fail(e)
	}
	if _, e = tx.ExecContext(ctx, `SELECT content_type, content FROM chunks LIMIT 0`); e != nil {
		tx.Rollback()
		return fail(fmt.Errorf("incompatible database schema; use a new SQLITE_FILENAME: %w", e))
	}
	var hasFilename int
	if e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_info('chunks') WHERE name='filename'`).Scan(&hasFilename); e != nil {
		tx.Rollback()
		return fail(e)
	}
	if hasFilename == 0 {
		if _, e = tx.ExecContext(ctx, `ALTER TABLE chunks ADD COLUMN filename TEXT`); e != nil {
			tx.Rollback()
			return fail(e)
		}
	}
	if e = tx.Commit(); e != nil {
		return fail(e)
	}
	return &store{db, dim}, nil
}
func (s *store) vector(v []float32) ([]byte, error) {
	if len(v) != s.dimensions {
		return nil, fmt.Errorf("embedding dimension mismatch")
	}
	b := make([]byte, len(v)*4)
	var norm float64
	for i, x := range v {
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("invalid embedding")
		}
		norm += f * f
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(x))
	}
	if norm == 0 {
		return nil, fmt.Errorf("zero embedding")
	}
	return b, nil
}
func (s *store) find(ctx context.Context, ns, text string) (int64, error) {
	return s.findHash(ctx, ns, contentHash("text", []byte(text)))
}
func contentHash(kind string, data []byte) [32]byte {
	h := sha256.New()
	h.Write([]byte(kind))
	h.Write([]byte{0})
	h.Write(data)
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}
func (s *store) findHash(ctx context.Context, ns string, hash [32]byte) (int64, error) {
	var id int64
	e := s.db.QueryRowContext(ctx, `SELECT id FROM chunks WHERE namespace=? AND content_hash=?`, ns, hash[:]).Scan(&id)
	if e == sql.ErrNoRows {
		return 0, nil
	}
	return id, e
}
func (s *store) ingest(ctx context.Context, ns, text string, v []float32) (int64, bool, error) {
	return s.ingestContent(ctx, ns, "text/plain", []byte(text), contentHash("text", []byte(text)), v, "")
}
func (s *store) ingestContent(ctx context.Context, ns, contentType string, content []byte, hash [32]byte, v []float32, filename string) (int64, bool, error) {
	b, e := s.vector(v)
	if e != nil {
		return 0, false, e
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return 0, false, e
	}
	defer tx.Rollback()
	r, e := tx.ExecContext(ctx, `INSERT INTO chunks(namespace,content_type,content,embedding,content_hash,filename) VALUES(?,?,?,?,?,NULLIF(?,'')) ON CONFLICT(namespace,content_hash) DO NOTHING`, ns, contentType, content, b, hash[:], filename)
	if e != nil {
		return 0, false, e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return 0, false, e
	}
	if n == 0 && filename != "" {
		if _, e = tx.ExecContext(ctx, `UPDATE chunks SET filename=? WHERE namespace=? AND content_hash=? AND filename IS NULL`, filename, ns, hash[:]); e != nil {
			return 0, false, e
		}
	}
	var id int64
	e = tx.QueryRowContext(ctx, `SELECT id FROM chunks WHERE namespace=? AND content_hash=?`, ns, hash[:]).Scan(&id)
	if e != nil {
		return 0, false, e
	}
	if e = tx.Commit(); e != nil {
		return 0, false, e
	}
	return id, n == 1, nil
}
func (s *store) remove(ctx context.Context, ns string, id int64) (int64, error) {
	r, e := s.db.ExecContext(ctx, `DELETE FROM chunks WHERE namespace=? AND id=?`, ns, id)
	if e != nil {
		return 0, e
	}
	return r.RowsAffected()
}
func (s *store) search(ctx context.Context, ns []string, v []float32, limit int, contentType string) ([]result, error) {
	b, e := s.vector(v)
	if e != nil {
		return nil, e
	}
	query := `SELECT id, namespace, content_type, COALESCE(filename,''), CASE WHEN content_type='text/plain' THEN CAST(content AS TEXT) ELSE '' END, 1.0-vec_distance_cosine(embedding,?) AS score FROM chunks`
	args := []any{b}
	if len(ns) > 0 {
		query += ` WHERE namespace IN (` + strings.TrimSuffix(strings.Repeat("?,", len(ns)), ",") + `)`
		for _, name := range ns {
			args = append(args, name)
		}
	}
	if contentType != "" && contentType != "*" {
		if len(ns) > 0 {
			query += ` AND `
		} else {
			query += ` WHERE `
		}
		if strings.HasSuffix(contentType, "/*") {
			prefix := strings.TrimSuffix(contentType, "*")
			query += `substr(content_type,1,length(?)) = ?`
			args = append(args, prefix, prefix)
		} else {
			query += `content_type = ?`
			args = append(args, contentType)
		}
	}
	query += ` ORDER BY score DESC,id ASC LIMIT ?`
	args = append(args, limit)
	rows, e := s.db.QueryContext(ctx, query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []result{}
	for rows.Next() {
		var r result
		if e = rows.Scan(&r.ID, &r.Namespace, &r.ContentType, &r.Filename, &r.Text, &r.Score); e != nil {
			return nil, e
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *store) content(ctx context.Context, ns string, id int64) (string, []byte, error) {
	var kind string
	var data []byte
	e := s.db.QueryRowContext(ctx, `SELECT content_type, content FROM chunks WHERE namespace=? AND id=?`, ns, id).Scan(&kind, &data)
	return kind, data, e
}

func (s *store) fillFilename(ctx context.Context, ns string, id int64, filename string) error {
	if filename == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, `UPDATE chunks SET filename=? WHERE namespace=? AND id=? AND filename IS NULL`, filename, ns, id)
	return err
}
