package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// allocated is how many bytes f allocates: unlike time, the same on any machine.
func allocated(f func()) float64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return float64(after.TotalAlloc - before.TotalAlloc)
}

// B-0189: show of a delivered card reads the event log once, for the amends,
// the writers and the experience together. Decoding the log is what a long one
// costs, so the reads are counted by what they allocate.
func TestShowReadsTheEventLogOnce(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := deliveredWithCriticPass(t, projDir, repoDir, "atribuicaoerrada")
	writeDoc(t, repoDir, id, "result.md", realDoc(id, "## Resultado\n\nParcelas entregues."))
	setState(t, repoDir, id, domain.StateDone)
	commitBackend(t, repoDir)
	show := func() {
		if out := runOK(t, "show", id, "--dir", projDir); !strings.Contains(out, "## experience") {
			t.Fatalf("no experience, so not every read ran:\n%s", out)
		}
	}
	show() // the first one brings the index up to date
	short := allocated(show)

	line, err := domain.Event{EntityID: "F-0999", Type: "feature.created", At: time.Now(), Actor: "human", Payload: map[string]string{"title": strings.Repeat("x", 500)}}.MarshalNDJSON()
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat(strings.TrimSpace(string(line))+"\n", 20_000)
	if err := os.WriteFile(filepath.Join(repoDir, "events", "2020-01.ndjson"), []byte(long), 0o644); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	show()
	one := allocated(func() {
		if _, err := store.ReadEvents(repoDir); err != nil {
			t.Fatal(err)
		}
	})
	if reads := (allocated(show) - short) / one; reads < 0.5 || reads > 1.5 {
		t.Fatalf("show read the event log %.1f times, want 1", reads)
	}
}
