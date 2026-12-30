package app

import (
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

func execSQL(t *testing.T, dbPath, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

// cardTables are what the index keeps of the delivered cards, as text.
func cardTables(t *testing.T, dbPath string) string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT id || ' ' || paths || ' ' || lesson || ' ' || precedent FROM delivered
		UNION ALL SELECT id || ' served ' || served || ' words ' || words || ' size ' || size FROM similar_cards
		UNION ALL SELECT 'word ' || word || ' in ' || cards FROM similar_words ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// F-0800 crit. 1: whatever changes a delivered card, the next write leaves in
// the index what a build from zero would, without rebuilding it.
func TestIndexedCardsFollowEveryWrite(t *testing.T) {
	_, repoDir, projDir, _ := remintFixture(t)
	doc := func(id, name, body string) error {
		dir := filepath.Join(repoDir, "content", "features", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, name+".md"), []byte(body), 0o644)
	}
	card := func(id string, st domain.FeatureState, parent string, comps ...string) error {
		return store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Cobrança " + id, State: st, Parent: parent, Components: comps, CreatedAt: ccT0, UpdatedAt: ccT0})
	}
	steps := []struct {
		name   string
		mutate func() error
		want   string // in the tables after it
	}{
		{"delivered", func() error {
			if err := doc("F-0001", "spec", "# x\n\n## Problema\n\nO boleto vence em `a/b.go`.\n"); err != nil {
				return err
			}
			return card("F-0001", domain.StateImplemented, "", "api")
		}, `a/b.go`},
		{"another delivered", func() error {
			if err := doc("F-0002", "spec", "# y\n\n## Problema\n\nO boleto atrasa, ver N-0012.\n"); err != nil {
				return err
			}
			return card("F-0002", domain.StateDone, "", "api")
		}, "F-0002 served N-0012 "},
		{"text", func() error { return doc("F-0001", "plan", "# x\n\nMexe em `c/d.go`.\n") }, `c/d.go`},
		{"components", func() error { return card("F-0001", domain.StateImplemented, "", "web") }, ""},
		{"critic pass", func() error {
			return store.AppendEvent(repoDir, criticEv("ev-new", "F-0001", "1", "1", `["passeunico"]`))
		}, "passeunico"},
		{"note answer", func() error {
			ev := domain.NewEvent("F-0001", eventNoteFeedback, map[string]string{"helped": "N-0044"}, "agent")
			return store.AppendEvent(repoDir, ev)
		}, "F-0001 served N-0044"},
		{"gains a child", func() error { return card("F-0003", domain.StateCandidate, "F-0001", "web") }, ""},
		{"goes back", func() error { return card("F-0002", domain.StateInDevelopment, "", "api") }, "F-0001 "},
	}
	dbPath := project.IndexPathForRepo(repoDir)
	for i, step := range steps {
		if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) { return step.name, step.mutate() }); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		fresh := filepath.Join(t.TempDir(), "index.db")
		if err := index.Rebuild(repoDir, fresh, time.Time{}); err != nil {
			t.Fatal(err)
		}
		got, want := cardTables(t, dbPath), cardTables(t, fresh)
		if got != want {
			t.Errorf("after %q the index holds\n%s\nand a build from zero\n%s", step.name, got, want)
		}
		if !strings.Contains(got, step.want) {
			t.Errorf("after %q the index lacks %q:\n%s", step.name, step.want, got)
		}
		if i == 0 {
			plantSentinel(t, repoDir)
		} else if !indexHas(t, repoDir, "ZZ-0001") {
			t.Fatalf("%q rebuilt the whole index", step.name)
		}
	}
	if strings.Contains(cardTables(t, dbPath), "F-0002 ") {
		t.Error("a card that went back is still delivered in the index")
	}
}

// F-0800 crit. 3, 4, 5: the precedents from the index are the ones the
// documents give, with the notes of the moment; with no index, or one another
// cerne wrote to, the documents answer.
func TestPrecedentsFromTheIndex(t *testing.T) {
	c := newCriticFixture(t)
	precedentDelivered(t, c, true)
	c.card("F-0002", "", []string{"cli", "app"})
	precedentCard(t, c.repo, "F-0003", domain.StateDone, "", 9, "It edits `internal/app/context.go`.", "docs")
	precedentCard(t, c.repo, "F-0004", domain.StateDone, "", 8, "", "cli")
	precedentCard(t, c.repo, "E-0005", domain.StateDone, "", 7, "It edits `internal/app/context.go`.", "cli")
	precedentCard(t, c.repo, "F-0006", domain.StateDone, "E-0005", 6, "", "docs")
	precedentCard(t, c.repo, "F-0009", domain.StateInDevelopment, "", 10, "It edits `internal/app/context.go`.", "cli", "app")
	of := func() string {
		t.Helper()
		precs, err := TaskPrecedents(c.repo, "F-0009")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(precs)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	dbPath := project.IndexPathForRepo(c.repo)
	byDocs := of()
	if _, err := os.Stat(dbPath); err == nil {
		t.Fatal("reading the precedents built an index")
	}
	if n := strings.Count(byDocs, `"why"`); n != 3 || !strings.Contains(byDocs, "A lesson") {
		t.Fatalf("fixture: %d precedents in %s", n, byDocs)
	}
	if err := index.Rebuild(c.repo, dbPath, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got := of(); got != byDocs {
		t.Errorf("from the index\n%s\nfrom the documents\n%s", got, byDocs)
	}

	// Without the documents only the index can answer.
	docs := filepath.Join(c.repo, "content", "features")
	kept := filepath.Join(c.repo, "content", "kept")
	if err := os.Rename(docs, kept); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(docs, "F-0009"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec, err := os.ReadFile(filepath.Join(kept, "F-0009", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docs, "F-0009", "spec.md"), spec, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := of(); got != byDocs {
		t.Errorf("the index did not answer alone:\n%s\nwant\n%s", got, byDocs)
	}

	// The notes are the ones of now, in an index that did not hear of them.
	for _, n := range []store.Note{
		{ID: "N-0001", Title: "A lesson", State: domain.NoteSuperseded, Informs: []string{"F-0001"}},
		{ID: "N-0002", Title: "Um aviso novo", State: domain.NoteActive, Informs: []string{"F-0001"}},
	} {
		if err := store.SaveNote(c.repo, n); err != nil {
			t.Fatal(err)
		}
	}
	if got := of(); strings.Contains(got, "A lesson") || !strings.Contains(got, "Um aviso novo") {
		t.Errorf("the notes of the index, not of now: %s", got)
	}

	// Another cerne wrote to the index since: the documents answer again.
	execSQL(t, dbPath, `INSERT OR REPLACE INTO meta (key, value) VALUES ('indexed_head', 'later')`)
	if got := of(); got == byDocs || slices.Contains([]string{"null", ""}, got) {
		t.Errorf("with the documents gone they cannot give the same: %s", got)
	}
}

// F-0800 crit. 1: a line of the event log that cannot be read leaves no card
// with a lesson; once it is repaired, the next refresh indexes them all again.
func TestRepairedEventLogRebuildsTheIndex(t *testing.T) {
	_, repoDir, projDir, _ := remintFixture(t)
	write := func(name string, mutate func() error) {
		t.Helper()
		if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) { return name, mutate() }); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	write("deliver", func() error {
		setCard(t, repoDir, "F-0001", domain.StateDone, "")
		return store.AppendEvent(repoDir, criticEv("ev-new", "F-0001", "1", "1", `["passeunico"]`))
	})
	logs, err := filepath.Glob(filepath.Join(repoDir, "events", "*.ndjson"))
	if err != nil || len(logs) == 0 {
		t.Fatalf("no event log: %v", err)
	}
	whole, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	write("tear", func() error {
		setCard(t, repoDir, "F-0001", domain.StateImplemented, "")
		return os.WriteFile(logs[0], append(slices.Clone(whole), "{torn\n"...), 0o644)
	})
	dbPath := project.IndexPathForRepo(repoDir)
	if strings.Contains(cardTables(t, dbPath), "passeunico") {
		t.Fatal("fixture: the torn log still gave the critic pass")
	}
	if err := os.WriteFile(logs[0], whole, 0o644); err != nil { // a person repairs it with git
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", repoDir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qam", "repair").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	CatchUpIndex(repoDir)
	if got := cardTables(t, dbPath); !strings.Contains(got, "passeunico") {
		t.Errorf("after the repair the index lacks the critic pass:\n%s", got)
	}
}
