package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func directionDecision(t *testing.T, repo, proj, title, body string, components ...string) store.Decision {
	t.Helper()
	d, err := CreateDecision(repo, proj, title, body, nil, []string{"process"}, components, false)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// F-0749 crit. 3: a second active direction is refused, by a creation and by a
// retag, even with force; superseding the first hands its place over.
func TestOneDirectionAtATime(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	first := directionDecision(t, repo, proj, "Where the product goes", "## Decision\n\nNorth.\n", "Direction")
	other := directionDecision(t, repo, proj, "Sell to large companies from March", "", "growth")

	refused := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), first.ID) || !strings.Contains(err.Error(), "cerne decision supersede "+first.ID+" --by") {
			t.Fatalf("err = %v, want a refusal with the supersede command", err)
		}
	}
	_, err := CreateDecision(repo, proj, "A plan for the next year", "", nil, nil, []string{"direction"}, true)
	refused(err)
	_, err = RetagDecision(repo, proj, other.ID, nil, []string{"direction"}, false, true, true)
	refused(err)
	for _, r := range [][2]string{{"growth", "direction"}, {"direction", "goal"}} {
		if _, err := RenameComponent(repo, proj, r[0], r[1], true, false); err == nil || !strings.Contains(err.Error(), "direction of the project") {
			t.Fatalf("rename %v: %v, want a refusal", r, err)
		}
	}
	if _, err := KeepDecision(repo, proj, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := RetagDecision(repo, proj, first.ID, nil, []string{"direction", "agents"}, false, true, true); err != nil {
		t.Fatalf("the direction itself can be retagged: %v", err)
	}

	if _, err := TransitionDecision(repo, proj, first.ID, other.ID, "the market changed"); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadDecision(repo, other.ID)
	if err != nil || strings.Join(got.Components, ",") != "growth,direction" {
		t.Fatalf("components = %v (%v), want the successor to be the direction", got.Components, err)
	}
	block := ProjectBlock(filepath.Dir(repo), repo, proj, false)(10000)
	if !strings.Contains(block, "DRAFT") || !strings.Contains(block, "Its Decision section is empty: cerne show "+other.ID) || strings.Contains(block, "<!--") {
		t.Fatalf("a kept decision with no text that became the direction is a draft with nothing to say:\n%s", block)
	}
	if _, err := RetagDecision(repo, proj, first.ID, nil, []string{"direction"}, false, true, true); err != nil {
		t.Fatalf("a superseded direction is history, not a second one: %v", err)
	}
}

// F-0749 crit. 1, 2, 4, 5, 6: the block with no direction, with a draft, with
// one a person checked and with one that changed after that.
func TestProjectBlock(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	block := func() string { t.Helper(); return ProjectBlock(filepath.Dir(repo), repo, proj, false)(10000) }
	if got := block(); got != "" {
		t.Fatalf("a project with nothing to say got %q", got)
	}
	d1 := directionDecision(t, repo, proj, "Use one database", "## Decision\n\nPostgres.\n")
	d2 := directionDecision(t, repo, proj, "Ship every Friday", "")
	if _, err := RetireDecision(repo, proj, d2.ID, "we ship daily"); err != nil {
		t.Fatal(err)
	}
	for i, when := range [][]string{{domain.TriggerAlways}, {domain.TriggerSubject}} {
		n := store.Note{ID: fmt.Sprintf("N-000%d", i+1), Title: "Rule", Gist: fmt.Sprintf("Do thing %d.", i+1), State: domain.NoteActive, When: when}
		if err := store.SaveNote(repo, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveFeature(repo, store.Feature{ID: "F-0009", Title: "Gone", State: domain.StateRejected}); err != nil {
		t.Fatal(err)
	}
	got := block()
	for _, want := range []string{"- " + d1.ID + " Use one database\n", "- N-0001 Do thing 1.\n",
		"1 rejected feature (cerne feature list --state rejected)", "1 decision no longer in force (cerne decision list --all)"} {
		if !strings.Contains(got, want) {
			t.Errorf("block lacks %q:\n%s", want, got)
		}
	}
	for _, not := range []string{"DIRECTION", "Ship every Friday", "N-0002"} {
		if strings.Contains(got, not) {
			t.Errorf("block has %q:\n%s", not, got)
		}
	}

	dir := directionDecision(t, repo, proj, "Where we go", "## Context\n\nWhy we wrote it.\n\n## Decision\n\nWe go north.\n\n- No cloud.\n\n## Consequences\n\nCold.\n", "direction")
	got = block()
	if !strings.Contains(got, "DIRECTION — "+dir.ID+" Where we go (DRAFT: no person has confirmed it yet)\nWe go north.\n- No cloud.\n") ||
		strings.Contains(got, "Why we wrote it") || strings.Contains(got, "Cold") || strings.Contains(got, "- "+dir.ID) {
		t.Fatalf("draft direction:\n%s", got)
	}

	t.Setenv("CERNE_ACTOR", "agent:x")
	agentKeeps := func() {
		t.Helper()
		if _, err := KeepDecision(repo, proj, dir.ID); err == nil || !strings.Contains(err.Error(), "only a person confirms it") {
			t.Fatalf("an agent confirmed the direction: %v", err)
		}
	}
	agentKeeps()
	t.Setenv("CERNE_ACTOR", "ana")
	if _, err := KeepDecision(repo, proj, dir.ID); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Format(time.DateOnly)
	if got = block(); !strings.Contains(got, "(confirmed by a person on "+today+")") {
		t.Fatalf("confirmed direction:\n%s", got)
	}
	t.Setenv("CERNE_ACTOR", "agent:x")
	agentKeeps()
	if got = block(); !strings.Contains(got, "(confirmed by a person on ") {
		t.Fatalf("an agent's try erased the person's check:\n%s", got)
	}
	if err := os.WriteFile(DecisionDocPath(repo, dir.ID), []byte("## Decision\n\nWe go south.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got = block(); !strings.Contains(got, "(confirmed by a person on "+today+"; the text changed after that)") {
		t.Fatalf("changed direction:\n%s", got)
	}
}

// F-0749 crit. 7: at most 40 lines and 4,000 characters, saying what was left
// out and the command that brings it; the direction is never cut.
func TestProjectBlockLimits(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	now := time.Now().UTC()
	for i := range 60 {
		if err := store.SaveDecision(repo, store.Decision{ID: fmt.Sprintf("D-%04d", i+1), Title: "Decisão número " + strings.Repeat("ã", 40), State: domain.DecisionActive, CreatedAt: now.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
		if err := store.SaveNote(repo, store.Note{ID: fmt.Sprintf("N-%04d", i+1), Title: "Regra", State: domain.NoteActive, When: []string{domain.TriggerAlways}}); err != nil {
			t.Fatal(err)
		}
	}
	size := func(s string) (lines, runes int) { return strings.Count(s, "\n"), utf8.RuneCountInString(s) }
	got := ProjectBlock(filepath.Dir(repo), repo, proj, false)(10000)
	if l, r := size(got); l > 40 || r > 4000 || l < 35 {
		t.Fatalf("%d lines, %d characters:\n%s", l, r, got)
	}
	if !strings.Contains(got, "- D-0060 ") || strings.Contains(got, "- D-0001 ") {
		t.Errorf("a cut list keeps the newest decisions:\n%s", got)
	}
	for _, want := range []string{" more: cerne decision list\n", " more: cerne note list --when always\n", "- N-0001 "} {
		if !strings.Contains(got, want) {
			t.Errorf("block lacks %q:\n%s", want, got)
		}
	}

	if got := ProjectBlock(filepath.Dir(repo), repo, proj, false)(900); utf8.RuneCountInString(got) > 900 || !strings.Contains(got, "- D-0060 ") {
		t.Errorf("the block does not fit the room it was given:\n%s", got)
	}
	commitBackend(t, repo)
	long := strings.TrimSpace(strings.Repeat("Norte e sul. ", 400))
	directionDecision(t, repo, proj, "Rumo longo", "## Decisão\n\n"+long+"\n", "direction")
	got = ProjectBlock(filepath.Dir(repo), repo, proj, false)(10000)
	if !strings.Contains(got, long) || strings.Contains(got, "- D-0060 ") {
		t.Errorf("the direction is whole and the lists give way:\n%.300s", got)
	}
	for _, want := range []string{"60 decisions in force: cerne decision list\n", "60 general rules: cerne note list --when always\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("block lacks %q", want)
		}
	}
}

// B-0190: the head of the direction has no line without a limit: a long title
// is cut in the block, the text of the decision never is.
func TestProjectBlockCutsALongDirectionTitle(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	directionDecision(t, repo, proj, strings.Repeat("ã", 300), "## Decision\n\nNorth.\n", "Direction")
	block := ProjectBlock(filepath.Dir(repo), repo, proj, false)(10000)
	if !strings.Contains(block, " "+strings.Repeat("ã", 99)+"… (") || !strings.Contains(block, "North.") {
		t.Fatalf("the title:\n%s", block)
	}
}
