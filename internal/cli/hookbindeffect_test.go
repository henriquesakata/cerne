package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0566: the bind-work hook binds or marks only what the backend confirms
// the command did, in the project it ran in — never what the text of the
// command or of its output merely says.

var bindEffectIDRe = regexp.MustCompile(`\b[A-Z]-\d{4,}\b`)

// bindEffectProject is a project with a real backend, plus the cache dir the
// hook writes the ledger to.
func bindEffectProject(t *testing.T) (projDir, repoDir, cacheDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	return projDir, repoDir, filepath.Dir(repoDir)
}

// runBindWork feeds the hook one Bash call run from cwd and returns its stdout.
func runBindWork(t *testing.T, sess, cwd, command, stdout string) string {
	t.Helper()
	out, err := execCerneStdin(t, hookJSON(t, sess, cwd, "Bash",
		map[string]any{"command": command}, map[string]any{"stdout": stdout}), "hook", "bind-work")
	if err != nil {
		t.Fatalf("hook bind-work: %v\n%s", err, out)
	}
	return out
}

// ledgerOf is the entities the session was bound to (binds) or marked as the
// opener of (marks), in order.
func ledgerOf(t *testing.T, cacheDir, sess string, marks bool) []string {
	t.Helper()
	read := cost.ReadBinds
	if marks {
		read = cost.ReadMarks
	}
	all, err := read(cacheDir)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	var got []string
	for _, b := range all {
		if b.Session == sess {
			got = append(got, b.Entity)
		}
	}
	return got
}

// agedWork runs a real `cerne work start` and, when age > 0, moves its
// creation into the past. It returns the W- id and the command's output.
func agedWork(t *testing.T, projDir, repoDir, title string, age time.Duration) (id, out string) {
	t.Helper()
	out, err := execCerne(t, "work", "start", title, "--force", "--dir", projDir)
	if err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	id = regexp.MustCompile(`W-\d{4,}`).FindString(out)
	if age > 0 {
		w, err := store.LoadWork(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		w.CreatedAt = w.CreatedAt.Add(-age)
		if err := store.SaveWork(repoDir, w); err != nil {
			t.Fatal(err)
		}
		commitBackend(t, repoDir) // a later cerne run resyncs the clone
	}
	return id, out
}

// agedCard runs a real `cerne feature new` and, when age > 0, moves its
// creation into the past. It returns the card id and the command's output.
func agedCard(t *testing.T, projDir, repoDir, title string, age time.Duration) (id, out string) {
	t.Helper()
	out, err := execCerne(t, "feature", "new", title, "--context", "ctx", "--force", "--dir", projDir)
	if err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	id = bindEffectIDRe.FindString(out)
	if age > 0 {
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			t.Fatal(err)
		}
		f.CreatedAt = f.CreatedAt.Add(-age)
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
		commitBackend(t, repoDir) // a later cerne run resyncs the clone
	}
	return id, out
}

// inDevelopment puts feature id in the clone in development, creating it when
// missing; started > 0 appends its feature.started event that long ago, 0
// appends none.
func inDevelopment(t *testing.T, repoDir, id string, started time.Duration) {
	t.Helper()
	now := time.Now().UTC()
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		f = store.Feature{ID: id, Title: "Em desenvolvimento", CreatedAt: now.Add(-30 * 24 * time.Hour)}
	}
	f.State, f.UpdatedAt = domain.StateInDevelopment, now
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	if started == 0 {
		return
	}
	ev := domain.NewEvent(id, "feature.started", map[string]string{}, "local")
	ev.At = now.Add(-started)
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
}

// justNow is a feature.started "of the call": a second ago.
const justNow = time.Second

// startedNow is the backend a feature start leaves: each id in development,
// its feature.started a second ago. A hook test that feeds bind-work a start
// needs it, since the hook confirms the start in the clone (F-0566).
func startedNow(t *testing.T, repoDir string, ids ...string) {
	t.Helper()
	for _, id := range ids {
		inDevelopment(t, repoDir, id, justNow)
	}
}

// createdNow is the backend a card creation leaves: each id a candidate
// created now (F-0566).
func createdNow(t *testing.T, repoDir string, ids ...string) {
	t.Helper()
	now := time.Now().UTC()
	for _, id := range ids {
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Novo card", State: domain.StateCandidate, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
}

// F-0566 crit. 1: a cerne verb that only appears in the body of a heredoc is
// text — no bind, no opener mark, no "NOT bound" alarm — even when the output
// carries the line a real run prints for an entity the backend just created.
func TestHookBindEffectHeredocIsText(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	w, wOut := agedWork(t, projDir, repoDir, "Trabalho recem criado", 0)
	c, cOut := agedCard(t, projDir, repoDir, "Card recem criado", 0)
	for name, tc := range map[string]struct {
		command, stdout string
		marks           bool
	}{
		"work start in a heredoc":         {"cat <<'EOF' > nota.md\ncerne work start \"x\"\nEOF\ncat nota.md", "cerne work start \"x\"\n" + wOut, false},
		"work start in a <<- heredoc":     {"cat <<-EOF > s.sh\n\tcerne work start x\n\tEOF\necho ok", wOut, false},
		"feature new in a Go test":        {"cat > fx_test.go <<'EOF'\nfunc TestX(t *testing.T) {\ncerne feature new x --context y\n}\nEOF\ngo test ./...", cOut, true},
		"feature new in a python heredoc": {"python3 - <<EOF\ncerne feature new x\nEOF", cOut, true},
	} {
		t.Run(name, func(t *testing.T) {
			sess := "sess-heredoc-" + strings.ReplaceAll(name, " ", "-")
			out := runBindWork(t, sess, projDir, tc.command, tc.stdout)
			if got := ledgerOf(t, cacheDir, sess, tc.marks); len(got) != 0 {
				t.Fatalf("heredoc text recorded %v (work %s, card %s)", got, w, c)
			}
			if strings.Contains(out, "NOT bound") {
				t.Fatalf("false alarm on heredoc text:\n%s", out)
			}
		})
	}
}

// F-0566 crit. 2: a work start whose output names a W- the backend does not
// have, or created outside the call, binds nothing; the first W- the backend
// confirms as just created wins.
func TestHookBindEffectWorkConfirmedByBackend(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	old, _ := agedWork(t, projDir, repoDir, "Trabalho antigo", 48*time.Hour)
	fresh, _ := agedWork(t, projDir, repoDir, "Trabalho recem criado", 0)
	// F-0642 crit. 6: the warning needs an orphan of this machine in the window,
	// so the case that binds `fresh` runs last (it takes the orphan away).
	for _, tc := range []struct{ name, command, stdout, want string }{
		{"old work in the output", `cat antigo.log; cerne work start "x" > /dev/null`, old + " created (active) — Trabalho antigo", ""},
		{"unknown work", `cerne work start "x"`, "W-9999 created (active) — x", ""},
		{"old then fresh", `cat antigo.log; cerne work start "y"`, old + " created (active) — antigo\n" + fresh + " created (active) — y", fresh},
	} {
		name := tc.name
		t.Run(name, func(t *testing.T) {
			sess := "sess-work-" + strings.ReplaceAll(name, " ", "-")
			out := runBindWork(t, sess, projDir, tc.command, tc.stdout)
			got := strings.Join(ledgerOf(t, cacheDir, sess, false), ",")
			if got != tc.want {
				t.Fatalf("bound %q, want %q", got, tc.want)
			}
			if tc.want == "" && !strings.Contains(out, "NOT bound") {
				t.Fatalf("a run whose work did not reach the hook must say NOT bound:\n%s", out)
			}
		})
	}
}

// F-0566 crit. 3: a card-new whose output names a card the backend does not
// have, or created outside the call, records no opener mark.
func TestHookBindEffectCardConfirmedByBackend(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	old, _ := agedCard(t, projDir, repoDir, "Card antigo", 48*time.Hour)
	for name, stdout := range map[string]string{
		"old card":     old + " created (candidate) with its context seeded into the spec.",
		"unknown card": "F-0999 created (candidate) with its context seeded into the spec.",
	} {
		t.Run(name, func(t *testing.T) {
			sess := "sess-card-" + strings.ReplaceAll(name, " ", "-")
			runBindWork(t, sess, projDir, `cerne feature new "Novo" --context y > /dev/null; cat antigo.log`, stdout)
			if got := ledgerOf(t, cacheDir, sess, true); len(got) != 0 {
				t.Fatalf("marked %v as opened by this session", got)
			}
		})
	}
}

// F-0566 crit. 4: a feature start whose output was cut binds when the backend
// shows the feature entered development within the call.
func TestHookBindEffectTruncatedStartBinds(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	inDevelopment(t, repoDir, "F-0001", justNow)
	for name, stdout := range map[string]string{"empty": "", "last line": "Task package: cerne context F-0001"} {
		sess := "sess-tail-" + strings.ReplaceAll(name, " ", "-")
		runBindWork(t, sess, projDir, "cerne feature start F-0001 2>&1 | tail -1", stdout)
		if got := ledgerOf(t, cacheDir, sess, false); strings.Join(got, ",") != "F-0001" {
			t.Fatalf("%s: bound %v, want F-0001", name, got)
		}
	}
}

// F-0566 crit. 5: a feature start with no feature.started inside the call —
// refused, or started long before by another session — binds nothing, even
// when the output cites in_development.
func TestHookBindEffectStaleStartDoesNotBind(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	inDevelopment(t, repoDir, "F-0001", 72*time.Hour)
	inDevelopment(t, repoDir, "F-0002", 0)
	for name, tc := range map[string]struct{ command, stdout string }{
		"refused, error cites the state":   {"cerne feature start F-0001", "Error: invalid transition: F-0001 is in_development"},
		"truncated, started days ago":      {"cerne feature start F-0001 2>&1 | tail -1", ""},
		"in development, never started":    {"cerne feature start F-0002", "F-0002: approved → in_development"},
		"unknown feature, text says start": {"cerne feature start F-0009", "F-0009: approved → in_development"},
	} {
		t.Run(name, func(t *testing.T) {
			sess := "sess-stale-" + strings.ReplaceAll(name, " ", "-")
			runBindWork(t, sess, projDir, tc.command, tc.stdout)
			if got := ledgerOf(t, cacheDir, sess, false); len(got) != 0 {
				t.Fatalf("bound %v", got)
			}
		})
	}
}

// F-0566 crit. 6: a cd before the verb, or the verb's own --dir, that takes
// the command to another project binds and marks nothing in the session's —
// even when the session's project has a work and a card just created with the
// same ids.
func TestHookBindEffectOtherProjectRefused(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	otherDir := t.TempDir()
	if out, err := execInit(t, "--docs-language", "pt-BR", "--name", "outro", "--backend", newOrigin(t), "--dir", otherDir); err != nil {
		t.Fatalf("init other: %v\n%s", err, out)
	}
	_, wOut := agedWork(t, projDir, repoDir, "Trabalho recem criado", 0)
	_, cOut := agedCard(t, projDir, repoDir, "Card recem criado", 0)
	for name, tc := range map[string]struct {
		command, stdout string
		marks           bool
	}{
		"cd then work start":   {"cd " + otherDir + ` && cerne work start "y"`, wOut, false},
		"quoted cd":            {`cd "` + otherDir + `"; cerne work start "y"`, wOut, false},
		"work start --dir":     {`cerne work start "y" --dir ` + otherDir, wOut, false},
		"work start --dir=":    {`cerne work start "y" --dir="` + otherDir + `"`, wOut, false},
		"cd then feature new":  {"cd " + otherDir + ` && cerne feature new "y" --context z`, cOut, true},
		"cd to no project":     {"cd " + t.TempDir() + ` && cerne work start "y"`, wOut, false},
		"cd to a missing path": {`cd /nao/existe && cerne work start "y"`, wOut, false},
	} {
		t.Run(name, func(t *testing.T) {
			sess := "sess-other-" + strings.ReplaceAll(name, " ", "-")
			runBindWork(t, sess, projDir, tc.command, tc.stdout)
			if got := ledgerOf(t, cacheDir, sess, tc.marks); len(got) != 0 {
				t.Fatalf("recorded %v in the session's project for a run in another", got)
			}
		})
	}
}

// F-0566 crit. 7: a cd that stays in the session's project binds as without
// it; a cd whose target cannot be read leaves the decision to the backend.
func TestHookBindEffectSameProjectCdBinds(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	sub := filepath.Join(projDir, "internal", "cli")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	w, wOut := agedWork(t, projDir, repoDir, "Trabalho recem criado", 0)
	for name, command := range map[string]string{
		"cd to a subfolder":     "cd internal/cli && cerne work start \"y\"",
		"cd to the root":        `cd "` + projDir + `" && cerne work start "y"`,
		"cd to an absolute sub": "cd " + sub + "; cerne work start \"y\"",
		"--dir to the root":     `cerne work start "y" --dir ` + projDir,
		"cd to a variable":      `cd "$WT" && cerne work start "y"`,
	} {
		t.Run(name, func(t *testing.T) {
			sess := "sess-same-" + strings.ReplaceAll(name, " ", "-")
			runBindWork(t, sess, projDir, command, wOut)
			if got := ledgerOf(t, cacheDir, sess, false); strings.Join(got, ",") != w {
				t.Fatalf("bound %v, want %s", got, w)
			}
		})
	}
}

// F-0566 crit. 8: the happy paths — a real work start binds, a real card
// creation marks its opener (the real feature start is TestBindIndex…).
func TestHookBindEffectHappyPaths(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	w, wOut := agedWork(t, projDir, repoDir, "Trabalho recem criado", 0)
	runBindWork(t, "sess-happy-w", projDir, `cerne work start "Trabalho recem criado"`, wOut)
	if got := ledgerOf(t, cacheDir, "sess-happy-w", false); strings.Join(got, ",") != w {
		t.Fatalf("work start bound %v, want %s", got, w)
	}
	c, cOut := agedCard(t, projDir, repoDir, "Card recem criado", 0)
	runBindWork(t, "sess-happy-c", projDir, `cerne feature new "Card recem criado" --context ctx`, cOut)
	if got := ledgerOf(t, cacheDir, "sess-happy-c", true); strings.Join(got, ",") != c {
		t.Fatalf("card new marked %v, want %s", got, c)
	}
}

// F-0634 crit. 1: every card one shell call creates — in a chain or in a
// one-line loop — gets the session's opener mark, not only the first; a card
// the backend holds as created before the call gets none.
func TestBindWorkMarksEveryCardBornInCall(t *testing.T) {
	projDir, repoDir, cacheDir := bindEffectProject(t)
	createdNow(t, repoDir, "F-0901", "F-0902", "F-0903")
	old, _ := agedCard(t, projDir, repoDir, "Card antigo", 48*time.Hour)
	three := "F-0901 created (candidate) with its context seeded.\nF-0902 created (candidate) with its context seeded.\nF-0903 created (candidate) with its context seeded."
	for _, tc := range []struct {
		name, command, stdout string
		want                  []string
	}{
		{"chain", `cerne feature new "A" --context x && cerne feature new "B" --context x && cerne epic new "C" --context x`, three, []string{"F-0901", "F-0902", "F-0903"}},
		{"one-line loop", `for t in a b c; do cerne feature new "$t" --context x --origin agent; done`, three, []string{"F-0901", "F-0902", "F-0903"}},
		{"aged line", `cerne feature new "A" --context x; cerne feature new "B" --context x`, old + " created (candidate) x\nF-0901 created (candidate) x", []string{"F-0901"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess := "sess-born-" + strings.ReplaceAll(tc.name, " ", "-")
			runBindWork(t, sess, projDir, tc.command, tc.stdout)
			got := ledgerOf(t, cacheDir, sess, true)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("marks = %v, want %v", got, tc.want)
			}
		})
	}
}
