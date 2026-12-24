package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const dreamSess = "sess-dreaming"

// dreamWorkProject is a project with the notes given, run from an agent session.
func dreamWorkProject(t *testing.T, bodies ...string) (projDir, repoDir, cacheDir string) {
	t.Helper()
	projDir, repoDir = dreamNotesProject(t, "delegation", bodies...)
	t.Setenv("CERNE_SESSION", dreamSess)
	return projDir, repoDir, filepath.Dir(repoDir)
}

func dreamRun1(t *testing.T, projDir string, args ...string) string {
	t.Helper()
	out, err := execCerne(t, append(append([]string{"dream"}, args...), "--dir", projDir)...)
	if err != nil {
		t.Fatalf("dream %v: %v\n%s", args, err, out)
	}
	return out
}

func allWorks(t *testing.T, repoDir string) []store.Work {
	t.Helper()
	works, err := store.LoadAllWorks(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	return works
}

// F-0731 crit. 1, 3
func TestDream_ADelegatedPassOpensBindsAndClosesAWork(t *testing.T) {
	projDir, repoDir, _ := dreamWorkProject(t, "Retry backs off.")
	out := dreamRun1(t, projDir, "--notes")
	works := allWorks(t, repoDir)
	if len(works) != 1 || works[0].Title != "Dreaming: revisão das notas" || !strings.Contains(out, works[0].ID+" created (active)") {
		t.Fatalf("works = %+v\n%s", works, out)
	}
	id := works[0].ID
	bindsTo(t, projDir, repoDir, dreamSess, "cerne dream --notes", out, id)

	writeDreamNotesAnswer(t, projDir, "1", "[]")
	out = dreamRun1(t, projDir, "--notes", "--ingest")
	w, err := store.LoadWork(repoDir, id)
	if err != nil || w.State != domain.WorkDone || w.Cost == nil {
		t.Fatalf("work after the collection = %+v, %v; want it done with its cost\n%s", w, err, out)
	}
	p := lastDreamEvent(t, repoDir, "dream.notes_ingested")
	if p["work"] != id || p["pass"] == "" || p["shared"] != "" {
		t.Errorf("payload = %v", p)
	}
}

// F-0731 crit. 3
func TestDream_ThePassOverTheSessionsDoesTheSame(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation") // no git: the sessions are found by the folder
	t.Setenv("CERNE_SESSION", dreamSess)
	out := dreamRun1(t, projDir)
	works := allWorks(t, repoDir)
	if len(works) != 1 || works[0].Title != "Dreaming: passada pelas sessões" {
		t.Fatalf("works = %+v\n%s", works, out)
	}
	bindsTo(t, projDir, repoDir, dreamSess, "cerne dream", out, works[0].ID)
	if o, err := execCerneStdin(t, "[]", "dream", "--ingest", "--from", "-", "--dir", projDir); err != nil {
		t.Fatalf("ingest: %v\n%s", err, o)
	}
	if w, _ := store.LoadWork(repoDir, works[0].ID); w.State != domain.WorkDone {
		t.Errorf("work = %+v, want done", w)
	}
	if p := lastDreamEvent(t, repoDir, "dream.ingested"); p["work"] != works[0].ID {
		t.Errorf("payload = %v", p)
	}
}

// F-0731 crit. 3: an open work that keeps its own cost takes the pass's, and
// stays open.
func TestDream_AnOpenWorkOfTheSessionIsUsedAndNotClosed(t *testing.T) {
	projDir, repoDir, cacheDir := dreamWorkProject(t, "Retry backs off.")
	mustCerne(t, "work", "start", "sweep the backlog", "--dir", projDir)
	id := allWorks(t, repoDir)[0].ID
	if err := app.BindSession(cacheDir, dreamSess, id); err != nil {
		t.Fatal(err)
	}
	dreamRun1(t, projDir, "--notes")
	writeDreamNotesAnswer(t, projDir, "1", "[]")
	dreamRun1(t, projDir, "--notes", "--ingest")
	works := allWorks(t, repoDir)
	if len(works) != 1 || works[0].State != domain.WorkActive {
		t.Fatalf("works = %+v; want the one work, still active", works)
	}
	if p := lastDreamEvent(t, repoDir, "dream.notes_ingested"); p["work"] != id || p["shared"] != "true" {
		t.Errorf("payload = %v", p)
	}
}

// F-0731 crit. 3: a session on a card, or on a work of one card, keeps its
// binding: the pass is counted there.
func TestDream_ASessionOnACardKeepsItsBinding(t *testing.T) {
	for _, viaWork := range []bool{false, true} {
		projDir, repoDir, cacheDir := dreamWorkProject(t, "Retry backs off.")
		card := approvedWithPlan(t, projDir, repoDir)
		bound := card
		if viaWork {
			mustCerne(t, "work", "start", "look at the card", "--ref", card, "--dir", projDir)
			bound = allWorks(t, repoDir)[0].ID
		} else {
			mustCerne(t, "feature", "start", card, "--dir", projDir)
		}
		if err := app.BindSession(cacheDir, dreamSess, bound); err != nil {
			t.Fatal(err)
		}
		before := len(allWorks(t, repoDir))
		out := dreamRun1(t, projDir, "--notes")
		if !strings.Contains(out, "counted on "+bound) {
			t.Errorf("viaWork=%v: the output does not say where the cost goes:\n%s", viaWork, out)
		}
		writeDreamNotesAnswer(t, projDir, "1", "[]")
		dreamRun1(t, projDir, "--notes", "--ingest")
		if n := len(allWorks(t, repoDir)); n != before {
			t.Errorf("viaWork=%v: %d works, want %d", viaWork, n, before)
		}
		if id, _, _ := app.CurrentBinding(cacheDir, repoDir, dreamSess, ""); id != bound {
			t.Errorf("viaWork=%v: binding = %q, want %s", viaWork, id, bound)
		}
		if p := lastDreamEvent(t, repoDir, "dream.notes_ingested"); p["work"] != bound || p["shared"] != "true" {
			t.Errorf("viaWork=%v: payload = %v", viaWork, p)
		}
	}
}

// F-0731 crit. 3, 4: two parts, collected twice, are one pass: one work, closed
// by the collection that concludes it.
func TestDream_APassCollectedTwiceClosesItsWorkOnce(t *testing.T) {
	projDir, repoDir, cacheDir := dreamWorkProject(t, strings.Repeat("a ", 40_000), strings.Repeat("b ", 40_000))
	dreamRun1(t, projDir, "--notes")
	id := allWorks(t, repoDir)[0].ID
	if err := app.BindSession(cacheDir, dreamSess, id); err != nil {
		t.Fatal(err)
	}
	writeDreamNotesAnswer(t, projDir, "1", "[]")
	dreamRun1(t, projDir, "--notes", "--ingest")
	if w, _ := store.LoadWork(repoDir, id); w.State != domain.WorkActive {
		t.Fatalf("work = %+v after one part of two, want active", w)
	}
	first := lastDreamEvent(t, repoDir, "dream.notes_ingested")
	writeDreamNotesAnswer(t, projDir, "2", "[]")
	dreamRun1(t, projDir, "--notes", "--ingest")
	if w, _ := store.LoadWork(repoDir, id); w.State != domain.WorkDone {
		t.Fatalf("work = %+v after both parts, want done", w)
	}
	second := lastDreamEvent(t, repoDir, "dream.notes_ingested")
	if first["pass"] == "" || first["pass"] != second["pass"] || first["work"] != id || second["work"] != id {
		t.Errorf("payloads = %v / %v", first, second)
	}
}

// F-0731 crit. 3: a pass redone before it was collected reuses its work, bound
// or not.
func TestDream_APassRedoneReusesItsWork(t *testing.T) {
	projDir, repoDir, cacheDir := dreamWorkProject(t, "Retry backs off.")
	dreamRun1(t, projDir, "--notes")
	id := allWorks(t, repoDir)[0].ID
	out := dreamRun1(t, projDir, "--notes") // the hook never bound it
	if works := allWorks(t, repoDir); len(works) != 1 || !strings.Contains(out, id+" adopted (active)") {
		t.Fatalf("works = %+v\n%s", works, out)
	}
	bindsTo(t, projDir, repoDir, dreamSess, "cerne dream --notes", out, id)
	dreamRun1(t, projDir, "--notes")
	writeDreamNotesAnswer(t, projDir, "1", "[]")
	dreamRun1(t, projDir, "--notes", "--ingest")
	works := allWorks(t, repoDir)
	if len(works) != 1 || works[0].State != domain.WorkDone {
		t.Fatalf("works = %+v; want one, done", works)
	}
	if _, ok, _ := app.CurrentBinding(cacheDir, repoDir, dreamSess, ""); ok {
		t.Error("the session is still bound to the closed work")
	}
}

// F-0731 crit. 3: a person at a terminal, and a pass with nothing to read, open
// nothing.
func TestDream_NoWorkWithoutAnAgentSessionOrSomethingToRead(t *testing.T) {
	projDir, repoDir := dreamNotesProject(t, "delegation", "Retry backs off.")
	dreamRun1(t, projDir, "--notes")
	if works := allWorks(t, repoDir); len(works) != 0 {
		t.Errorf("a person opened works: %+v", works)
	}
	empty, emptyRepo, _ := dreamWorkProject(t)
	dreamRun1(t, empty, "--notes")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dreamRun1(t, empty)
	if works := allWorks(t, emptyRepo); len(works) != 0 {
		t.Errorf("a pass with nothing to read opened works: %+v", works)
	}
}

// F-0731 crit. 4: the same answer of the sessions collected twice is one pass.
func TestDream_TheSessionsPassHasAnID(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	t.Setenv("CERNE_SESSION", dreamSess)
	dreamRun1(t, projDir)
	var ids []string
	for range 2 {
		if o, err := execCerneStdin(t, "[]", "dream", "--ingest", "--from", "-", "--dir", projDir); err != nil {
			t.Fatalf("ingest: %v\n%s", err, o)
		}
		ids = append(ids, lastDreamEvent(t, repoDir, "dream.ingested")["pass"])
	}
	if ids[0] == "" || ids[0] != ids[1] {
		t.Errorf("pass ids = %q", ids)
	}
}
