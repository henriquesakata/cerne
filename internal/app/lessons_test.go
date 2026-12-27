package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/ask"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

const lessonsDay = 24 * time.Hour

// seedLessons is a backend with n delivered cards of hooks (F-1001…), each
// with a learning, a rejected one with its reason, and cards a page must not
// read: an epic, another component's and one delivered after dreamNow.
func seedLessons(t *testing.T, n int) (repoDir, projDir string) {
	t.Helper()
	repoDir, projDir, _ = newFeatureBackend(t)
	t.Setenv("CERNE_ACTOR", "human")
	for i := range n {
		seedDreamCard(t, repoDir, fmt.Sprintf("F-%04d", 1001+i), domain.StateDone, "", cardResult(fmt.Sprintf("- lesson %d", i)), []string{"hooks"}, "feature.completed", time.Duration(i+1)*lessonsDay)
	}
	seedDreamCard(t, repoDir, "F-2001", domain.StateRejected, "", "", []string{"hooks"}, "", 0)
	e := domain.NewEvent("F-2001", "feature.rejected", map[string]string{"reason": "the reminder fired for nothing"}, "t")
	e.At = dreamNow.Add(-lessonsDay)
	if err := store.AppendEvent(repoDir, e); err != nil {
		t.Fatal(err)
	}
	seedDreamCard(t, repoDir, "E-0001", domain.StateDone, "", cardResult("- epic"), []string{"hooks"}, "feature.completed", lessonsDay)
	seedDreamCard(t, repoDir, "F-2002", domain.StateDone, "E-0001", cardResult("- other"), []string{"ui"}, "feature.completed", lessonsDay)
	seedDreamCard(t, repoDir, "F-2003", domain.StateDone, "", cardResult("- later"), []string{"hooks"}, "feature.completed", -lessonsDay)
	if _, err := gitback.CommitAndPush(repoDir, "seed cards"); err != nil {
		t.Fatal(err)
	}
	return repoDir, projDir
}

func lessonsPass(t *testing.T, repoDir string) LessonsPass {
	t.Helper()
	pass, err := BuildLessonsPass(repoDir, "hooks", dreamNow)
	if err != nil {
		t.Fatal(err)
	}
	return pass
}

// F-0752 crit. 1, 3: the pass reads the delivered cards with experience and the
// rejected ones of the component, and refuses under 20, saying how many.
func TestLessonsPass_WhoIsRead(t *testing.T) {
	repoDir, _ := seedLessons(t, 20)
	pass := lessonsPass(t, repoDir)
	if pass.Delivered != 20 || pass.Rejected != 1 || len(pass.Cards) != 21 || pass.Cards[0] != "F-1001" || pass.Cards[20] != "F-2001" {
		t.Fatalf("pass = %+v; want the 20 delivered, newest first, then the rejected one", pass)
	}
	prompt := BuildLessonsPrompt(store.DocsLanguage(repoDir), repoDir, pass, "answer.json")
	for _, want := range []string{"lesson 19", "the reminder fired for nothing", `<cerne-source id="F-1001"`, "answer.json", "Brazilian Portuguese"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the request lacks %q", want)
		}
	}
	few, _ := seedLessons(t, 19)
	if _, err := BuildLessonsPass(few, "hooks", dreamNow); !errors.Is(err, ErrLessonsFewCards) || !strings.Contains(err.Error(), "has 19") {
		t.Fatalf("19 cards: %v; want a refusal that says 19", err)
	}
}

// F-0752 crit. 4, 5: four parts, always; a line falls when it cites a card that
// does not exist or was not read, in the list or in its text, or when what goes
// wrong has one card; the page keeps under 4,000 characters.
func TestLessonsPage_Checks(t *testing.T) {
	repoDir, projDir := seedLessons(t, 20)
	pass := lessonsPass(t, repoDir)
	two := []string{"F-1001", "F-1002"}
	raw := []RawLesson{
		{"wrong", "**The hook reads the command wrong.** Check the backend. token " + fakeToken, two},
		{"wrong", "one card", []string{"F-1001"}},
		{"wrong", "the same card twice", []string{"F-1001", "F-1001"}},
		{"wrong", "a card that does not exist", []string{"F-1001", "F-9999"}},
		{"wrong", "a card not read", []string{"F-1001", "F-2002"}},
		{"wrong", "names F-2003 in the text", two},
		{"worked", "cites nothing", nil},
		{"worked", " ", two},
		{"advice", "no such part", two},
		{"worked", "**Probe first.**\nThen write.", []string{"F-1003"}},
		{"abandoned", "The reminder.", []string{"F-2001"}},
	}
	got, err := IngestLessons(repoDir, projDir, pass, raw, DreamRun{}, dreamNow)
	if err != nil {
		t.Fatal(err)
	}
	want := "# Lições de hooks\n\n## O que costuma dar errado\n\n1. **The hook reads the command wrong.** Check the backend. token "
	if !strings.HasPrefix(got.Proposal.Text, want) || strings.Contains(got.Proposal.Text, fakeToken) {
		t.Fatalf("page:\n%s", got.Proposal.Text)
	}
	if !strings.HasSuffix(got.Proposal.Text, ` (F-1001, F-1002)

## O que funcionou

- **Probe first.** Then write. (F-1003)

## O que foi tentado e abandonado

- The reminder. (F-2001)

## O que ainda não se sabe

Nada registrado.
`) {
		t.Fatalf("page:\n%s", got.Proposal.Text)
	}
	if d := DreamDroppedText(got.Dropped); d != "card-not-read: 3, cites-no-card: 1, no-text: 1, one-card-only: 2, unknown-part: 1" {
		t.Fatalf("dropped = %s", d)
	}

	var long []RawLesson
	for i := range 12 {
		long = append(long, RawLesson{"wrong", fmt.Sprintf("**w%d** %s", i, strings.Repeat("é", 290)), two}, RawLesson{"unknown", fmt.Sprintf("u%d %s", i, strings.Repeat("x", 200)), two})
	}
	parts, dropped := checkLessons(repoDir, pass, long)
	page := fitLessons(store.DocsLanguage(repoDir), "hooks", parts, dropped)
	if n := utf8.RuneCountInString(page); n > lessonsMaxChars || n < 3500 || dropped[lessonDropTooLong] == 0 || !strings.Contains(page, "**w0**") || strings.Contains(page, "\n- u0") {
		t.Fatalf("%d characters, dropped %v:\n%s", n, dropped, page)
	}
	if _, err := IngestLessons(repoDir, projDir, LessonsPass{Component: "ui", Cards: pass.Cards}, raw[1:2], DreamRun{}, dreamNow); !errors.Is(err, ErrLessonsEmpty) {
		t.Fatalf("nothing that goes wrong stood: %v", err)
	}
}

// F-0752 crit. 6, 7, 8, 10: the page holds only after a person accepts it; a
// new version says what it changes and the old one holds until then; ten cards
// delivered since are said; search and ask find the page and cite it.
func TestLessonsPage_AcceptAndRedo(t *testing.T) {
	repoDir, projDir := seedLessons(t, 20)
	cacheDir := filepath.Dir(repoDir)
	dbPath := project.IndexPathForRepo(repoDir)
	two := []string{"F-1001", "F-1002"}
	ingest := func(raw ...RawLesson) store.DreamProposal {
		t.Helper()
		got, err := IngestLessons(repoDir, projDir, lessonsPass(t, repoDir), raw, DreamRun{Version: "v1", Mode: "claude-cli"}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return got.Proposal
	}
	accept := func(n int) (DreamAccepted, error) {
		return AcceptDream(repoDir, projDir, cacheDir, nil, fmt.Sprint(n), "", "", "")
	}
	p := ingest(RawLesson{"wrong", "**The quokka hook repeats.** Mark it once.", two}, RawLesson{"wrong", "**It goes.** Old.", []string{"F-1003", "F-1004"}})
	if _, ok := LessonsPageOf(repoDir, "hooks"); ok {
		t.Fatal("the page is in force before anyone accepted it")
	}
	if _, err := BuildLessonsPass(repoDir, "hooks", dreamNow); !errors.Is(err, ErrLessonsWaiting) {
		t.Fatalf("a second pass while one waits: %v", err)
	}
	got, err := accept(p.N)
	if err != nil || got.ID != "wiki:lessons/hooks" {
		t.Fatalf("accept = %+v, %v", got, err)
	}
	page, ok := LessonsPageOf(repoDir, "hooks")
	if !ok || page.Text != p.Text || page.Cards != 21 || !page.WrittenAt.Equal(dreamNow.UTC().Truncate(time.Second)) {
		t.Fatalf("page = %+v", page)
	}
	if notes, _ := store.LoadAllNotes(repoDir); len(notes) != 0 {
		t.Fatalf("the accept made a note: %+v", notes)
	}

	res, err := index.SearchCurrent(dbPath, "quokka", 5)
	if err != nil || len(res) != 1 || res[0].EntityID != "wiki:lessons/hooks" || res[0].Kind != "wiki" || res[0].Title != "Lições de hooks" {
		t.Fatalf("search = %+v, %v", res, err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "content", "wiki", "project.md"), []byte("The project."), 0o644); err != nil {
		t.Fatal(err)
	}
	sources := func(q string) (ids []string) {
		snips, err := ask.Retrieve(repoDir, dbPath, q, false, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range snips {
			ids = append(ids, s.Source)
		}
		return ids
	}
	if got := sources("what tends to go wrong with Hooks?"); len(got) == 0 || got[0] != "wiki:lessons/hooks" || slices.Index(got[1:], got[0]) >= 0 {
		t.Fatalf("sources = %v; want the page first and once", got)
	}
	if got := sources("where is the quokka?"); !slices.Contains(got, "wiki:lessons/hooks") {
		t.Fatalf("sources = %v; want the page among the hits", got)
	}

	// One delivered before the page that only now has the component is not new.
	for i := range 10 {
		seedDreamCard(t, repoDir, fmt.Sprintf("F-%04d", 4001+i), domain.StateDone, "", cardResult("- old"), []string{"hooks"}, "feature.completed", lessonsDay)
	}
	if due := LessonsToRedo(repoDir); len(due) != 0 {
		t.Fatalf("due = %+v with 1 new card", due) // F-2003
	}
	for i := range 9 {
		seedDreamCard(t, repoDir, fmt.Sprintf("F-%04d", 3001+i), domain.StateDone, "", cardResult("- new"), []string{"hooks"}, "feature.completed", -2*lessonsDay)
	}
	if _, err := gitback.CommitAndPush(repoDir, "more cards"); err != nil {
		t.Fatal(err)
	}
	if due := LessonsToRedo(repoDir); len(due) != 1 || due[0] != (LessonsDue{"hooks", 10}) {
		t.Fatalf("due = %+v; want hooks with 10", due)
	}

	next := ingest(RawLesson{"wrong", "**The quokka hook repeats.** Mark it with an exclusive file.", two}, RawLesson{"worked", "New.", []string{"F-1005"}})
	q, err := DreamQueueOf(repoDir, projDir, cacheDir, nil)
	if err != nil || len(q.Proposals) != 1 || q.Proposals[0].Stale() || len(q.LessonsDue) != 0 {
		t.Fatalf("queue = %+v, %v", q, err)
	}
	d := q.Proposals[0].LessonsDiff
	if d == nil || !slices.Equal(d.Added, []string{"New. (F-1005)"}) || !slices.Equal(d.Removed, []string{"**It goes.** Old. (F-1003, F-1004)"}) || len(d.Changed) != 1 || !strings.Contains(d.Changed[0].After, "exclusive") {
		t.Fatalf("diff = %+v", d)
	}
	if now, _ := LessonsPageOf(repoDir, "hooks"); now.Text != p.Text {
		t.Fatal("the page in force changed before the accept")
	}
	if _, err := accept(next.N); err != nil {
		t.Fatal(err)
	}
	if now, _ := LessonsPageOf(repoDir, "hooks"); now.Text != next.Text {
		t.Fatalf("page = %s", now.Text)
	}

	events, _ := store.ReadEvents(repoDir)
	rep, err := DreamPasses(repoDir, events, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil || len(rep.Passes) != 2 || rep.Passes[0].Type != "lessons" || rep.Passes[0].Accepted != 1 || rep.Passes[0].Read != 31 || rep.Passes[1].Read != 21 {
		t.Fatalf("passes = %+v, %v", rep.Passes, err)
	}

	// A page that changed under an open proposal, or one a cerne that does not
	// know the kind rewrote, is stale: nothing is written.
	last := ingest(RawLesson{"wrong", "**Third.** x", two})
	if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) { return "older page", writeLessons(repoDir, p) }); err != nil {
		t.Fatal(err)
	}
	if _, err := accept(last.N); !errors.Is(err, ErrDreamStale) {
		t.Fatalf("accept over a changed page: %v", err)
	}
	if lessonsStale(repoDir, store.DreamProposal{Kind: "lessons", Target: "hooks"}) != true {
		t.Fatal("a proposal that lost what it read is not stale")
	}
	if err := writeLessons(repoDir, store.DreamProposal{Target: "../../x", Lessons: &store.DreamLessons{}}); err == nil {
		t.Fatal("a component that leaves the folder was written")
	}
}
