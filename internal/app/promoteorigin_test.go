package app

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// cites is a project whose note N-0001 cites ids in every part that is promoted.
func cites(t *testing.T) (promoting, linkedOwner) {
	t.Helper()
	promoteSetup(t)
	base := newLinkedOwner(t, "platform rule")
	p := newPromoting(t, newLinkedOwner(t, "timeouts everywhere"), base)
	p.write(t, func() error {
		n, err := store.LoadNote(p.repo, "N-0001")
		if err != nil {
			return err
		}
		n.Title = "timeouts of [[F-0007]]"
		n.Gist = "Follow N-0001 and plat:N-0001"
		n.Questions = []string{"what did outra:N-0002 decide?"}
		n.When = []string{"bash:git push"}
		if err := store.SaveNote(p.repo, n); err != nil {
			return err
		}
		return writeNoteBody(p.repo, "N-0001", n.Title, "See [[N-0006]] and plat:N-0001.")
	})
	return p, base
}

// inBase is the note id of the base as its server holds it.
func inBase(t *testing.T, base linkedOwner, id string) (store.Note, string) {
	t.Helper()
	dir := cloneOf(t, base)
	n, err := store.LoadNote(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	body, err := store.LoadNoteContent(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	return n, withoutFrontmatter(body)
}

// F-0791 crit. 1, 2, 3, 5, 6
func TestPromoteSaysWhoseIdsItCites(t *testing.T) {
	p, base := cites(t)
	seen := p.table(t)
	row := seen.Rows[0]
	if want := []string{"F-0007", "N-0006", "N-0001", "outra:N-0002"}; !slices.Equal(row.OriginIDs, want) || len(row.OnlyHere) != 0 {
		t.Errorf("table: ids %v, files %v; want ids %v", row.OriginIDs, row.OnlyHere, want)
	}
	if r := p.promote(t, seen); r.Err != nil {
		t.Fatal(r.Err)
	}
	n, body := inBase(t, base, "N-0002")
	got := []string{n.Title, strings.TrimSpace(body), n.Gist, strings.Join(n.Questions, "|")}
	want := []string{
		"timeouts of [[origin:F-0007]]",
		"See [[origin:N-0006]] and N-0001.",
		"Follow origin:N-0001 and N-0001",
		"what did origin:outra:N-0002 decide?",
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("base: got %q, want %q", got[i], want[i])
		}
	}
	mine, err := store.LoadNote(p.repo, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	line, err := store.LoadNoteContent(p.repo, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mine.Title+line+mine.Gist, "origin:") || !strings.Contains(line, "plat:N-0002: timeouts of [[F-0007]].") {
		t.Errorf("here: %q\n%s", mine.Title, line)
	}
}

// F-0791 crit. 7: a fall between the create and the end here is finished.
func TestPromoteFinishesAMarkedNote(t *testing.T) {
	for _, old := range []bool{false, true} {
		t.Run(map[bool]string{false: "fall", true: "made by an earlier binary"}[old], func(t *testing.T) {
			p, base := cites(t)
			seen := p.table(t)
			pr, err := newPromotion(p.repo, p.dir, "plat")
			if err != nil {
				t.Fatal(err)
			}
			n, err := pr.load("N-0001")
			if err != nil {
				t.Fatal(err)
			}
			if err := writeBase(pr.projDir, pr.base, func(repo string) (string, error) {
				if !old {
					_, msg, err := pr.writeRule(repo, seen.Rows[0], seen.Rows[0], n, DocAuthor{})
					return msg, err
				}
				origin := store.BaseRef{Backend: baseRefOf(pr.projDir, pr.ownURL), Branch: pr.ownBranch, ID: "N-0001"}
				_, err := createNoteLocked(repo, noteInput{title: n.Title, body: n.body, gist: n.Gist, questions: n.Questions, origin: &origin})
				return "cerne: create", err
			}); err != nil {
				t.Fatal(err)
			}
			// The write finds it, whichever way it was made.
			if _, err := pr.alreadyMade(cloneOf(t, base), mustNotes(t, base), n); err != nil {
				t.Fatal(err)
			}
			again := p.table(t)
			if again.Rows[0].Action != PromoteFinish || again.Rows[0].Blocked() || again.Rows[0].OriginIDs != nil {
				t.Fatalf("table: %+v", again.Rows[0])
			}
			if r := p.promote(t, again); r.Err != nil || r.Target != "plat:N-0002" {
				t.Fatalf("%+v", r)
			}
			if got := base.onServer(); len(got) != 2 {
				t.Fatalf("base %v", got)
			}
		})
	}
}

// F-0791 crit. 12
func TestPromoteRefusesWhatTheMarkMakesTooLong(t *testing.T) {
	p, base := cites(t)
	long := "N-0001 " + strings.Repeat("x", 153) // 160 runes here, 167 marked
	p.edit(t, func(n *store.Note) { n.Gist, n.Questions = long, []string{long} })
	seen, err := PromoteRows(p.repo, p.dir, []PromoteNote{{ID: "N-0001", Force: true}}, "plat")
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, r := range seen.Rows[0].Refusals {
		codes = append(codes, r.Code)
	}
	if want := []string{"gist_too_long", "question_too_long"}; !slices.Equal(codes, want) || !seen.Rows[0].Blocked() {
		t.Fatalf("refusals %+v", seen.Rows[0].Refusals)
	}
	if r := p.promote(t, seen); r.Err == nil {
		t.Fatalf("%+v", r)
	}
	if got := base.onServer(); len(got) != 1 {
		t.Fatalf("base %v", got)
	}
	// A note the base already has is pointed at: nothing is written there.
	pointed, err := PromoteRows(p.repo, p.dir, []PromoteNote{{ID: "N-0001", As: "plat:N-0001"}}, "plat")
	if err != nil || pointed.Rows[0].Blocked() {
		t.Fatalf("%+v %v", pointed, err)
	}
}

func cloneOf(t *testing.T, o linkedOwner) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "see")
	if err := gitback.Clone(o.origin, dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func mustNotes(t *testing.T, o linkedOwner) []store.Note {
	t.Helper()
	notes, err := store.LoadAllNotes(cloneOf(t, o))
	if err != nil {
		t.Fatal(err)
	}
	return notes
}

// F-0791 crit. 1: a title the base has is still reported when the mark changes
// the one that will be written, in the table and at the tip.
func TestPromoteFindsTheTitleAsItIsHere(t *testing.T) {
	promoteSetup(t)
	base := newLinkedOwner(t, "rollbacks of F-0007")
	p := newPromoting(t, newLinkedOwner(t, "rollbacks of F-0007"), base)
	row := p.table(t).Rows[0]
	if len(row.Similar) != 1 || row.Similar[0].ID != "plat:N-0001" {
		t.Errorf("table: %+v", row)
	}
	pr, err := newPromotion(p.repo, p.dir, "plat")
	if err != nil {
		t.Fatal(err)
	}
	n, err := pr.load("N-0001")
	if err != nil {
		t.Fatal(err)
	}
	if err := pr.refusedAtTip(mustNotes(t, base), PromoteRow{}, n); !errors.Is(err, ErrPromoteChanged) {
		t.Errorf("at the tip: %v", err)
	}
}
