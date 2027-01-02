package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0819 crit. 11: a note the table held, once the card's agent opened it, is
// in the question about the notes and takes an answer, as if it had arrived; it
// is never in the shown notes of the card's record. Its answer counts as found by
// search (F-0824).
func TestAHeldNoteThatWasOpenedTakesAnAnswer(t *testing.T) {
	for _, read := range [][]string{{"show", "N-0001"}, {"note", "show", "N-0001"}} {
		t.Run(strings.Join(read[:len(read)-1], " "), func(t *testing.T) {
			noSession(t)
			projDir, _, repoDir := setupProject(t)
			id := newFeature(t, projDir, "Feature A", 1)
			sharedComponent(t, repoDir, id, 2)
			writeNoteBody(t, repoDir, "N-0001", "Body.")
			calledNoise(t, repoDir, "N-0001")
			t.Setenv("CERNE_SESSION", "sess-held")
			t.Setenv("CERNE_ACTOR", "agent") // only an agent's read is logged
			startBoundWork(t, projDir, repoDir, "sess-held", "Mexer", "--ref", id)
			if out := mustCerne(t, "context", id, "--dir", projDir); strings.Contains(out, "[c] N-0001") {
				t.Fatalf("not held:\n%s", out)
			}
			done := func() {
				f, err := store.LoadFeature(repoDir, id)
				if err != nil {
					t.Fatal(err)
				}
				f.State = domain.StateDone
				if err := store.SaveFeature(repoDir, f); err != nil {
					t.Fatal(err)
				}
				commitBackend(t, repoDir)
			}
			done()
			helped := []string{"note", "feedback", id, "--helped", "N-0001", "--dir", projDir}
			if out, err := execCerne(t, helped...); err == nil || !strings.Contains(err.Error()+out, "not shown to this card") {
				t.Fatalf("before it was opened: %v\n%s", err, out)
			}
			mustCerne(t, append(read, "--dir", projDir)...)
			var asked strings.Builder
			printCompleteQuestions(&asked, repoDir, projDir, id)
			if !strings.Contains(asked.String(), "N-0001  Rule 1  (read)") {
				t.Errorf("the question does not list it:\n%s", asked.String())
			}
			u, err := app.BuildCardUsage(filepath.Dir(repoDir), repoDir, projDir, id)
			if err != nil || u == nil {
				t.Fatalf("record: %v %v", u, err)
			}
			for _, n := range u.Shown {
				if n.ID == "N-0001" {
					t.Errorf("a held note is in the shown ones: %+v", u.Shown)
				}
			}
			mustCerne(t, helped...)
			feedback, err := app.NoteFeedback(repoDir, "N-0001")
			if err != nil || len(feedback) != 1 || feedback[0].Context != "search" || feedback[0].Helped != 1 {
				t.Errorf("feedback = %+v %v", feedback, err)
			}
		})
	}
}
