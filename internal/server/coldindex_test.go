package server

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// B-0197: questions that arrive together on a cold index build it once and all
// answer 200.
func TestColdIndexQuestionsBuildOnce(t *testing.T) {
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "cold")
	dbPath, err := project.IndexPath("cold")
	if err != nil {
		t.Fatal(err)
	}
	codes := make(chan int, 4)
	// The lock held while they arrive: every one finds the index missing.
	err = gitback.WithLock(gitback.LockPath(repoDir), func() error {
		for i := range 4 {
			go func() {
				req := localRequest(http.MethodGet, "/api/search?q=Feature", nil)
				if i%2 == 0 {
					req = localRequest(http.MethodPost, "/api/ask", strings.NewReader(`{"query":"Feature"}`))
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				codes <- rec.Code
			}()
		}
		time.Sleep(time.Second)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if code := <-codes; code != http.StatusOK {
			t.Errorf("status %d, want 200", code)
		}
	}
	// The file change counter of the SQLite header: one per committed write.
	b, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if n := binary.BigEndian.Uint32(b[24:28]); n != 1 {
		t.Fatalf("index built %d times, want once", n)
	}
}
