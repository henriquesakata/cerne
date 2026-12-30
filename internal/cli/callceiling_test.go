package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// gitProcesses counts the git processes run while fn runs, not the ones git
// itself starts. git counts them, so a new exec of it cannot escape.
func gitProcesses(t *testing.T, fn func()) int {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GIT_TRACE2_EVENT", dir)
	fn()
	t.Setenv("GIT_TRACE2_EVENT", "0")
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		_, sid, _ := bytes.Cut(data, []byte(`"sid":"`))
		sid, _, _ = bytes.Cut(sid, []byte(`"`))
		if !bytes.Contains(sid, []byte("/")) {
			n++
		}
	}
	return n
}

// callCost is what a command may spend: git processes, network trips and whole
// builds of the search index.
type callCost struct{ git, trips, whole int }

// F-0805 crit. 6: the most each of these commands runs today. To change a
// ceiling on purpose, edit its number here and say why in the PR.
var callCeilings = []struct {
	name    string
	ceiling callCost
	// setup leaves the measured project ready and returns the command line.
	setup func(t *testing.T, projDir, repoDir string) []string
}{
	{"pull with nothing new", callCost{6, 1, 0}, func(t *testing.T, projDir, repoDir string) []string {
		return []string{"pull"}
	}},
	{"push of one document", callCost{14, 2, 0}, func(t *testing.T, projDir, repoDir string) []string {
		ceilingFeature(t, projDir, repoDir)
		spec := filepath.Join(projDir, ".docs", "current", "features", "F-0001-feature-a", "spec.md")
		body, err := os.ReadFile(spec)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(spec, append(body, "\nMais.\n"...), 0o644); err != nil {
			t.Fatal(err)
		}
		return []string{"push"}
	}},
	{"show", callCost{2, 1, 0}, func(t *testing.T, projDir, repoDir string) []string {
		ceilingFeature(t, projDir, repoDir)
		return []string{"show", "F-0001"}
	}},
	{"work log", callCost{14, 2, 0}, func(t *testing.T, projDir, repoDir string) []string {
		if out, err := execCerne(t, "work", "start", "Revisar o envio"); err != nil {
			t.Fatalf("work start: %v\n%s", err, out)
		}
		return []string{"work", "log", "W-0001", "nota"}
	}},
	{"gauntlet critic", callCost{32, 3, 0}, func(t *testing.T, projDir, repoDir string) []string {
		id := ceilingFeature(t, projDir, repoDir)
		writeBackendDoc(t, repoDir, "content/features/"+id+"/result.md", "---\ncerne_id: "+id+"\n---\n\n"+recordResultPT)
		commitBackend(t, repoDir)
		if out, err := execCerne(t, "pull"); err != nil {
			t.Fatalf("pull: %v\n%s", err, out)
		}
		return []string{"gauntlet", "critic", "F-0001", "--pass", "1", "--majors", "0", "--minors", "0"}
	}},
	{"feature complete", callCost{21, 2, 0}, func(t *testing.T, projDir, repoDir string) []string {
		id := ceilingFeature(t, projDir, repoDir)
		writeDoc(t, repoDir, id, "result.md", realDoc(id, "Entregue conforme o plano."))
		commitBackend(t, repoDir)
		// writeDoc drops the index; a real project has one.
		if out, err := execCerne(t, "pull"); err != nil {
			t.Fatalf("pull: %v\n%s", err, out)
		}
		return []string{"feature", "complete", id}
	}},
}

// ceilingFeature is a feature in development with .docs/ up to date.
func ceilingFeature(t *testing.T, projDir, repoDir string) string {
	t.Helper()
	id := startFeature(t, projDir, repoDir)
	if out, err := execCerne(t, "pull"); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	return id
}

func TestCallCeilings(t *testing.T) {
	for _, c := range callCeilings {
		t.Run(c.name, func(t *testing.T) {
			projDir, repoDir, last := measuredProject(t)
			args := c.setup(t, projDir, repoDir)
			// As a command run long after the last sync: whether a fetch is
			// elided must not depend on how fast the fixture was.
			gitback.ResetSyncMarks()
			var got callCost
			got.git = gitProcesses(t, func() {
				m := last(args...).Measures
				got.trips = m.Trips
				if m.Index != nil {
					got.whole = m.Index.Whole
				}
			})
			for _, n := range []struct {
				what     string
				got, max int
			}{
				{"git processes", got.git, c.ceiling.git},
				{"network trips", got.trips, c.ceiling.trips},
				{"whole index builds", got.whole, c.ceiling.whole},
			} {
				if n.got > n.max {
					t.Errorf("%s: %s rose from %d to %d. To change the ceiling on purpose, edit callCeilings in internal/cli/callceiling_test.go and say why in the PR.", c.name, n.what, n.max, n.got)
				}
			}
		})
	}
}
