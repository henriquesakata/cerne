package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

func seedDreamCard(t *testing.T, repoDir, id string, st domain.FeatureState, parent, result string, comps []string, evType string, age time.Duration) {
	t.Helper()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Title " + id, State: st, Parent: parent, Components: comps, CreatedAt: t0, UpdatedAt: t0}); err != nil {
		t.Fatal(err)
	}
	if result != "" {
		p := FeatureDocPath(repoDir, id, "result.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(result), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if evType != "" {
		dreamFeatureEvent(t, repoDir, id, evType, age)
	}
}

func cardResult(items ...string) string {
	return "## Resultado\nok\n\n## Aprendizados e desvios\n" + strings.Join(items, "\n") + "\n\n## Gauntlet\nBarra: x\nRodada 1 — derrota: \"o juiz achou a regra torta\"\n"
}

// F-0698 crit. 1, 6: delivered cards of the window become card:<id> sources
// (items, the card's experience); epics, rejected, superseded and the ones
// outside the window stay out; a card with nothing to say counts as read.
func TestAddDreamCards_WindowAndWho(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	day := 24 * time.Hour
	seedDreamCard(t, repoDir, "F-0001", domain.StateDone, "", cardResult("- wrap errors with %w"), []string{"app", "cli"}, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0002", domain.StateImplemented, "", "## Resultado\nok\n", nil, "feature.accepted", 2*day)
	seedDreamCard(t, repoDir, "E-0003", domain.StateDone, "", cardResult("- epic lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0004", domain.StateDone, "E-0003", cardResult("- child lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0005", domain.StateRejected, "", cardResult("- rejected lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0006", domain.StateSuperseded, "", cardResult("- superseded lesson"), nil, "feature.completed", 2*day)
	seedDreamCard(t, repoDir, "F-0007", domain.StateDone, "", cardResult("- old lesson"), nil, "feature.completed", 30*day)
	seedDreamCard(t, repoDir, "F-0008", domain.StateDone, "", cardResult("- started only"), nil, "feature.started", 2*day)

	pass := dreamPRPass()
	AddDreamCards(&pass, repoDir, pass.Since)
	var ids []string
	for _, s := range pass.Sessions {
		ids = append(ids, s.ID)
	}
	// crit. 10: newest first; on the same date, the higher id first
	if want := []string{"card:F-0004", "card:F-0001"}; !equalStrings(ids, want) {
		t.Fatalf("sources %v, want %v", ids, want)
	}
	if pass.Cards != 3 || pass.CardsWithText != 2 {
		t.Fatalf("cards read %d with text %d; want 3 (F-0001, F-0002, F-0004) and 2", pass.Cards, pass.CardsWithText)
	}
	s := pass.Sessions[1] // F-0001
	for _, w := range []string{"F-0001", "Title F-0001", "app, cli", "wrap errors with %w", "o juiz achou a regra torta"} {
		if !strings.Contains(s.Text, w) {
			t.Errorf("card text lacks %q:\n%s", w, s.Text)
		}
	}
}

// F-0698 crit. 3: a line is cut at 500 characters, a card at 30 lines, and a
// secret never reaches the text.
func TestAddDreamCards_CutsAndRedacts(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	var items []string
	for i := 0; i < 40; i++ {
		items = append(items, fmt.Sprintf("- item %d", i))
	}
	items[0] = "- " + strings.Repeat("y", 800)
	items[1] = "- token " + fakeToken
	seedDreamCard(t, repoDir, "F-0001", domain.StateDone, "", cardResult(items...), nil, "feature.completed", 24*time.Hour)
	pass := dreamPRPass()
	AddDreamCards(&pass, repoDir, pass.Since)
	if len(pass.Sessions) != 1 {
		t.Fatalf("sources = %d, want 1", len(pass.Sessions))
	}
	text := pass.Sessions[0].Text
	if strings.Contains(text, fakeToken) || !strings.Contains(text, "[redacted]") {
		t.Errorf("secret not redacted:\n%s", text)
	}
	for _, l := range strings.Split(text, "\n") {
		if n := len([]rune(l)); n > dreamPRMaxLine+3 { // "- " and the cut mark
			t.Errorf("a line of %d characters, want it cut at %d", n, dreamPRMaxLine)
		}
	}
	if !strings.Contains(text, "…") {
		t.Errorf("long line not marked as cut")
	}
	if n := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1; n > dreamPRMaxLines+2 { // the head and the "left out" note
		t.Errorf("%d lines, want at most %d besides the head and the note", n, dreamPRMaxLines)
	}
	if strings.Contains(text, "item 39") || !strings.Contains(text, "left out") {
		t.Errorf("lines past the cap must be left out and said so:\n%s", text)
	}
}

// F-0698 crit. 6: a card is never written to dream/digests/.
func TestShareDreamDigestsSkipsCards(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	pass := DreamPass{Sessions: []DreamSession{{ID: "card:F-0001", Text: "x"}}}
	n, skipped, err := ShareDreamDigests(repoDir, projDir, t.TempDir(), pass)
	if err != nil || n != 0 || len(skipped) != 0 {
		t.Fatalf("shared %d, skipped %v, err %v; want nothing", n, skipped, err)
	}
}

func cardPass() DreamPass {
	return DreamPass{Days: 7, Sessions: []DreamSession{
		{ID: "sess-a", Text: "- always wrap errors with %w\n"},
		{ID: "card:F-0001", Text: "Delivered card F-0001: x\n- learning: wrap errors with %w\n"},
		{ID: "card:F-0002", Text: "Delivered card F-0002: y\n- learning: wrap errors with %w\n"},
	}}
}

func cardProposal(scope string, ids ...string) RawDreamProposal {
	r := RawDreamProposal{Kind: "new", Scope: scope, Text: "Wrap errors with %w."}
	for _, id := range ids {
		r.Excerpts = append(r.Excerpts, RawDreamExcerpt{Session: id, Text: "wrap errors with %w"})
	}
	return r
}

// F-0698 crit. 4: 2 cards and 1 session are 3 sources; 2 cards alone fall; an
// excerpt that is not in the card falls; a card never proves a personal proposal.
func TestFilterDreamProposals_CardsCountAsSources(t *testing.T) {
	repo := t.TempDir()
	bad := cardProposal("project", "sess-a", "card:F-0001", "card:F-0002")
	bad.Excerpts[1].Text = "something the card never said"
	raw := []RawDreamProposal{
		cardProposal("project", "sess-a", "card:F-0001", "card:F-0002"),
		cardProposal("project", "card:F-0001", "card:F-0002"),
		bad,
		cardProposal("personal", "sess-a", "card:F-0001", "card:F-0002"),
	}
	kept, dropped, err := FilterDreamProposals(repo, cardPass(), nil, raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 1 || kept[0].Count != 3 || dropped[DreamDropFewSessions] != 2 || dropped[DreamDropExcerpt] != 1 {
		t.Fatalf("kept %d, dropped %v; want the first only, 2 too few (the personal one counts 1 session) and 1 bad excerpt", len(kept), dropped)
	}
}

// F-0698 crit. 4: the prompt names the card as a delivered card with its id and
// says it counts as a source like a session or a PR.
func TestBuildDreamPrompt_NamesTheCardSources(t *testing.T) {
	got := BuildDreamPrompt("", cardPass(), nil, nil, "", "answer.json")
	for _, w := range []string{"=== Delivered card card:F-0001", "A delivered card below", "It counts as one source"} {
		if !strings.Contains(got, w) {
			t.Errorf("prompt lacks %q:\n%s", w, got)
		}
	}
}

func dreamAcceptFixture(t *testing.T) (repo, proj, cache string) {
	t.Helper()
	repo, proj, _ = newFeatureBackend(t)
	cache = t.TempDir()
	day := 24 * time.Hour
	seedDreamCard(t, repo, "F-0001", domain.StateDone, "", cardResult("- one"), []string{"app", "cli"}, "feature.completed", 3*day)
	seedDreamCard(t, repo, "F-0002", domain.StateDone, "", cardResult("- two"), []string{"app", "ui"}, "feature.completed", 3*day)
	seedDreamCard(t, repo, "F-0003", domain.StateDone, "", cardResult("- three"), []string{"docs"}, "feature.completed", 3*day)
	if _, err := gitback.CommitAndPush(repo, "seed cards"); err != nil {
		t.Fatal(err)
	}
	return repo, proj, cache
}

func pendingLearningIDs(t *testing.T, repo string) []string {
	t.Helper()
	r, err := Learnings(repo, LearningsOpts{All: true})
	if err != nil {
		t.Fatal(err)
	}
	return listedIDs(r)
}

// F-0698 crit. 5: accepting a proposal that cites cards links the resulting
// note to them (a new note, an erratum, a supersede, a merge), the new note
// takes the components its proposal names that the project uses (not the
// cards' components), and the linked cards leave
// `cerne feature learnings`.
func TestAcceptDream_LinksTheNoteToItsCards(t *testing.T) {
	repo, proj, cache := dreamAcceptFixture(t)
	a, b, c, d := dreamNote(t, repo, proj, "Alpha vocabulary"), dreamNote(t, repo, proj, "Bravo vocabulary"), dreamNote(t, repo, proj, "Charlie vocabulary"), dreamNote(t, repo, proj, "Delta vocabulary")
	src := []string{"s1", "card:F-0001", "card:F-0002"}
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "new", Title: "Use go test", Text: "Run go test.", Sessions: src, Count: 3, Components: []string{"ui", "unused"}},
		store.DreamProposal{Kind: "errata", Target: a.ID, Text: "More.", Sessions: src, Count: 3},
		store.DreamProposal{Kind: "supersede", Target: b.ID, Title: "Bravo, corrected", Text: "New bravo.", Sessions: src, Count: 3},
		store.DreamProposal{Kind: "merge", Target: c.ID + "," + d.ID, Title: "Charlie and delta", Text: "One.", Sessions: src, Count: 3},
	)
	if got := pendingLearningIDs(t, repo); len(got) != 3 {
		t.Fatalf("before: %v", got)
	}
	for _, ref := range []string{"1", "2", "3", "4"} {
		got, err := AcceptDream(repo, proj, cache, nil, ref, "", "", "")
		if err != nil {
			t.Fatalf("accept %s: %v", ref, err)
		}
		n, err := store.LoadNote(repo, got.ID)
		if err != nil || !equalStrings(n.Informs, []string{"F-0001", "F-0002"}) {
			t.Fatalf("accept %s: note %s informs %v (%v); want F-0001, F-0002 and no session id", ref, got.ID, n.Informs, err)
		}
		if ref == "1" && !equalStrings(n.Components, []string{"ui"}) {
			t.Errorf("new note components = %v, want [ui]: the one the proposal names that the project uses", n.Components)
		}
	}
	if got := pendingLearningIDs(t, repo); !equalStrings(got, []string{"F-0003"}) {
		t.Fatalf("after: %v, want only F-0003 still pending", got)
	}
}

// F-0698 crit. 5: a retire proposal links nothing.
func TestAcceptDream_RetireLinksNothing(t *testing.T) {
	repo, proj, cache := dreamAcceptFixture(t)
	a := dreamNote(t, repo, proj, "Alpha vocabulary")
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "retire", Target: a.ID, Text: "Gone.", Sessions: []string{"s1", "card:F-0001", "card:F-0002"}, Count: 3})
	if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := pendingLearningIDs(t, repo); len(got) != 3 {
		t.Fatalf("pending after a retire: %v, want all 3", got)
	}
}

// F-0698 crit. 5: for each kind, the note change and its card links are one
// backend commit (the close of the proposal is the only other one).
func TestAcceptDream_NoteChangeAndLinksAreOneCommit(t *testing.T) {
	repo, proj, cache := dreamAcceptFixture(t)
	a, b, c, d := dreamNote(t, repo, proj, "Alpha vocabulary"), dreamNote(t, repo, proj, "Bravo vocabulary"), dreamNote(t, repo, proj, "Charlie vocabulary"), dreamNote(t, repo, proj, "Delta vocabulary")
	src := []string{"s1", "card:F-0001", "card:F-0002"}
	dreamQueued(t, repo, proj, cache,
		store.DreamProposal{Kind: "new", Title: "Use go test", Text: "Run go test.", Sessions: src, Count: 3},
		store.DreamProposal{Kind: "errata", Target: a.ID, Text: "More.", Sessions: src, Count: 3},
		store.DreamProposal{Kind: "supersede", Target: b.ID, Title: "Bravo, corrected", Text: "New bravo.", Sessions: src, Count: 3},
		store.DreamProposal{Kind: "merge", Target: c.ID + "," + d.ID, Title: "Charlie and delta", Text: "One.", Sessions: src, Count: 3},
	)
	for _, ref := range []string{"1", "2", "3", "4"} {
		before := gitOut(t, repo, "rev-list", "--count", "HEAD")
		if _, err := AcceptDream(repo, proj, cache, nil, ref, "", "", ""); err != nil {
			t.Fatalf("accept %s: %v", ref, err)
		}
		after := gitOut(t, repo, "rev-list", "--count", "HEAD")
		if n1, n2 := atoiT(t, before), atoiT(t, after); n2-n1 != 2 {
			t.Fatalf("accept %s made %d commits, want 2 (the note with its links, the close)", ref, n2-n1)
		}
		if !strings.HasPrefix(gitOut(t, repo, "log", "-1", "--format=%s"), "cerne: dream #") {
			t.Fatalf("accept %s: the last commit is not the close", ref)
		}
		if diff := gitOut(t, repo, "show", "HEAD~1", "-p"); !strings.Contains(diff, `"F-0001"`) || !strings.Contains(diff, `"F-0002"`) {
			t.Fatalf("accept %s: the commit that changes the note does not carry the links:\n%s", ref, diff)
		}
	}
}

// F-0698 crit. 5: a link that cannot be made refuses the accept: the note is
// not changed and the proposal stays open, so a second accept cannot apply it twice.
func TestAcceptDream_AFailedLinkAppliesNothingAndLeavesTheProposalOpen(t *testing.T) {
	repo, proj, cache := dreamAcceptFixture(t)
	a := dreamNote(t, repo, proj, "Alpha vocabulary")
	if _, err := TransitionNote(repo, proj, a.ID, "", "gone"); err != nil {
		t.Fatal(err)
	}
	dreamQueued(t, repo, proj, cache, store.DreamProposal{Kind: "errata", Target: a.ID, Text: "More.", Sessions: []string{"s1", "card:F-0001", "card:F-0002"}, Count: 3})
	for i := 0; i < 2; i++ {
		if _, err := AcceptDream(repo, proj, cache, nil, "1", "", "", ""); err == nil {
			t.Fatal("accepted an erratum whose note cannot be linked")
		}
	}
	if doc, _ := store.LoadErrata(repo, a.ID); len(store.ParseErrataItems(doc)) != 0 {
		t.Fatalf("the erratum landed without its links:\n%s", doc)
	}
	if got, err := store.LoadDreamProposals(repo); err != nil || len(got) != 1 || got[0].Status != store.DreamOpen {
		t.Fatalf("proposal = %+v, %v; want still open", got, err)
	}
}

func atoiT(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// F-0698 crit. 3: a secret that straddles the 500-character cut is redacted
// whole before the cut, and the head line (title, components) is cut too.
func TestAddDreamCards_RedactsBeforeCuttingAndCutsTheHead(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	seedDreamCard(t, repoDir, "F-0001", domain.StateDone, "", cardResult("- "+strings.Repeat("z", 475)+" "+fakeToken+" tail"), nil, "feature.completed", 24*time.Hour)
	long := store.Feature{ID: "F-0002", Title: strings.Repeat("T", 900), State: domain.StateDone, CreatedAt: t0, UpdatedAt: t0}
	if err := store.SaveFeature(repoDir, long); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(FeatureDocPath(repoDir, "F-0002", "result.md")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(FeatureDocPath(repoDir, "F-0002", "result.md"), []byte(cardResult("- one")), 0o644); err != nil {
		t.Fatal(err)
	}
	dreamFeatureEvent(t, repoDir, "F-0002", "feature.completed", 24*time.Hour)
	pass := dreamPRPass()
	AddDreamCards(&pass, repoDir, pass.Since)
	if len(pass.Sessions) != 2 {
		t.Fatalf("sources = %d, want 2", len(pass.Sessions))
	}
	if strings.Contains(pass.Sessions[0].Text, fakeToken[:12]) {
		t.Errorf("a piece of the token escaped the cut:\n%s", pass.Sessions[0].Text)
	}
	for _, l := range strings.Split(pass.Sessions[1].Text, "\n") {
		if n := len([]rune(l)); n > dreamPRMaxLine+3 {
			t.Errorf("a line of %d characters, the head included, want it cut at %d", n, dreamPRMaxLine)
		}
	}
}

// F-0698 crit. 10: the cards come newest first, each with the date it was
// completed, and the pass keeps the components the project uses.
func TestAddDreamCards_NewestFirstWithDateAndVocabulary(t *testing.T) {
	repo, _, _ := newFeatureBackend(t)
	day := 24 * time.Hour
	seedDreamCard(t, repo, "F-0001", domain.StateDone, "", cardResult("- old"), []string{"cli"}, "feature.completed", 5*day)
	seedDreamCard(t, repo, "F-0002", domain.StateDone, "", cardResult("- new"), []string{"ui"}, "feature.completed", 1*day)
	pass := dreamPRPass()
	AddDreamCards(&pass, repo, pass.Since)
	if len(pass.Sessions) != 2 || pass.Sessions[0].ID != "card:F-0002" || pass.Sessions[1].ID != "card:F-0001" {
		t.Fatalf("sessions = %+v, want card:F-0002 then card:F-0001", pass.Sessions)
	}
	if want := dreamNow.Add(-1 * day); !pass.Sessions[0].Date.Equal(want) {
		t.Errorf("date = %v, want %v", pass.Sessions[0].Date, want)
	}
	if !equalStrings(pass.Components, []string{"cli", "ui"}) {
		t.Errorf("components = %v, want [cli ui]", pass.Components)
	}
}

// F-0698 crit. 10: a term in backticks repeats when 3 cards or more cite it and
// no more than a tenth of the cards with text (never under 3), and is not one
// bare lowercase word; the terms with
// the most cards in the last 30 days come first, then the most cards overall.
func TestDreamRecurrence(t *testing.T) {
	until := dreamNow
	var ss []DreamSession
	add := func(id string, age time.Duration, text string) {
		ss = append(ss, DreamSession{ID: "card:" + id, Date: until.Add(-age), Text: "Delivered card " + id + ": t\n- learning: " + text + "\n"})
	}
	day := 24 * time.Hour
	for i := range 40 {
		text := "nothing here"
		switch {
		case i < 3: // old, 3 cards
			text = "regenerate `old.json`"
		case i < 6: // recent, 3 cards
			text = "ran `TestRank` again"
		case i < 8: // 2 cards: below the floor
			text = "saw `two.go`"
		case i < 13: // 5 cards of 40: over a tenth
			text = "then `cerne push`"
		case i < 16: // 3 cards, but a bare lowercase word
			text = "moved to `done`"
		}
		age := 60 * day
		if i >= 3 && i < 6 {
			age = time.Duration(i) * day
		}
		add(fmt.Sprintf("F-%04d", i+1), age, text)
	}
	ss = append(ss, DreamSession{ID: "sess-a", Text: "`old.json` `old.json`"}) // a session never counts
	got := dreamRecurrence(ss, until)
	if len(got) != 2 || got[0].Term != "TestRank" || got[1].Term != "old.json" {
		t.Fatalf("terms = %+v, want TestRank then old.json", got)
	}
	if !equalStrings(got[0].Cards, []string{"F-0004", "F-0005", "F-0006"}) || got[0].Recent != 3 {
		t.Errorf("TestRank = %+v, want F-0004, F-0005, F-0006 newest first, 3 recent", got[0])
	}
	if got[1].Recent != 0 || len(got[1].Cards) != 3 {
		t.Errorf("old.json = %+v, want 3 cards, none recent", got[1])
	}
}

// F-0698 crit. 10: the prompt lists the repeated terms before the cards, the
// cards newest first with their date, the components the project uses, and
// asks to start from the list, to amend a note that already covers a repeated
// failure and to name the components of a new note.
func TestBuildDreamPrompt_RecurrenceRecencyAndComponents(t *testing.T) {
	d1, d2 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC), time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	pass := DreamPass{Days: 7, Until: d1, Components: []string{"cli", "guide"}, Sessions: []DreamSession{
		{ID: "card:F-0003", Date: d1, Text: "Delivered card F-0003: c\n- learning: ran `TestRank`\n"},
		{ID: "card:F-0002", Date: d2, Text: "Delivered card F-0002: b\n- learning: ran `TestRank`\n"},
		{ID: "card:F-0001", Date: d2, Text: "Delivered card F-0001: a\n- learning: ran `TestRank`\n"},
	}}
	got := BuildDreamPrompt("", pass, nil, nil, "", "answer.json")
	for _, w := range []string{
		"Repeated across delivered cards", "`TestRank`: 3 cards (card:F-0003, card:F-0002, card:F-0001)",
		"=== Delivered card card:F-0003 (completed 2026-12-15) ===",
		"Components the project uses: cli, guide",
		`"components": []`,
		"already covers",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("prompt lacks %q:\n%s", w, got)
		}
	}
	if i, j := strings.Index(got, "Repeated across delivered cards"), strings.Index(got, "=== Delivered card"); i < 0 || j < i {
		t.Errorf("the repeated terms must come before the cards")
	}
	pass.Sessions = []DreamSession{{ID: "sess-a", Text: "- ran `TestRank`\n"}} // no card: no list, no components
	if got := BuildDreamPrompt("", pass, nil, nil, "", "answer.json"); strings.Contains(got, "Components the project uses") || strings.Contains(got, "Repeated across delivered cards") {
		t.Errorf("a pass without cards gets the card blocks:\n%s", got)
	}
}

// F-0698 crit. 5: a new note takes the components its proposal names, only
// those the project uses.
func TestFilterDreamProposals_KeepsComponents(t *testing.T) {
	r := cardProposal("project", "sess-a", "card:F-0001", "card:F-0002")
	r.Components = []string{" CLI ", "ui"}
	kept, _, err := FilterDreamProposals(t.TempDir(), cardPass(), nil, []RawDreamProposal{r})
	if err != nil || len(kept) != 1 || !equalStrings(kept[0].Components, []string{"cli", "ui"}) {
		t.Fatalf("kept = %+v (%v), want components [cli ui]", kept, err)
	}
}
