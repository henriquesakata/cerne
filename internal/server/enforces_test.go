package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0754 crit. 10, 11 and 23: the detail of a note carries its checks and how
// each stands; a decision carries the file alone; without a mark, neither has it.
func TestEntityDetailEnforcedBy(t *testing.T) {
	repoDir, projDir := newBackend(t)
	now := time.Now().UTC()
	for _, err := range []error{
		store.SaveNote(repoDir, store.Note{ID: "N-0001", Title: "n", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}),
		store.SaveNote(repoDir, store.Note{ID: "N-0002", Title: "m", State: domain.NoteActive, CreatedAt: now, UpdatedAt: now}),
		store.SaveDecision(repoDir, store.Decision{ID: "D-0001", Title: "d", State: domain.DecisionActive, CreatedAt: now, UpdatedAt: now}),
		store.SaveRuleCheck(repoDir, "N-0001", store.RuleCheck{File: "check.sh", Caught: true, MarkAuthor: store.MarkAuthorUnknown, Model: "m-1", At: now,
			Attempts: []store.RuleAttempt{{Tried: "a", Command: "sh check.sh", Output: "o", Caught: true}, {Tried: "b", Command: "c", Bypass: "ignore.toml"}, {Tried: "d", Command: "e", Rare: "why"}}}),
		os.WriteFile(filepath.Join(projDir, "check.sh"), []byte("# "+lint.EnforceMarkWord+" N-0001, D-0001 (ci)\n"), 0o644),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "check.sh"}} {
		if out, err := exec.Command("git", append([]string{"-C", projDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	get := func(path string) []app.Enforcement {
		t.Helper()
		var got struct {
			EnforcedBy []app.Enforcement `json:"enforced_by"`
		}
		if rec := doJSON(t, New(repoDir, projDir, ""), http.MethodGet, path, "", &got); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", path, rec.Code)
		}
		return got.EnforcedBy
	}
	on := get("/api/notes/N-0001")
	if len(on) != 1 || on[0].File != "check.sh" || on[0].Line != 1 || !on[0].CI || on[0].State != app.EnforceChanged ||
		on[0].Check == nil || on[0].Check.Model != "m-1" || on[0].Check.MarkAuthor != store.MarkAuthorUnknown || len(on[0].Check.Attempts) != 3 || on[0].Check.Attempts[2].Rare != "why" || /* F-0759 crit. 8 */ on[0].Check.Attempts[1].Bypass != "ignore.toml" { // F-0757 crit. 7
		t.Errorf("note: %+v", on)
	}
	if on := get("/api/decisions/D-0001"); len(on) != 1 || on[0].File != "check.sh" || on[0].State != "" || on[0].Check != nil {
		t.Errorf("decision: %+v", on)
	}
	if on := get("/api/notes/N-0002"); len(on) != 0 {
		t.Errorf("no mark: %+v", on)
	}
}
