package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

func backendDoc(t *testing.T, repoDir, id, doc string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoDir, "content", "features", id, doc+".md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// showDocOut is `cerne show id --doc doc`: the draft a writer starts from.
func showDocOut(t *testing.T, projDir, id, doc string) string {
	t.Helper()
	out, err := execCerne(t, "show", id, "--doc", doc, "--dir", projDir)
	if err != nil {
		t.Fatalf("show %s --doc %s: %v\n%s", id, doc, err, out)
	}
	return out
}

// currentBase is the version of the stored document, for a test that replaces
// a seeded text on purpose (F-0714 crit. 6).
func currentBase(t *testing.T, projDir, id, doc string) string {
	t.Helper()
	v, ok := app.DraftBaseLine(showDocOut(t, projDir, id, doc))
	if !ok {
		t.Fatalf("show %s --doc %s prints no cerne_base", id, doc)
	}
	return v
}

// F-0714 crit. 1
func TestDraftBaseShowPrintsTheVersion(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateImplemented, "---\ncerne_id: F-0001\ncerne_base: 000000000000\n---\n\n# Spec\n\nText.\n\n\n", realDoc("F-0001", "Plan."))
	writeDoc(t, repoDir, "F-0001", "result.md", realDoc("F-0001", "Result."))
	commitBackend(t, repoDir)
	for _, doc := range []string{"spec", "plan", "result"} {
		stored := backendDoc(t, repoDir, "F-0001", doc)
		out := showDocOut(t, projDir, "F-0001", doc)
		line := "cerne_base: " + app.ContentHash([]byte(stored))[:12] + "\n"
		if strings.Count(out, "cerne_base:") != 1 || !strings.Contains(out, "cerne_id: F-0001\n"+line) {
			t.Errorf("--doc %s: want one %q after cerne_id:\n%s", doc, line, out)
		}
		if doc != "spec" {
			if got := strings.Replace(out, line, "", 1); got != strings.TrimRight(stored, "\n")+"\n" {
				t.Errorf("--doc %s: the rest changed: %q", doc, got)
			}
		}
	}
	for _, args := range [][]string{{"--doc", "plan", "--json"}, {}, {"--all"}} {
		out, err := execCerne(t, append([]string{"show", "F-0001", "--dir", projDir}, args...)...)
		if err != nil || strings.Contains(out, "cerne_base: "+app.ContentHash([]byte(backendDoc(t, repoDir, "F-0001", "plan")))[:12]) {
			t.Errorf("show %v: err %v, output carries the line:\n%s", args, err, out)
		}
	}
	amendDoc(t, projDir, "F-0001", "plan", realDoc("F-0001", "Plan two."), "r")
	out, err := execCerne(t, "show", "F-0001", "--doc", "plan", "--rev", "1", "--dir", projDir)
	if err != nil || strings.Contains(out, "cerne_base") {
		t.Errorf("--rev: err %v\n%s", err, out)
	}
}

// F-0714 crit. 2
func TestDraftBaseShowOutputStoredByEveryPathLosesTheLine(t *testing.T) {
	projDir, _, repoDir := setupProject(t, "finance")
	clean := func(step, id, doc, want string) {
		t.Helper()
		got := backendDoc(t, repoDir, id, doc)
		if strings.Contains(got, "cerne_base") || !strings.Contains(got, want) {
			t.Fatalf("%s: stored %s/%s:\n%s", step, id, doc, got)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	born := "---\ncerne_id: F-0001\ncerne_base: 0123456789ab\n---\n\n## Problema\n\nNascimento.\n"
	run("feature", "new", "Boletos", "--module", "finance", "--file", bodyFile(t, born))
	clean("feature new", "F-0001", "spec", "Nascimento.")

	draft := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Nascimento.", "Nascimento.\nPelo verbo.", 1)
	run("feature", "spec", "F-0001", "--file", bodyFile(t, draft))
	clean("feature spec", "F-0001", "spec", "Pelo verbo.")

	chat := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Pelo verbo.", "Pelo verbo.\nPelo chat.", 1)
	if _, _, err := app.UpdateCandidateSpecBy(repoDir, projDir, "F-0001", chat, app.HumanAuthor()); err != nil {
		t.Fatal(err)
	}
	clean("chat", "F-0001", "spec", "Pelo chat.")

	seedDocFeature(t, repoDir, "F-0002", domain.StateInDevelopment, realDoc("F-0002", "Spec."), realDoc("F-0002", "Plan."))
	for _, doc := range []string{"spec", "plan"} {
		draft = strings.Replace(showDocOut(t, projDir, "F-0002", doc), ".\n", ".\nEmendado.\n", 1)
		run("feature", "amend", "F-0002", "--doc", doc, "--file", bodyFile(t, draft), "--reason", "r")
		clean("amend", "F-0002", doc, "Emendado.")
	}

	if err := app.SaveFeatureDoc(repoDir, projDir, "F-0001", "spec", strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Pelo verbo.", "Pelo editor.", 1)); err != nil {
		t.Fatal(err)
	}
	clean("editor", "F-0001", "spec", "Pelo editor.")

	run("pull")
	matches, err := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001-*", "spec.md"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("materialized spec: %v %v", matches, err)
	}
	mustWrite(t, matches[0], showDocOut(t, projDir, "F-0001", "spec"))
	if out := run("push", "--dry-run"); strings.Contains(out, "spec.md") {
		t.Errorf("a copy that differs only by the line counts as changed:\n%s", out)
	}
	mustWrite(t, matches[0], strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Pelo editor.", "Pelo push.", 1))
	run("push")
	clean("push", "F-0001", "spec", "Pelo push.")
}

// F-0714 crit. 2
func TestDraftBasePushAmendedResultAndLLMDraft(t *testing.T) {
	projDir, _, repoDir, id, resultPath := implementedResultProject(t)
	local, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatal(err)
	}
	draft := app.AddDraftBase(strings.Replace(string(local), "## ", "Emendado no push.\n\n## ", 1), local)
	mustWrite(t, resultPath, draft)
	if out, err := execCerne(t, "push", "--reason", "r", "--dir", projDir); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	if got := backendDoc(t, repoDir, id, "result"); strings.Contains(got, "cerne_base") || !strings.Contains(got, "Emendado no push.") {
		t.Fatalf("pushed result:\n%s", got)
	}

	if err := app.WriteStampedDraft(filepath.Join(t.TempDir(), "spec.md"), id, "spec", "x"); err == nil {
		t.Fatal("a too short draft is refused")
	}
	path := filepath.Join(t.TempDir(), "spec.md")
	body := "---\ncerne_id: " + id + "\ncerne_base: 0123456789ab\n---\n\n## Problema\n\n" + strings.Repeat("A sentence of the drafted spec. ", 12) + "\n"
	if err := app.WriteStampedDraft(path, id, "spec", body); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); strings.Contains(string(got), "cerne_base") {
		t.Fatalf("LLM draft keeps the line:\n%s", got)
	}
}

// draftBaseCLI is an in-development feature whose spec another session changed
// after this one took draft from 'cerne show'.
func draftBaseCLI(t *testing.T) (projDir, repoDir, draft string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateInDevelopment, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plan."))
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", "sess-me")
	draft = strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Spec.", "Spec.\nMine.", 1)
	theirWrite(t, projDir, "Theirs.")
	return projDir, repoDir, draft
}

// theirWrite adds line to F-0001's spec from another session.
func theirWrite(t *testing.T, projDir, line string) {
	t.Helper()
	body := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Spec.", "Spec.\n"+line, 1)
	t.Setenv("CERNE_SESSION", "sess-them")
	amendDoc(t, projDir, "F-0001", "spec", body, "r")
	t.Setenv("CERNE_SESSION", "sess-me")
}

func tryAmend(t *testing.T, projDir, file string, extra ...string) (string, error) {
	t.Helper()
	return execCerne(t, append([]string{"feature", "amend", "F-0001", "--doc", "spec", "--file", file, "--reason", "r", "--dir", projDir}, extra...)...)
}

func versionOf(t *testing.T, repoDir string) string {
	return app.ContentHash([]byte(backendDoc(t, repoDir, "F-0001", "spec")))[:12]
}

func withoutBaseLine(draft string) string {
	i := strings.Index(draft, "cerne_base:")
	return draft[:i] + draft[i+strings.Index(draft[i:], "\n")+1:]
}

// F-0714 crit. 3, 6, 8
func TestDraftBaseFlagAndLineOnTheCommand(t *testing.T) {
	projDir, repoDir, draft := draftBaseCLI(t)
	file := bodyFile(t, draft)

	_, err := tryAmend(t, projDir, file)
	if !errors.Is(err, app.ErrContentConflict) || !strings.Contains(err.Error(), "- Theirs.") {
		t.Fatalf("the draft's own line: %v", err)
	}
	// The command the refusal quotes runs once <file> is a path.
	quoted := quotedCmd.FindStringSubmatch(err.Error())
	if quoted == nil {
		t.Fatalf("no quoted command: %v", err)
	}
	args := strings.Fields(strings.TrimSuffix(quoted[1], " > <file>"))
	if out, err := execCerne(t, append(args, "--dir", projDir)...); err != nil || !strings.Contains(out, "Theirs.") {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}

	// The flag comes before the line, both ways.
	stale := withoutBaseLine(draft)
	if _, err := tryAmend(t, projDir, bodyFile(t, stale), "--base", "000000000000"); !errors.Is(err, app.ErrContentConflict) {
		t.Fatalf("a wrong --base: %v", err)
	}
	named := versionOf(t, repoDir)
	theirWrite(t, projDir, "Theirs again.")
	if _, err := tryAmend(t, projDir, file, "--base", named); !errors.Is(err, app.ErrContentConflict) || !strings.Contains(err.Error(), "- Theirs again.") {
		t.Fatalf("--base outdated by a write: %v", err)
	}
	if out, err := tryAmend(t, projDir, file, "--base", strings.ToUpper(versionOf(t, repoDir))); err != nil {
		t.Fatalf("--base of the current text: %v\n%s", err, out)
	}
}

// F-0714 crit. 3
func TestDraftBaseRefusesABadValue(t *testing.T) {
	projDir, repoDir, draft := draftBaseCLI(t)
	before := backendDoc(t, repoDir, "F-0001", "spec")
	for name, args := range map[string][]string{
		"short flag": {"--base", "0123456789a"},
		"not hex":    {"--base", "0123456789zz"},
		"empty flag": {"--base", ""},
		"short line": {"--file", bodyFile(t, strings.Replace(draft, "cerne_base: ", "cerne_base: x", 1))},
	} {
		for _, cmd := range [][]string{{"feature", "amend", "F-0001", "--doc", "spec", "--reason", "r"}, {"feature", "spec", "F-0001"}} {
			all := append(append(cmd, "--file", bodyFile(t, draft)), args...)
			_, err := execCerne(t, append(all, "--dir", projDir)...)
			if !errors.Is(err, errBadDraftBase) {
				t.Errorf("%s %v: %v", name, cmd[:2], err)
			}
		}
	}
	if backendDoc(t, repoDir, "F-0001", "spec") != before {
		t.Error("the spec changed")
	}
}

// F-0714 crit. 3, 8
func TestDraftBaseFromTheDocsCopy(t *testing.T) {
	for _, okf := range []bool{false, true} {
		projDir, _, repoDir := setupProject(t)
		seedDocFeature(t, repoDir, "F-0001", domain.StateInDevelopment, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plan."))
		t.Setenv("CERNE_ACTOR", "agent:m")
		t.Setenv("CERNE_SESSION", "sess-them")
		pull := []string{"pull", "--dir", projDir}
		if okf {
			pull = append(pull, "--okf")
		}
		if out, err := execCerne(t, pull...); err != nil {
			t.Fatalf("pull: %v\n%s", err, out)
		}
		matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001-*", "spec.md"))
		if len(matches) != 1 {
			t.Fatalf("materialized spec: %v", matches)
		}
		// The writes below come from another machine, which renews nothing
		// here (F-0805): the copy and its manifest go back to what was pulled.
		stale := readText(t, matches[0])
		manifest, err := project.LoadManifest(projDir)
		if err != nil {
			t.Fatal(err)
		}
		// The last write is this session's: without a base the draft would be taken.
		body := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Spec.", "Spec.\nMine later.", 1)
		amendDoc(t, projDir, "F-0001", "spec", body, "r")
		t.Setenv("CERNE_SESSION", "sess-them")
		theirs := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Spec.", "Spec.\nTheirs.", 1)
		t.Setenv("CERNE_SESSION", "sess-me")
		amendDoc(t, projDir, "F-0001", "spec", theirs, "r")
		t.Setenv("CERNE_SESSION", "sess-them")

		mustWrite(t, matches[0], stale)
		if err := project.SaveManifest(projDir, manifest); err != nil {
			t.Fatal(err)
		}
		_, err = tryAmend(t, projDir, matches[0])
		if !errors.Is(err, app.ErrContentConflict) {
			t.Fatalf("okf %v: %v", okf, err)
		}
		// Under OKF the .docs/ hash says nothing: the refusal is the no-base one.
		if got := strings.Contains(err.Error(), "does not say which version"); got != okf {
			t.Errorf("okf %v:\n%v", okf, err)
		}
	}
}

// F-0714 crit. 7, 9
func TestDraftBaseSpecCommandWarnsAndSparesTheChat(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateCandidate, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plan."))
	spec := func(body string) (string, error) {
		return execCerne(t, "feature", "spec", "F-0001", "--file", bodyFile(t, body), "--dir", projDir)
	}
	t.Setenv("CERNE_ACTOR", "agent:m")
	first := realDoc("F-0001", "First.")
	if _, err := spec(first); !errors.Is(err, app.ErrContentConflict) {
		t.Fatalf("over the seeded text, no base: %v", err)
	}
	if out, err := spec(strings.Replace(realDoc("F-0001", "Spec."), "Spec.", "Spec.\nSecond.", 1)); err != nil {
		t.Fatalf("keeping every line: %v\n%s", err, out)
	}
	out, err := spec(first)
	if err != nil || !strings.Contains(out, "spec updated") || !strings.HasSuffix(strings.SplitN(out, "spec updated", 2)[1], "\n") || !strings.Contains(out, "\nwarning: the draft does not say") {
		t.Fatalf("uncertain write: %v\n%s", err, out)
	}
	t.Setenv("CERNE_SESSION", "sess-me")
	if _, err := spec(realDoc("F-0001", "Mine.")); err != nil {
		t.Fatalf("one side has a session: %v", err)
	}
	t.Setenv("CERNE_SESSION", "sess-them")
	if _, err := spec(first); !errors.Is(err, app.ErrContentConflict) {
		t.Fatalf("another session: %v", err)
	}
	t.Setenv("CERNE_ORIGIN", "chat")
	if out, err := spec(first); err != nil {
		t.Fatalf("the chat writes as before: %v\n%s", err, out)
	}
}

// F-0714 crit. 7, 8
func TestDraftBaseAmendResultOnTheCommand(t *testing.T) {
	projDir, _, repoDir, id, _ := implementedResultProject(t)
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", "sess-me")
	draft := showDocOut(t, projDir, id, "result")
	t.Setenv("CERNE_SESSION", "sess-them")
	out, err := execCerne(t, "feature", "amend", id, "--file", bodyFile(t, strings.Replace(draft, "Entregue;", "Entregue;\n\nDeles.\n\n", 1)), "--reason", "r", "--dir", projDir)
	if err != nil {
		t.Fatalf("theirs: %v\n%s", err, out)
	}
	t.Setenv("CERNE_SESSION", "sess-me")
	_, err = execCerne(t, "feature", "amend", id, "--file", bodyFile(t, strings.Replace(draft, "Entregue;", "Meu;", 1)), "--reason", "r", "--dir", projDir)
	if !errors.Is(err, app.ErrContentConflict) || strings.Contains(backendResult(t, repoDir, id), "Meu;") {
		t.Fatalf("mine over theirs: %v", err)
	}
}

// F-0714 crit. 11
func TestDraftBaseHelpAndLifecycleExplainTheRefusal(t *testing.T) {
	for _, args := range [][]string{{"feature", "spec", "--help"}, {"feature", "amend", "--help"}} {
		out, err := execCerne(t, args...)
		if err != nil || !strings.Contains(out, "would erase what someone else wrote") || !strings.Contains(out, "--base") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	doc, err := os.ReadFile(filepath.Join("..", "..", "skills", "cerne-authoring", "reference", "lifecycle.md"))
	if err != nil || !strings.Contains(string(doc), "An old draft never erases another writer's text") || !strings.Contains(string(doc), "--base <current version>") {
		t.Errorf("lifecycle.md: %v", err)
	}
}

// After a conflicting pull the manifest holds the other writer's hash while the
// .docs/ file is still the old draft: it says nothing until it is reconciled.
//
// A copy already equal to the stored document writes nothing and is not refused
// (crit. 10), stash or not.
//
// F-0714 crit. 3, 10
func TestDraftBaseUnreconciledDocsCopy(t *testing.T) {
	for _, tc := range []struct {
		name, id, doc string
		state         domain.FeatureState
		command       []string
	}{
		{"feature spec", "F-0001", "spec", domain.StateApproved, []string{"feature", "spec", "F-0001"}},
		{"amend spec", "F-0001", "spec", domain.StateInDevelopment, []string{"feature", "amend", "F-0001", "--doc", "spec", "--reason", "r"}},
		{"amend plan", "F-0001", "plan", domain.StateInDevelopment, []string{"feature", "amend", "F-0001", "--doc", "plan", "--reason", "r"}},
		{"amend result", "F-0001", "result", domain.StateImplemented, []string{"feature", "amend", "F-0001", "--reason", "r"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var projDir, origin, repoDir, shared string
			if tc.doc == "result" {
				projDir, origin, repoDir, _, _ = implementedResultProject(t)
				shared = "critério 2 provado."
			} else {
				projDir, origin, repoDir = setupProject(t)
				seedDocFeature(t, repoDir, "F-0001", tc.state, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plan."))
				shared = map[string]string{"spec": "Spec.", "plan": "Plan."}[tc.doc]
			}
			theirs := "Deles: " + shared
			run := func(args ...string) (string, error) {
				return execCerne(t, append(args, "--dir", projDir)...)
			}
			if out, err := run("pull"); err != nil {
				t.Fatalf("pull: %v\n%s", err, out)
			}
			matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", tc.id+"-*", tc.doc+".md"))
			if len(matches) != 1 {
				t.Fatalf("materialized %s: %v", tc.doc, matches)
			}
			local := matches[0]
			edit := func(old, new string) {
				body, err := os.ReadFile(local)
				if err != nil || !strings.Contains(string(body), old) {
					t.Fatalf("edit %q: %v\n%s", old, err, body)
				}
				mustWrite(t, local, strings.Replace(string(body), old, new, 1))
			}
			t.Setenv("CERNE_ACTOR", "agent:m")
			t.Setenv("CERNE_SESSION", "sess-a")
			edit(shared, shared+" Meu.")

			t.Setenv("CERNE_SESSION", "sess-b")
			other := strings.Replace(showDocOut(t, projDir, tc.id, tc.doc), shared, theirs, 1)
			if out, err := run(append(tc.command, "--file", bodyFile(t, other))...); err != nil {
				t.Fatalf("theirs: %v\n%s", err, out)
			}
			// A write sends a Ready or approved card's document on: keep the state.
			after := backendDoc(t, repoDir, tc.id, tc.doc)
			mine := append(tc.command, "--file", local)

			t.Setenv("CERNE_SESSION", "sess-a")
			if _, err := run(mine...); !errors.Is(err, app.ErrContentConflict) {
				t.Fatalf("before the pull: %v", err)
			}
			rel, _ := filepath.Rel(filepath.Join(projDir, ".docs"), local)
			stash := filepath.Join(projDir, ".docs", ".conflicts", rel)
			for _, pull := range []string{"conflicting pull", "second pull"} {
				if out, err := run("pull"); err != nil && !strings.Contains(err.Error(), "in conflict on pull") {
					t.Fatalf("%s: %v\n%s", pull, err, out)
				}
				if _, err := os.Stat(stash); err != nil {
					t.Fatalf("%s: no stash: %v", pull, err)
				}
				_, err := run(mine...)
				if !errors.Is(err, errUnreconciledConflict) || !strings.Contains(err.Error(), ".docs/.conflicts/"+filepath.ToSlash(rel)) {
					t.Fatalf("%s: err = %v", pull, err)
				}
				if got := backendDoc(t, repoDir, tc.id, tc.doc); got != after {
					t.Fatalf("%s: the backend changed:\n%s", pull, got)
				}
			}

			old, err := os.ReadFile(local)
			if err != nil {
				t.Fatal(err)
			}
			head, _ := gitback.HeadSHA(origin)
			mustWrite(t, local, after)
			if out, err := run(mine...); err != nil {
				t.Fatalf("equal to the stored text, stash in place: %v\n%s", err, out)
			}
			if h, _ := gitback.HeadSHA(origin); h != head {
				t.Fatalf("an equal draft moved the backend: %s -> %s", head, h)
			}
			mustWrite(t, local, string(old))

			edit(shared+" Meu.", theirs+" Meu.")
			if err := os.Remove(stash); err != nil {
				t.Fatal(err)
			}
			if out, err := run(mine...); err != nil {
				t.Fatalf("reconciled: %v\n%s", err, out)
			}
			if got := backendDoc(t, repoDir, tc.id, tc.doc); !strings.Contains(got, theirs+" Meu.") {
				t.Fatalf("stored:\n%s", got)
			}
		})
	}
}

// The draft's text and its cerne_base come from one read: the clone may move
// between two.
//
// F-0714 crit. 1
func TestDraftBaseShowReadsTheDocumentOnce(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateInDevelopment, realDoc("F-0001", "Old text."), realDoc("F-0001", "Plan."))
	path := filepath.Join(repoDir, "content", "features", "F-0001", "spec.md")
	read := readDocFile
	t.Cleanup(func() { readDocFile = read })
	moved := false
	readDocFile = func(p string) ([]byte, error) {
		data, err := read(p)
		if !moved && strings.HasSuffix(p, filepath.Join("F-0001", "spec.md")) {
			moved = true
			mustWrite(t, path, realDoc("F-0001", "New text."))
		}
		return data, err
	}
	out := showDocOut(t, projDir, "F-0001", "spec")
	base, _ := app.DraftBaseLine(out)
	printed := strings.Replace(out, "cerne_base: "+base+"\n", "", 1)
	if !moved || !strings.HasPrefix(app.ContentHash([]byte(printed)), base) {
		t.Fatalf("cerne_base %s is not the version of the printed text:\n%s", base, out)
	}
}
