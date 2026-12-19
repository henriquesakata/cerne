package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/forge"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// heldCard builds a project whose in-development card id is held by W-0001,
// bound to another session ("fedd3bd2-…") whose last signal is two days old.
// This session is "mine0000-…". It returns the project dir and backend clone.
func heldCard(t *testing.T, id string) (projDir, repoDir string) {
	t.Helper()
	return heldCardIn(t, id, domain.StateInDevelopment)
}

// heldCardIn is heldCard with the card in the given state.
func heldCardIn(t *testing.T, id string, state domain.FeatureState) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	t.Setenv("USER", "u")
	t.Setenv("CERNE_SESSION", "mine0000-aaaa")
	putFeature(t, repoDir, id, state)
	now := time.Now().UTC()
	w := store.Work{ID: "W-0001", Title: "Passada pelas transcrições", State: domain.WorkActive,
		Actor: "agent:m-9994a981", Refs: []string{id}, CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now}
	if err := store.SaveWork(repoDir, w); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed held card"); err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Dir(repoDir)
	if err := app.BindSession(cacheDir, "fedd3bd2-0000", "W-0001"); err != nil {
		t.Fatal(err)
	}
	at := now.Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(cacheDir, "sessions", "fedd3bd2-0000"), at, at); err != nil {
		t.Fatal(err)
	}
	return projDir, repoDir
}

// F-0650 crit. 4: work start --ref on a card another session holds registers
// the work and warns on stderr who holds it, the last signal and to confirm.
func TestWorkStartRefWarnsWhenAnotherSessionHoldsTheCard(t *testing.T) {
	projDir, repoDir := heldCard(t, "F-0001")
	stdout, stderr, err := execCerneSplit(t, "work", "start", "Retomar o fechamento", "--ref", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("work start: %v\n%s%s", err, stdout, stderr)
	}
	if _, err := store.LoadWork(repoDir, "W-0002"); err != nil {
		t.Fatalf("the work must be registered: %v", err)
	}
	for _, want := range []string{"F-0001", "W-0001", "session: fedd3bd2 signal 2d ago", "confirm with whoever holds it before going on"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr missing %q:\n%s", want, stderr)
		}
	}
	if _, stderr, _ := execCerneSplit(t, "work", "start", "Outra coisa sem ref", "--dir", projDir); strings.Contains(stderr, "confirm with") {
		t.Fatalf("no ref, yet warned:\n%s", stderr)
	}
}

const heldBy = "held by W-0001  actor: agent:m-9994a981  age: 2d  session: fedd3bd2 signal 2d ago"

// F-0650 crit. 1: next puts the holder under an IN PROGRESS card another
// session holds.
func TestNextShowsWhoHoldsAnInProgressCard(t *testing.T) {
	projDir, _ := heldCard(t, "F-0001")
	out := mustCerne(t, "next", "--dir", projDir)
	if !strings.Contains(out, "    "+heldBy) {
		t.Fatalf("next lacks the holder line %q:\n%s", heldBy, out)
	}
}

// F-0650 crit. 2: a card held only by this session or its subagent keeps the
// line it had.
func TestNextKeepsTheLineWhenTheCardIsMine(t *testing.T) {
	projDir, repoDir := heldCard(t, "F-0001")
	cacheDir := filepath.Dir(repoDir)
	// W-0001 is now this session's too (and a subagent's): nobody else holds it.
	if err := app.BindSession(cacheDir, "mine0000-aaaa", "W-0001"); err != nil {
		t.Fatal(err)
	}
	if err := app.BindSessionAgent(cacheDir, "mine0000-aaaa", "dev", "claude", "W-0001"); err != nil {
		t.Fatal(err)
	}
	out := mustCerne(t, "next", "--dir", projDir)
	if !strings.Contains(out, "IN PROGRESS (1)") || strings.Contains(out, "held by") {
		t.Fatalf("next must show the card without a holder:\n%s", out)
	}
	if strings.Contains(mustCerne(t, "show", "F-0001", "--dir", projDir), "held by") {
		t.Fatal("show names a holder of my own card")
	}
}

// F-0650 crit. 3: show prints the holder in the header of an in-development card.
func TestShowShowsWhoHoldsAnInDevelopmentCard(t *testing.T) {
	projDir, _ := heldCard(t, "F-0001")
	out := mustCerne(t, "show", "F-0001", "--dir", projDir)
	if !strings.Contains(out, heldBy+"\n") {
		t.Fatalf("show lacks the holder line %q:\n%s", heldBy, out)
	}
}

// F-0650 crit. 6: next --json and show --json carry the same data in
// "holders".
func TestHoldersInJSON(t *testing.T) {
	projDir, _ := heldCard(t, "F-0001")
	want := app.Holder{Work: "W-0001", Actor: "agent:m-9994a981", Age: "2d", Session: "fedd3bd2", Signal: "2d"}

	var next struct {
		Groups []struct {
			Features []struct {
				ID      string       `json:"id"`
				Holders []app.Holder `json:"holders"`
			} `json:"features"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(mustCerne(t, "next", "--json", "--dir", projDir)), &next); err != nil {
		t.Fatal(err)
	}
	if got := next.Groups[0].Features[0].Holders; len(got) != 1 || got[0] != want {
		t.Fatalf("next --json holders = %+v, want [%+v]", got, want)
	}
	var show struct {
		Holders []app.Holder `json:"holders"`
	}
	if err := json.Unmarshal([]byte(mustCerne(t, "show", "F-0001", "--json", "--dir", projDir)), &show); err != nil {
		t.Fatal(err)
	}
	if len(show.Holders) != 1 || show.Holders[0] != want {
		t.Fatalf("show --json holders = %+v, want [%+v]", show.Holders, want)
	}
}

// F-0650 crit. 7: a card still in development whose PR the forge lists as
// merged (head branch cites the id as a whole word, any case) says so in next
// and in --json; a branch that only contains the digits does not count, and a
// forge that fails leaves the card alone with one stderr note.
func TestNextFlagsMergedPROnACardInDevelopment(t *testing.T) {
	f := &cliFakeForge{merged: []forge.MergedPR{
		{N: 7, URL: "https://github.com/o/r/pull/7", Branch: "feat/F-0001-card-holder"},
		{N: 8, URL: "https://github.com/o/r/pull/8", Branch: "feat/f-00020-other"},
	}}
	projDir, repoDir := forgeProject(t, "github", f)
	putFeature(t, repoDir, "F-0001", domain.StateInDevelopment)
	putFeature(t, repoDir, "F-0002", domain.StateInDevelopment)
	if _, err := gitback.CommitAndPush(repoDir, "seed cards"); err != nil {
		t.Fatal(err)
	}

	out := mustCerne(t, "next", "--dir", projDir)
	want := "    merged PR: complete and accept are missing (https://github.com/o/r/pull/7)"
	if strings.Count(out, "merged PR:") != 1 || !strings.Contains(out, want) {
		t.Fatalf("next must flag only F-0001, with %q:\n%s", want, out)
	}
	var j struct {
		Groups []struct {
			Features []struct {
				ID       string `json:"id"`
				MergedPR string `json:"merged_pr"`
			} `json:"features"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(mustCerne(t, "next", "--json", "--dir", projDir)), &j); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, ft := range j.Groups[0].Features {
		got[ft.ID] = ft.MergedPR
	}
	if got["F-0001"] != "https://github.com/o/r/pull/7" || got["F-0002"] != "" {
		t.Fatalf("merged_pr = %v", got)
	}

	f.mergedErr = errTestForge
	stdout, stderr, err := execCerneSplit(t, "next", "--dir", projDir)
	if err != nil || strings.Contains(stdout, "merged PR:") || !strings.Contains(stderr, "merged PRs not read") {
		t.Fatalf("failing forge: err=%v\nstdout:\n%s\nstderr:\n%s", err, stdout, stderr)
	}
}
