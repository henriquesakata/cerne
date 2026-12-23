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
)

// staleDraftInDocs is a pulled .docs/ whose copy of F-0001's doc was replaced
// by a draft taken from 'cerne show' before another session wrote "Theirs.".
func staleDraftInDocs(t *testing.T, state domain.FeatureState, doc string) (projDir, origin, repoDir, id, local string) {
	t.Helper()
	command := []string{"feature", "amend", "F-0001", "--doc", doc, "--reason", "r"}
	shared := "Shared."
	if doc == "result" {
		projDir, origin, repoDir, id, _ = implementedResultProject(t)
		command, shared = []string{"feature", "amend", id, "--reason", "r"}, "## Gauntlet"
	} else {
		projDir, origin, repoDir = setupProject(t)
		id = "F-0001"
		seedDocFeature(t, repoDir, id, state, realDoc(id, "Shared."), realDoc(id, "Shared."))
	}
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", "sess-me")
	shown := showDocOut(t, projDir, id, doc)
	t.Setenv("CERNE_SESSION", "sess-them")
	theirs := bodyFile(t, strings.Replace(shown, shared, "Theirs.\n\n"+shared, 1))
	if out, err := execCerne(t, append(command, "--file", theirs, "--dir", projDir)...); err != nil {
		t.Fatalf("theirs: %v\n%s", err, out)
	}
	t.Setenv("CERNE_SESSION", "sess-me")
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", id+"-*", doc+".md"))
	if len(matches) != 1 {
		t.Fatalf("materialized %s: %v", doc, matches)
	}
	mustWrite(t, matches[0], strings.Replace(shown, shared, "Mine.\n\n"+shared, 1))
	return projDir, origin, repoDir, id, matches[0]
}

func pushDocs(t *testing.T, projDir string, extra ...string) (string, error) {
	t.Helper()
	return execCerne(t, append([]string{"push", "--reason", "r", "--dir", projDir}, extra...)...)
}

func editFile(t *testing.T, path, old, new string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(body), old) {
		t.Fatalf("edit %q: %v\n%s", old, err, body)
	}
	mustWrite(t, path, strings.Replace(string(body), old, new, 1))
}

// B-0154
func TestPushRefusesADraftOfAnOldVersion(t *testing.T) {
	for doc, state := range map[string]domain.FeatureState{"spec": domain.StateInDevelopment, "plan": domain.StateInDevelopment, "result": domain.StateImplemented} {
		t.Run(doc, func(t *testing.T) {
			projDir, _, repoDir, id, local := staleDraftInDocs(t, state, doc)
			before := backendDoc(t, repoDir, id, doc)
			now := app.ContentHash([]byte(before))[:12]
			draft, err := os.ReadFile(local)
			if err != nil {
				t.Fatal(err)
			}
			out, err := pushDocs(t, projDir)
			if err == nil {
				t.Fatalf("the push took a draft of an old version:\n%s", backendDoc(t, repoDir, id, doc))
			}
			said := out + err.Error()
			for _, want := range []string{"- Theirs.", "session sess-the", "change the draft's cerne_base line to " + now} {
				if !strings.Contains(said, want) {
					t.Errorf("the refusal lacks %q:\n%s", want, said)
				}
			}
			// Neither way out is one of these: push has no --base, and this
			// pull already happened.
			for _, not := range []string{"--base", "Run 'cerne pull'"} {
				if strings.Contains(said, not) {
					t.Errorf("the refusal says %q:\n%s", not, said)
				}
			}
			if got := backendDoc(t, repoDir, id, doc); got != before {
				t.Fatalf("a refused push wrote:\n%s", got)
			}
			if got, _ := os.ReadFile(local); string(got) != string(draft) {
				t.Fatalf("a refused push changed the draft:\n%s", got)
			}

			editFile(t, local, "Mine.", "Theirs.\n\nMine.")
			if out, err := pushDocs(t, projDir); err != nil {
				t.Fatalf("with their line in the draft: %v\n%s", err, out)
			}
			if got := backendDoc(t, repoDir, id, doc); !strings.Contains(got, "Theirs.\n\nMine.") || strings.Contains(got, "cerne_base") {
				t.Fatalf("stored:\n%s", got)
			}
		})
	}
}

// B-0154
func TestPushReplacesTheTextOnPurpose(t *testing.T) {
	for name, edit := range map[string]func(draft, now string) string{
		"the line names the current version": func(draft, now string) string {
			base, _ := app.DraftBaseLine(draft)
			return strings.Replace(draft, base, now, 1)
		},
		"no line, as before": func(draft, _ string) string { return withoutBaseLine(draft) },
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir, id, local := staleDraftInDocs(t, domain.StateInDevelopment, "spec")
			draft, err := os.ReadFile(local)
			if err != nil {
				t.Fatal(err)
			}
			mustWrite(t, local, edit(string(draft), versionOf(t, repoDir)))
			if out, err := pushDocs(t, projDir); err != nil {
				t.Fatalf("push: %v\n%s", err, out)
			}
			if got := backendDoc(t, repoDir, id, "spec"); strings.Contains(got, "Theirs.") || !strings.Contains(got, "Mine.") {
				t.Fatalf("stored:\n%s", got)
			}
		})
	}
}

// The copy that was sent starts from what was sent: its old line must not hold
// back the next edit of it, by any session.
//
// B-0154
func TestPushTakesTheLineOutOfTheSentCopy(t *testing.T) {
	for doc, state := range map[string]domain.FeatureState{"spec": domain.StateInDevelopment, "result": domain.StateImplemented} {
		t.Run(doc, func(t *testing.T) {
			projDir, _, repoDir, id, local := staleDraftInDocs(t, state, doc)
			mustWrite(t, local, strings.Replace(showDocOut(t, projDir, id, doc), "Theirs.", "Theirs.\n\nMine.", 1))
			if out, err := pushDocs(t, projDir); err != nil {
				t.Fatalf("push: %v\n%s", err, out)
			}
			if got, _ := os.ReadFile(local); strings.Contains(string(got), "cerne_base") || !strings.Contains(string(got), "Mine.") {
				t.Fatalf("the sent copy:\n%s", got)
			}
			t.Setenv("CERNE_SESSION", "sess-next")
			editFile(t, local, "Mine.", "Next.")
			if out, err := pushDocs(t, projDir); err != nil {
				t.Fatalf("the next edit of the sent copy: %v\n%s", err, out)
			}
			if got := backendDoc(t, repoDir, id, doc); !strings.Contains(got, "Next.") {
				t.Fatalf("stored:\n%s", got)
			}
		})
	}
}

// A pull that brings the other version in takes over from the line: what is
// left of that version in the file is the writer's choice (B-0041).
//
// B-0154
func TestPushOfADraftReconciledByPull(t *testing.T) {
	for _, force := range []bool{false, true} {
		projDir, _, repoDir := setupProject(t)
		seedDocFeature(t, repoDir, "F-0001", domain.StateInDevelopment, realDoc("F-0001", "Shared."), realDoc("F-0001", "Plan."))
		t.Setenv("CERNE_ACTOR", "agent:m")
		t.Setenv("CERNE_SESSION", "sess-me")
		if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
			t.Fatalf("pull: %v\n%s", err, out)
		}
		matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001-*", "spec.md"))
		if len(matches) != 1 {
			t.Fatalf("materialized spec: %v", matches)
		}
		mustWrite(t, matches[0], strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Shared.", "Mine.", 1))
		theirs := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Shared.", "Theirs.", 1)
		t.Setenv("CERNE_SESSION", "sess-them")
		amendDoc(t, projDir, "F-0001", "spec", theirs, "r")
		t.Setenv("CERNE_SESSION", "sess-me")
		if out, err := execCerne(t, "pull", "--dir", projDir); !errors.Is(err, app.ErrConflict) {
			t.Fatalf("the pull should conflict: %v\n%s", err, out)
		}
		var extra []string
		if force {
			extra = []string{"--force"}
		} else if err := os.RemoveAll(filepath.Join(projDir, ".docs", ".conflicts")); err != nil {
			t.Fatal(err)
		}
		if out, err := pushDocs(t, projDir, extra...); err != nil {
			t.Fatalf("force %v: %v\n%s", force, err, out)
		}
		if got := backendDoc(t, repoDir, "F-0001", "spec"); !strings.Contains(got, "Mine.") || strings.Contains(got, "Theirs.") {
			t.Fatalf("force %v, stored:\n%s", force, got)
		}
	}
}

// A pull over a draft older than the copy .docs/ had proves nothing about what
// the draft lacks: the line stays, and so does the refusal.
//
// B-0154
func TestPullKeepsTheLineOfAnOlderDraft(t *testing.T) {
	projDir, origin, repoDir, id, local := staleDraftInDocs(t, domain.StateInDevelopment, "spec")
	// From another clone: a write of this project would move its snapshot.
	clone := filepath.Join(t.TempDir(), "clone")
	if err := gitback.Clone(origin, clone); err != nil {
		t.Fatal(err)
	}
	editFile(t, filepath.Join(clone, "content", "features", id, "spec.md"), "Pergunta ao juiz:", "Pergunta ao juiz, agora:")
	if _, err := gitback.CommitAndPush(clone, "a third edit"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	if got, _ := os.ReadFile(local); !strings.Contains(string(got), "agora:") || !strings.Contains(string(got), "cerne_base") {
		t.Fatalf("merged draft:\n%s", got)
	}
	before := backendDoc(t, repoDir, id, "spec")
	out, err := pushDocs(t, projDir)
	if err == nil || !strings.Contains(out+err.Error(), "- Theirs.") || backendDoc(t, repoDir, id, "spec") != before {
		t.Fatalf("push: %v\n%s", err, out)
	}
}

// B-0154
func TestPushRefusesABadBaseLine(t *testing.T) {
	projDir, _, repoDir, id, local := staleDraftInDocs(t, domain.StateInDevelopment, "spec")
	before := backendDoc(t, repoDir, id, "spec")
	editFile(t, local, "cerne_base: ", "cerne_base: x")
	for _, extra := range [][]string{nil, {"--dry-run"}} {
		out, err := pushDocs(t, projDir, extra...)
		if !errors.Is(err, errBadDraftBase) || !strings.Contains(err.Error(), "spec.md") {
			t.Errorf("%v: %v\n%s", extra, err, out)
		}
	}
	if backendDoc(t, repoDir, id, "spec") != before {
		t.Error("the spec changed")
	}
}

// The rule is the amend's (F-0714): what this session wrote after the draft
// holds nothing back.
//
// B-0154
func TestPushOfADraftSparesOwnWrites(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", domain.StateInDevelopment, realDoc("F-0001", "Shared."), realDoc("F-0001", "Plan."))
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", "sess-me")
	shown := showDocOut(t, projDir, "F-0001", "spec")
	amendDoc(t, projDir, "F-0001", "spec", strings.Replace(shown, "Shared.", "Shared.\n\nMine first.", 1), "r")
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001-*", "spec.md"))
	if len(matches) != 1 {
		t.Fatalf("materialized spec: %v", matches)
	}
	mustWrite(t, matches[0], strings.Replace(shown, "Shared.", "Mine.", 1))
	if out, err := pushDocs(t, projDir); err != nil {
		t.Fatalf("push: %v\n%s", err, out)
	}
	if got := backendDoc(t, repoDir, "F-0001", "spec"); !strings.Contains(got, "Mine.") || strings.Contains(got, "Mine first.") {
		t.Fatalf("stored:\n%s", got)
	}
}

// Only 'cerne show --doc' puts the line, and only in a feature document: in a
// note it is the writer's text.
//
// B-0154
func TestPushLeavesACerneBaseLineOfANote(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	rb(t, projDir, "note", "new", "Nota", "--file", bodyFile(t, "Texto da nota.\n"))
	rb(t, projDir, "pull")
	matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "notes", "N-0001-*.md"))
	if len(matches) != 1 {
		t.Fatalf("materialized note: %v", matches)
	}
	editFile(t, matches[0], "cerne_id: N-0001\n", "cerne_id: N-0001\ncerne_base: x\n")
	rb(t, projDir, "push")
	stored, err := os.ReadFile(filepath.Join(repoDir, "content", "notes", "N-0001.md"))
	if local, _ := os.ReadFile(matches[0]); err != nil || !strings.Contains(string(stored), "cerne_base: x") || string(local) != string(stored) {
		t.Fatalf("stored (%v):\n%s\nlocal:\n%s", err, stored, local)
	}
}
