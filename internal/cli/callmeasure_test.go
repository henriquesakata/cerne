package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/version"
)

// measuredProject is a project on a committed backend whose docs.lock one pull
// created (N-0250); its cwd is the project. It returns a reader of the call
// log's last line.
func measuredProject(t *testing.T) (projDir, repoDir string, last func(args ...string) app.CallRecord) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	t.Chdir(projDir)
	gitIn(t, projDir, "init", "-q") // a real project is a repository
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "pull"); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	return projDir, repoDir, func(args ...string) app.CallRecord {
		t.Helper()
		if _, errOut, err := execRecorded(t, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errOut)
		}
		got := callLog(t, filepath.Dir(repoDir))
		c := got[len(got)-1]
		if c.Measures == nil || c.Version != version.Short() {
			t.Fatalf("%v: line = %+v, want measures and the version", args, c)
		}
		return c
	}
}

func effect(p *bool) string {
	switch {
	case p == nil:
		return "not measured"
	case *p:
		return "no effect"
	}
	return "effect"
}

// F-0805 crit. 2: the line says the version, the CPU, the trips, the phases
// (pull and push included), the index work and whether the command had effect;
// what was not measured is absent.
func TestCallLineMeasures(t *testing.T) {
	projDir, _, last := measuredProject(t)

	pull := last("pull").Measures
	if pull.CPUMs == nil || pull.Trips != 1 || pull.Index == nil || pull.Index.Whole != 0 || effect(pull.NoEffect) != "no effect" {
		t.Errorf("pull with nothing new: %+v (index %+v, %s)", pull, pull.Index, effect(pull.NoEffect))
	}
	for _, phase := range []string{"lock_wait", "fetch", "reset", "materialize", "index"} {
		if _, ok := pull.Phases[phase]; !ok {
			t.Errorf("pull phases = %v, lack %s", pull.Phases, phase)
		}
	}
	if m := last("push").Measures; effect(m.NoEffect) != "no effect" {
		t.Errorf("push with nothing to send: %s", effect(m.NoEffect))
	}

	if out, err := execCerne(t, "feature", "new", "Alpha", "--context", "ctx"); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	if m := last("pull").Measures; effect(m.NoEffect) != "effect" {
		t.Errorf("pull that brings a document a write of this session made: %s", effect(m.NoEffect))
	}
	spec := filepath.Join(projDir, ".docs", "current", "features", "F-0001-alpha", "spec.md")
	body, err := os.ReadFile(spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spec, append(body, "\nMore.\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	push := last("push").Measures
	if effect(push.NoEffect) != "effect" || push.Trips < 1 {
		t.Errorf("push of one document: %+v, %s", push, effect(push.NoEffect))
	}
	for _, phase := range []string{"lock_wait", "commit", "push", "snapshot"} {
		if _, ok := push.Phases[phase]; !ok {
			t.Errorf("push phases = %v, lack %s", push.Phases, phase)
		}
	}

	show := last("show", "F-0001").Measures
	if show.Trips != 0 || show.Index != nil || show.NoEffect != nil || show.Phases != nil {
		t.Errorf("show: %+v, want no trip, index, effect nor phase", show)
	}
}

// F-0805 crit. 2: a pull that writes a document of .docs/ again had an effect,
// though the backend has nothing new.
func TestPullThatRestoresADocumentHasEffect(t *testing.T) {
	projDir, _, last := measuredProject(t)
	if out, err := execCerne(t, "feature", "new", "Alpha", "--context", "ctx"); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	last("pull")
	spec := filepath.Join(projDir, ".docs", "current", "features", "F-0001-alpha", "spec.md")
	for _, step := range []struct {
		name  string
		write func() error
		args  []string
		want  string
	}{
		{"nothing touched, --force", func() error { return nil }, []string{"--force"}, "no effect"},
		{"document deleted", func() error { return os.Remove(spec) }, nil, "effect"},
		{"document edited and kept", func() error { return os.WriteFile(spec, []byte("# Mine\n"), 0o644) }, nil, "no effect"},
		{"edit thrown away by --force", func() error { return nil }, []string{"--force"}, "effect"},
	} {
		if err := step.write(); err != nil {
			t.Fatal(err)
		}
		if m := last(append([]string{"pull"}, step.args...)...).Measures; effect(m.NoEffect) != step.want {
			t.Errorf("%s: %s, want %s", step.name, effect(m.NoEffect), step.want)
		}
	}
}

// F-0805 crit. 2: no field of the line carries an id, an argument or a text.
func TestCallLineCarriesNoArgument(t *testing.T) {
	_, repoDir, last := measuredProject(t)
	if out, err := execCerne(t, "feature", "new", "Alpha", "--context", "ctx"); err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	cache := filepath.Dir(repoDir)
	if err := os.Remove(filepath.Join(cache, "calllog.ndjson")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	last("show", "F-0001", "--doc", "spec")
	last("search", "SECRETTEXT F-0001")
	last("work", "start", "SECRETTEXT about F-0001", "--ref", "F-0001")
	last("work", "log", "W-0001", "SECRETTEXT F-0001")
	raw, err := os.ReadFile(filepath.Join(cache, "calllog.ndjson"))
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"SECRET", "F-0001", "W-0001", "Alpha"} {
		if strings.Contains(string(raw), word) {
			t.Errorf("the log carries %q:\n%s", word, raw)
		}
	}
}
