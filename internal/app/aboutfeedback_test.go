package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedDone saves n delivered cards, F-1000 on, titled by title(i).
func seedDone(t *testing.T, repo string, n int, title func(i int) string) {
	t.Helper()
	for i := range n {
		if err := store.SaveFeature(repo, store.Feature{ID: fmt.Sprintf("F-%d", 1000+i), Title: title(i), State: domain.StateDone, CreatedAt: ccT0, UpdatedAt: ccT0}); err != nil {
			t.Fatal(err)
		}
	}
}

func setNote(t *testing.T, repo, proj, id string, change func(*store.Note)) {
	t.Helper()
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		n, err := store.LoadNote(repo, id)
		if err != nil {
			return "", err
		}
		change(&n)
		return "cerne: test note", store.SaveNote(repo, n)
	}); err != nil {
		t.Fatal(err)
	}
}

func whenOf(t *testing.T, repo, id string) []string {
	t.Helper()
	n, err := store.LoadNote(repo, id)
	if err != nil {
		t.Fatal(err)
	}
	return n.When
}

// F-0816 crit. 9: the answer and the condition are one commit, the new words
// join the ones the note had, and the change is not older than the answer.
func TestNoteFeedbackAbout(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	setNote(t, repo, proj, "N-0002", func(n *store.Note) { n.When = []string{"edit:a.go", "about:trello"} })
	before := headCommits(t, repo)
	_, noise, changed, err := RecordNoteFeedback(repo, proj, cache, "F-0001", nil, []string{"N-0001", "N-0002"}, "",
		map[string][]string{"n-0001": {"Jira", "atlassian"}, "N-0002": {"jira"}}, ccAt(30))
	if err != nil || noise != 2 || len(changed) != 2 {
		t.Fatalf("noise %d, changed %v, %v", noise, changed, err)
	}
	if got := headCommits(t, repo) - before; got != 1 {
		t.Fatalf("commits = %d", got)
	}
	if got := whenOf(t, repo, "N-0001"); !slices.Equal(got, []string{"about:jira,atlassian"}) {
		t.Errorf("N-0001 = %v", got)
	}
	if got := whenOf(t, repo, "N-0002"); !slices.Equal(got, []string{"edit:a.go", "about:trello,jira"}) {
		t.Errorf("N-0002 = %v", got)
	}
	// The noise recorded with the condition does not count to reject the note.
	answer(t, repo, "F-0003", 40, "", "N-0001")
	n, err := store.LoadNote(repo, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	if got := NoteStandingOf(repo, n).RejectedBy; got != nil {
		t.Errorf("rejected = %v", got)
	}
}

// F-0816 crit. 10: any refusal records nothing.
func TestNoteFeedbackAboutRefused(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	setNote(t, repo, proj, "N-0002", func(n *store.Note) { n.When = []string{domain.TriggerAlways} })
	setNote(t, repo, proj, "N-0003", func(n *store.Note) { n.When = []string{domain.TriggerSubject} })
	setNote(t, repo, proj, "N-0004", func(n *store.Note) { n.Components = []string{domain.GlossaryComponent} })
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		seedDone(t, repo, 20, func(i int) string { return map[bool]string{true: "release work", false: "other"}[i < 4] })
		return "cerne: delivered", store.SaveFeature(repo, store.Feature{ID: "F-0001", Title: "Kanban board", State: domain.StateImplemented, CreatedAt: ccT0, UpdatedAt: ccT0})
	}); err != nil {
		t.Fatal(err)
	}
	before := headCommits(t, repo)
	noise := []string{"N-0001", "N-0002", "N-0003"}
	for name, c := range map[string]struct {
		note, word string
		want       error
	}{
		"short":         {"N-0001", "ci", domain.ErrAboutShort},
		"on the card":   {"N-0001", "KANBAN", ErrAboutOnCard},
		"common":        {"N-0001", "release", ErrAboutCommon},
		"not in noise":  {"N-0004", "jira", ErrAboutNote},
		"always":        {"N-0002", "jira", ErrAboutNote},
		"subject":       {"N-0003", "jira", ErrAboutNote},
		"a base's note": {"plat:N-0001", "jira", ErrAboutNote},
	} {
		about := map[string][]string{c.note: {c.word}, "N-0001": {"jira"}} // one good beside the bad
		if c.note == "N-0001" {
			about = map[string][]string{c.note: {c.word}}
		}
		_, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0001", nil, noise, "", about, ccAt(30))
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), strings.ToLower(c.word)) && c.want != ErrAboutNote {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A glossary term in --noise.
	_, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0003", nil, []string{"N-0001"}, "", map[string][]string{"N-0001": {"release"}}, ccAt(30))
	if !errors.Is(err, ErrAboutCommon) {
		t.Errorf("another card: %v", err)
	}
	if got := headCommits(t, repo) - before; got != 0 || len(feedbackEvents(t, repo)) != 0 || len(whenOf(t, repo, "N-0001")) != 0 {
		t.Fatalf("commits %d, events %v", got, feedbackEvents(t, repo))
	}
}

// F-0816 crit. 10: more than 15% of the delivered cards, and only with 20 of
// them or more.
func TestCheckCommonSubject(t *testing.T) {
	repo := t.TempDir()
	seedDone(t, repo, 100, func(i int) string {
		var words []string
		for w, n := range map[string]int{"fourteen": 14, "fifteen": 15, "sixteen": 16} {
			if i < n {
				words = append(words, w)
			}
		}
		return "card " + strings.Join(words, " ")
	})
	for w, want := range map[string]error{"fourteen": nil, "fifteen": nil, "sixteen": ErrAboutCommon} {
		if err := checkCommonSubject(repo, []string{w}); !errors.Is(err, want) {
			t.Errorf("%s: %v", w, err)
		}
	}
	for n, want := range map[int]error{19: nil, 20: ErrAboutCommon} {
		repo := t.TempDir()
		seedDone(t, repo, n, func(int) string { return "release" })
		if err := checkCommonSubject(repo, []string{"release"}); !errors.Is(err, want) {
			t.Errorf("%d cards: %v", n, err)
		}
	}
}

// F-0816 crit. 10: note when and note new refuse a common word to an agent only.
func TestCommonSubjectRefusedToAnAgent(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	_ = cache
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		seedDone(t, repo, 20, func(int) string { return "release" })
		return "cerne: delivered", nil
	}); err != nil {
		t.Fatal(err)
	}
	agentShell(t, "1", "", true)
	if _, err := SetNoteWhen(repo, proj, "N-0001", []string{"about:release"}); !errors.Is(err, ErrAboutCommon) {
		t.Errorf("note when: %v", err)
	}
	if _, err := CreateNote(repo, proj, "Release notes", "", nil, nil, nil, []string{"about:release"}, "", nil, false, false); !errors.Is(err, ErrAboutCommon) {
		t.Errorf("note new: %v", err)
	}
	if got := whenOf(t, repo, "N-0001"); len(got) != 0 {
		t.Fatalf("wrote %v", got)
	}
	agentShell(t, "", "", true)
	if _, err := SetNoteWhen(repo, proj, "N-0001", []string{"about:release"}); err != nil {
		t.Errorf("a person: %v", err)
	}
	// The word the note has is no new one.
	agentShell(t, "1", "", true)
	if _, err := SetNoteWhen(repo, proj, "N-0001", []string{"about:release", "edit:a"}); err != nil {
		t.Errorf("keeping its own word: %v", err)
	}
}

// F-0816 crit. 11, 12
func TestSubjectNotesListAndApply(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	_ = cache
	seed := func(id, title string, when []string, comps ...string) {
		setNote(t, repo, proj, id, func(n *store.Note) { n.Title, n.When, n.Components = title, when, comps })
	}
	seed("N-0001", "Jira fields", []string{"edit:a.go"})
	seed("N-0002", "Board", nil, "jira-sync")
	seed("N-0003", "Jira always", []string{domain.TriggerAlways})
	seed("N-0004", "Jira helped elsewhere", nil)
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		answer(t, repo, "F-0003", 1, "N-0004", "N-0001") // F-0003 is not about jira
		return "cerne: answer", nil
	}); err != nil {
		t.Fatal(err)
	}
	take, left, err := NotesOfSubject(repo, []string{"jira"})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(notes []SubjectNote) (out []string) {
		for _, n := range notes {
			out = append(out, n.ID)
		}
		return out
	}
	if !slices.Equal(ids(take), []string{"N-0001", "N-0002"}) || !slices.Equal(ids(left), []string{"N-0003", "N-0004"}) || take[0].Noise != 1 || left[1].Helped != 1 || left[0].Out == "" || left[1].Out == "" {
		t.Fatalf("take %+v\nleft %+v", take, left)
	}
	before := headCommits(t, repo)
	agentShell(t, "1", "", true)
	if _, err := ApplySubject(repo, proj, []string{"jira"}, nil, " "); !errors.Is(err, ErrHumanGate) {
		t.Fatalf("an agent with no words of the person: %v", err)
	}
	if got := headCommits(t, repo) - before; got != 0 {
		t.Fatalf("commits = %d", got)
	}
	changed, err := ApplySubject(repo, proj, []string{"jira"}, []string{"n-0002"}, "yes, all of them")
	if err != nil || len(changed) != 1 || headCommits(t, repo)-before != 1 {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if got := whenOf(t, repo, "N-0001"); !slices.Equal(got, []string{"edit:a.go", "about:jira"}) {
		t.Errorf("N-0001 = %v", got)
	}
	if again, err := ApplySubject(repo, proj, []string{"jira"}, []string{"N-0002"}, "again"); err != nil || len(again) != 0 {
		t.Errorf("with no note left: %v %v", again, err)
	}
	events, err := store.ReadEventsOfType(repo, "note.when")
	if err != nil || len(events) != 1 || events[0].Payload["on_behalf"] != "yes, all of them" {
		t.Fatalf("events %+v %v", events, err)
	}
}

// F-0816 crit. 10: only the words the note gains are checked: a person may have
// passed a common one.
func TestNoteFeedbackAboutKeepsTheWordsItHad(t *testing.T) {
	cache, repo, proj := feedbackBackend(t)
	if err := MutateAndSnapshot(repo, proj, func() (string, error) {
		seedDone(t, repo, 20, func(int) string { return "Release" })
		return "cerne: delivered", nil
	}); err != nil {
		t.Fatal(err)
	}
	setNote(t, repo, proj, "N-0001", func(n *store.Note) { n.When = []string{"about:release"} })
	_, _, _, err := RecordNoteFeedback(repo, proj, cache, "F-0001", nil, []string{"N-0001"}, "",
		map[string][]string{"N-0001": {"release", "jira"}}, ccAt(30))
	if got := whenOf(t, repo, "N-0001"); err != nil || !slices.Equal(got, []string{"about:release,jira"}) {
		t.Fatalf("%v, %v", got, err)
	}
}
