package cli

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// onListRead has f told the kind ("works") of each list read from disk.
func onListRead(t *testing.T, f func(kind string)) {
	t.Helper()
	var mu sync.Mutex // the cost is read aside
	t.Cleanup(func() { store.ListRead = nil })
	store.ListRead = func(dir string) {
		mu.Lock()
		defer mu.Unlock()
		f(filepath.Base(dir))
	}
}

// F-0826 crit. 1: a close reads each list once between two changes of it. Here
// the works change three times after their first read: the lock with its reset,
// the work it closes, and the lock that updates the index. The cards too: that
// lock, the card saved, and the index. The notes are read for the index alone.
func TestCompleteReadsAListOnceBetweenItsChanges(t *testing.T) {
	projDir, _, repoDir, args := completeFixture(t, true)
	costSessions(t, repoDir)
	execCerneOK(t, "work", "start", "picks the card up", "--ref", "F-0001", "--dir", projDir)
	costBind(t, filepath.Dir(repoDir), "sess-1", "W-0001", "2026-11-01T10:00:00Z")
	reads := map[string]int{}
	onListRead(t, func(kind string) { reads[kind]++ })
	if err := Execute(Root(), args); err != nil {
		t.Fatal(err)
	}
	store.ListRead = nil
	if w, err := store.LoadWork(repoDir, "W-0001"); err != nil || w.State != domain.WorkDone {
		t.Fatalf("the close did not close its work: %+v, %v", w, err)
	}
	if want := map[string]int{"features": 4, "works": 4, "notes": 1, "handoffs": 1, "pendings": 1}; !maps.Equal(reads, want) {
		t.Errorf("read %v, want %v", reads, want)
	}
}

// commitAside writes entity at entities/<kind>/<id>.json of the clone, commits
// and sends it, as another process does: nothing in this one is told.
func commitAside(t *testing.T, repoDir, kind, id string, entity any) {
	t.Helper()
	before := gitback.LockCount()
	body, err := json.Marshal(entity)
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join("entities", kind, id+".json")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repoDir, rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, rel), body, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", rel}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "aside"}, {"push", "-q", "origin", "HEAD"}} {
		if out, err := exec.Command("git", append([]string{"-C", repoDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if gitback.LockCount() != before {
		t.Fatal("the change aside was counted as this process's own")
	}
}

// F-0826 crit. 3: a card, a work or a note another process wrote after the close
// first read that list, and before it took the lock, counts in what it does.
func TestCompleteCountsWhatArrivesBeforeTheLock(t *testing.T) {
	now := time.Now().UTC()
	const closed = "F-0001: in_development → implemented"
	for kind, tc := range map[string]struct {
		id     string
		entity any
		alone  string // what the close says without it
		with   string
	}{
		"works": {"W-0100", store.Work{ID: "W-0100", Title: "theirs", State: domain.WorkActive, Actor: "someone@else", Refs: []string{"F-0001"}, CreatedAt: now, UpdatedAt: now},
			closed, "another session is already working on this feature"},
		// the child the criterion cites proves it, and makes the card an epic
		"features": {"F-0009", store.Feature{ID: "F-0009", Title: "child", State: domain.StateDone, Parent: "F-0001", CreatedAt: now, UpdatedAt: now},
			"critério 1 of F-0001 has no test", closed},
		"notes": {"N-0001", store.Note{ID: "N-0001", Title: "Renamed aside", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now},
			"N-0001  Title of N-0001", "N-0001  Renamed aside"},
	} {
		for _, arrives := range []bool{false, true} {
			t.Run(fmt.Sprint(kind, " ", arrives), func(t *testing.T) {
				projDir, _, repoDir := setupProject(t)
				ids := completeCard(t, repoDir, "F-0001", 1)
				if kind == "features" {
					writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "## Objetivo e critérios de aceitação\n\n1. O card DEVE fechar, [[F-0009]].\n"))
					writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", "O critério 1 fica com o filho."))
					if err := store.AppendEvent(repoDir, domain.NewEvent("F-0001", "feature.started", nil, "")); err != nil {
						t.Fatal(err) // the criteria are charged from the start on
					}
					commitBackend(t, repoDir)
					mustWrite(t, filepath.Join(projDir, "a_test.go"), "package a\n")
				}
				execCerneOK(t, "pull", "--dir", projDir)
				costSessions(t, repoDir)
				shownOn(t, repoDir, "s1", "F-0001", ids...)
				costBind(t, filepath.Dir(repoDir), "s1", "W-0001", "2026-11-01T10:00:00Z") // the works are read before the lock too
				asked := false
				onListRead(t, func(read string) {
					if read == kind && !asked {
						if asked = true; arrives {
							commitAside(t, repoDir, kind, tc.id, tc.entity)
						}
					}
				})
				root := Root()
				var out strings.Builder
				root.SetOut(&out)
				root.SetErr(&out)
				err := Execute(root, []string{"feature", "complete", "F-0001", "--dir", projDir})
				want := tc.alone
				if arrives {
					want = tc.with
				}
				if got := out.String() + fmt.Sprint(err); !asked || !strings.Contains(got, want) {
					t.Errorf("read %v; it does not say %q:\n%s", asked, want, got)
				}
			})
		}
	}
}
