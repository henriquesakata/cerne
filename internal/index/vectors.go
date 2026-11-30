package index

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// EmbedFunc turns texts into vectors, one per text (the ask layer adapts the
// llm.Embedder to it, so index never imports llm).
type EmbedFunc func(ctx context.Context, texts []string) ([][]float32, error)

const embedBatch = 32

const createVectorsSQL = `CREATE TABLE IF NOT EXISTS vectors (
	key TEXT PRIMARY KEY, model TEXT NOT NULL, dim INTEGER NOT NULL, vec BLOB NOT NULL)`

// vectorKey is the cache key of a unit: its text under a model.
func vectorKey(model, text string) string {
	sum := sha256.Sum256([]byte(model + "\x00" + text))
	return hex.EncodeToString(sum[:])
}

func openVectors(vecPath string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(vecPath), 0o755); err != nil {
		return nil, err
	}
	db, err := openDB(vecPath) // busy_timeout + _txlock=immediate (N-0063)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(createVectorsSQL); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// unitTexts reads every passage text of the index at dbPath.
func unitTexts(dbPath string) (texts []string, err error) {
	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT body FROM passages`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		texts = append(texts, s)
	}
	return texts, rows.Err()
}

// EnsureVectors embeds, into the cache at vecPath, the passages of the index at
// dbPath that have no vector for model yet, in batches of at most 32 until the
// budget runs out (0 = no limit); the budget never cancels a batch in flight.
// done is how many passages have a vector afterwards, missing how many still
// lack one; a spent budget is not an error.
func EnsureVectors(ctx context.Context, dbPath, vecPath, model string, embed EmbedFunc, budget time.Duration) (done, missing int, err error) {
	if budget <= 0 {
		return fillVectors(ctx, dbPath, vecPath, model, embed, embedBatch, time.Now,
			func(int, time.Duration, time.Duration) int { return embedBatch }, nil)
	}
	// The budget only decides whether to START a batch: one already sent is
	// bounded by the embedder's own timeout, so a slow machine still stores
	// something on every call. The first batch is one unit; each next one is
	// sized to fit what is left at the speed of the last one.
	return fillVectors(ctx, dbPath, vecPath, model, embed, 1, time.Now, func(n int, took, elapsed time.Duration) int {
		left := budget - elapsed
		perUnit := took / time.Duration(n)
		switch {
		case left <= 0:
			return 0 // spent: start nothing more
		case perUnit <= 0:
			return embedBatch
		default:
			return max(1, min(embedBatch, int(left/perUnit)))
		}
	}, nil)
}

// WarmVectors embeds every passage EnsureVectors would, in one pass with no
// budget (F-0538): the first batch is one unit, to measure; each next one is
// sized to last about target at the speed measured over the whole pass, or
// at the last batch's speed when that is slower (a load spike shrinks the next
// batch at once instead of after the mean catches up), at most 32 units
// (target <= 0: always 32). now is the clock the speed is measured with (nil:
// time.Now). progress, when set, is called after every stored batch; an error
// it returns stops the pass and is returned.
func WarmVectors(ctx context.Context, dbPath, vecPath, model string, embed EmbedFunc, target time.Duration, now func() time.Time, progress func(done, missing int) error) (done, missing int, err error) {
	if now == nil {
		now = time.Now
	}
	units, spent := 0, time.Duration(0)
	return fillVectors(ctx, dbPath, vecPath, model, embed, 1, now, func(n int, took, _ time.Duration) int {
		units, spent = units+n, spent+took
		perUnit := max(spent/time.Duration(units), took/time.Duration(n))
		if target <= 0 || perUnit <= 0 {
			return embedBatch
		}
		return max(1, min(embedBatch, int(target/perUnit)))
	}, progress)
}

// fillVectors is the loop of EnsureVectors and WarmVectors: it embeds the
// passages without a vector for model, first in a batch of first units, then
// in batches of next(size, took, elapsed) units — size and took of the batch
// just stored, elapsed since the loop began, both read on now; 0 stops. A cancelled ctx stops it
// with no error: what was stored stays. done and missing count passages by the
// vectors actually stored, so an embedder answering empty vectors makes no
// progress.
func fillVectors(ctx context.Context, dbPath, vecPath, model string, embed EmbedFunc, first int, now func() time.Time,
	next func(n int, took, elapsed time.Duration) int, progress func(done, missing int) error) (done, missing int, err error) {
	texts, err := unitTexts(dbPath)
	if err != nil {
		return 0, 0, err
	}
	vdb, err := openVectors(vecPath)
	if err != nil {
		return 0, 0, err
	}
	defer vdb.Close()
	have := map[string]bool{}
	rows, err := vdb.Query(`SELECT key FROM vectors WHERE model = ?`, model)
	if err != nil {
		return 0, 0, err
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return 0, 0, err
		}
		have[k] = true
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	rows.Close()

	// Units sharing a text share a vector, so count by unit, not by key.
	unitsOf := map[string]int{}
	var todo []string
	for _, s := range texts {
		k := vectorKey(model, s)
		if have[k] {
			continue
		}
		if unitsOf[k] == 0 {
			todo = append(todo, s)
		}
		unitsOf[k]++
		missing++
	}
	total := len(texts)
	start := now()
	for size := first; len(todo) > 0 && size > 0 && ctx.Err() == nil; {
		batch := todo[:min(size, len(todo))]
		t0 := now()
		vecs, err := embed(ctx, batch)
		if err != nil {
			if ctx.Err() != nil {
				break // the caller gave up: progress, not failure
			}
			return total - missing, missing, err
		}
		if len(vecs) != len(batch) {
			return total - missing, missing, fmt.Errorf("embedder returned %d vectors for %d texts", len(vecs), len(batch))
		}
		if err := storeVectors(vdb, model, batch, vecs); err != nil {
			return total - missing, missing, err
		}
		took := now().Sub(t0)
		for i, s := range batch {
			if len(vecs[i]) > 0 {
				missing -= unitsOf[vectorKey(model, s)]
			}
		}
		todo = todo[len(batch):]
		if progress != nil {
			if err := progress(total-missing, missing); err != nil {
				return total - missing, missing, err
			}
		}
		size = next(len(batch), took, now().Sub(start))
	}
	return total - missing, missing, nil
}

func storeVectors(db *sql.DB, model string, texts []string, vecs [][]float32) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, s := range texts {
		if len(vecs[i]) == 0 {
			continue // never cache an empty vector as present
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO vectors (key, model, dim, vec) VALUES (?, ?, ?, ?)`,
			vectorKey(model, s), model, len(vecs[i]), encodeVec(vecs[i])); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func encodeVec(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}

func decodeVec(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

// VectorHit is a passage near a query vector.
type VectorHit struct {
	EntityID string
	Text     string
	Pos      int
	Score    float64 // cosine similarity
}

// Nearest returns the n passages closest by cosine to q among those with a
// vector for model — brute force in Go, no SQLite extension. Passages without
// a vector are skipped; a missing vectors file yields no hits.
func Nearest(dbPath, vecPath, model string, q []float32, n int) ([]VectorHit, error) {
	if _, err := os.Stat(vecPath); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	vdb, err := openVectors(vecPath)
	if err != nil {
		return nil, err
	}
	defer vdb.Close()
	vecs := map[string][]float32{}
	rows, err := vdb.Query(`SELECT key, vec FROM vectors WHERE model = ? AND dim = ?`, model, len(q))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var b []byte
		if err := rows.Scan(&k, &b); err != nil {
			rows.Close()
			return nil, err
		}
		vecs[k] = decodeVec(b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	db, err := openDB(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	prows, err := db.Query(`SELECT entity_id, CAST(pos AS INTEGER), body FROM passages`)
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	qn := norm(q)
	var hits []VectorHit
	for prows.Next() {
		var h VectorHit
		if err := prows.Scan(&h.EntityID, &h.Pos, &h.Text); err != nil {
			return nil, err
		}
		v, ok := vecs[vectorKey(model, h.Text)]
		if !ok {
			continue
		}
		if d := norm(v) * qn; d > 0 {
			h.Score = dot(v, q) / d
			hits = append(hits, h)
		}
	}
	if err := prows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if len(hits) > n {
		hits = hits[:n]
	}
	return hits, nil
}

func dot(a, b []float32) float64 {
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func norm(a []float32) float64 { return math.Sqrt(dot(a, a)) }
