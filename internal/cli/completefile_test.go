package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// completeFileProject is an in-development F-0001 whose result this machine
// pulled, seen by session sess-me.
func completeFileProject(t *testing.T, spec string, pull ...string) (projDir, origin, repoDir string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t)
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", "sess-me")
	seedDocFeature(t, repoDir, "F-0001", domain.StateInDevelopment, realDoc("F-0001", spec), realDoc("F-0001", "Plan."))
	// Every card cerne makes has its creation in the log; the stamp reads its
	// phases from there, before the transition writes anything (F-0805).
	if err := store.AppendEvent(repoDir, domain.NewEvent("F-0001", "feature.created", nil, "agent")); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	// written by this session, so a file that names no version may replace it
	if err := app.SaveFeatureDoc(repoDir, projDir, "F-0001", "result", realDoc("F-0001", "Result stored.")); err != nil {
		t.Fatal(err)
	}
	execCerneOK(t, append([]string{"pull", "--dir", projDir}, pull...)...)
	return projDir, origin, repoDir
}

func localResult(projDir string) string {
	m, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001-*", "result.md"))
	if len(m) != 1 {
		return ""
	}
	return m[0]
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// docsBytes is every byte of .docs/ and docs.lock, the manifest included.
func docsBytes(t *testing.T, projDir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(filepath.Join(projDir, ".docs"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b.WriteString(p + "\n" + readText(t, p))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String() + readText(t, filepath.Join(projDir, "docs.lock"))
}

func runCompleteFile(t *testing.T, projDir, file string, extra ...string) (string, error) {
	t.Helper()
	return execCerne(t, append([]string{"feature", "complete", "F-0001", "--file", file, "--dir", projDir}, extra...)...)
}

func assertCompletedWith(t *testing.T, projDir, repoDir, want string) {
	t.Helper()
	if f, err := store.LoadFeature(repoDir, "F-0001"); err != nil || f.State != domain.StateImplemented {
		t.Fatalf("state = %v, %v", f.State, err)
	}
	stored := backendDoc(t, repoDir, "F-0001", "result")
	if !strings.Contains(stored, want) {
		t.Fatalf("backend result lacks %q:\n%s", want, stored)
	}
}

// F-0770 crit. 1, 3: one command stores the file, completes with today's
// output, and leaves the .docs/ copy equal to the backend, stamp included.
func TestCompleteFileCompletesWithTheFileText(t *testing.T) {
	projDir, origin, repoDir := completeFileProject(t, "Spec.")
	costSessions(t, repoDir)

	out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Result from the file.")))
	if err != nil {
		t.Fatalf("complete --file: %v\n%s", err, out)
	}
	for _, want := range []string{"F-0001: in_development → implemented", "cost stamped:", "Next step:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	assertCompletedWith(t, projDir, repoDir, "Result from the file.")
	if head, originHead := headOf(t, repoDir), headOf(t, origin); head != originHead {
		t.Errorf("head %s, origin %s", head, originHead)
	}
	if got, want := readText(t, localResult(projDir)), backendDoc(t, repoDir, "F-0001", "result"); got != want {
		t.Errorf("local copy differs from the backend:\n%q\n%q", got, want)
	}
	if push := execCerneOKOut(t, "push", "--dir", projDir); !strings.Contains(push, "Nothing to send.") {
		t.Errorf("push after complete --file:\n%s", push)
	}
}

func headOf(t *testing.T, dir string) string {
	t.Helper()
	sha, err := gitback.HeadSHA(dir)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// F-0770 crit. 2, 3: a refusal lists everything and writes nothing: backend
// commit, every byte of .docs/ and no writer mark.
func TestCompleteFileRefusalWritesNothing(t *testing.T) {
	projDir, origin, repoDir := completeFileProject(t, "## Objetivo e critérios de aceitação\n\n1. um\n2. dois")
	mustWrite(t, filepath.Join(projDir, "a_test.go"), "package x\n// F-0001 crit. 1\n")
	ev := domain.NewEvent("F-0001", "feature.started", nil, "agent")
	ev.At = time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC) // after the criterion-test rule
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	head, docs, result := headOf(t, origin), docsBytes(t, projDir), backendDoc(t, repoDir, "F-0001", "result")
	marksBefore, err := cost.ReadMarks(filepath.Dir(repoDir))
	if err != nil {
		t.Fatal(err)
	}

	_, err = runCompleteFile(t, projDir, bodyFile(t, "# Result\n\nNo proof here.\n"))
	for _, sentinel := range []error{app.ErrResultIncomplete, app.ErrCriterionTestMissing} {
		if !errors.Is(err, sentinel) {
			t.Errorf("err does not match %v:\n%v", sentinel, err)
		}
	}
	for _, want := range []string{"2 problems", "criterion(s) 2 (", "Gauntlet", "F-0001 crit. N"} { // F-0795: criterion 1 is marked, it owes no line
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("refusal lacks %q:\n%v", want, err)
		}
	}
	if got := headOf(t, origin); got != head {
		t.Errorf("backend moved %s -> %s", head, got)
	}
	if got := backendDoc(t, repoDir, "F-0001", "result"); got != result {
		t.Errorf("backend result changed:\n%s", got)
	}
	if got := docsBytes(t, projDir); got != docs {
		t.Error(".docs/ or docs.lock changed on a refusal")
	}
	if marks, err := cost.ReadMarks(filepath.Dir(repoDir)); err != nil || len(marks) != len(marksBefore) {
		t.Errorf("writer marks on a refusal: %v, %v", marks, err)
	}
}

// F-0770 crit. 3: an unsent edit of the .docs/ copy that differs from the file
// refuses first; the edited copy itself, given as the file, completes.
func TestCompleteFileUnsentLocalEdit(t *testing.T) {
	projDir, origin, repoDir := completeFileProject(t, "Spec.")
	local := localResult(projDir)
	mustWrite(t, local, strings.Replace(readText(t, local), "Result stored.", "Result edited here.", 1))
	head, docs := headOf(t, origin), docsBytes(t, projDir)

	_, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Result from the file.")))
	if !errors.Is(err, errUnsentResultEdit) || !strings.Contains(err.Error(), ".docs/current/features/F-0001-") {
		t.Fatalf("err = %v, want errUnsentResultEdit naming the copy", err)
	}
	if headOf(t, origin) != head || docsBytes(t, projDir) != docs {
		t.Error("a refusal wrote something")
	}

	if out, err := runCompleteFile(t, projDir, local); err != nil {
		t.Fatalf("the edited copy as the file: %v\n%s", err, out)
	}
	assertCompletedWith(t, projDir, repoDir, "Result edited here.")
}

// theirResult stores a result written by another session.
func theirResult(t *testing.T, projDir, repoDir string) {
	t.Helper()
	t.Setenv("CERNE_SESSION", "sess-them")
	body := strings.Replace(backendDoc(t, repoDir, "F-0001", "result"), "Result stored.", "Result stored.\nTheirs.", 1)
	if err := app.SaveFeatureDoc(repoDir, projDir, "F-0001", "result", body); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_SESSION", "sess-me")
}

// F-0770 crit. 5: what another session wrote refuses the file and shows the
// lines; --base and --merge naming the current version pass.
func TestCompleteFileRefusesToEraseAnotherSession(t *testing.T) {
	for _, flag := range []string{"--base", "--merge"} {
		t.Run(flag, func(t *testing.T) {
			projDir, origin, repoDir := completeFileProject(t, "Spec.")
			local := localResult(projDir)
			theirResult(t, projDir, repoDir)
			mine := bodyFile(t, strings.Replace(readText(t, local), "# Título", "# Título\n\nMine.", 1))
			head := headOf(t, origin)

			_, err := runCompleteFile(t, projDir, mine)
			if !errors.Is(err, app.ErrContentConflict) || !strings.Contains(err.Error(), "- Theirs.") {
				t.Fatalf("err = %v, want ErrContentConflict showing the line", err)
			}
			if headOf(t, origin) != head {
				t.Error("a refusal wrote something")
			}
			current := app.ContentHash([]byte(backendDoc(t, repoDir, "F-0001", "result")))[:12]
			if flag == "--merge" {
				// the merge starts from the version the draft names
				mine = local
				mustWrite(t, local, strings.Replace(readText(t, local), "# Título", "# Título\n\nMine.", 1))
			}
			out, err := runCompleteFile(t, projDir, mine, flag, current)
			if err != nil {
				t.Fatalf("%s: %v\n%s", flag, err, out)
			}
			assertCompletedWith(t, projDir, repoDir, "Mine.")
			if flag == "--merge" {
				assertCompletedWith(t, projDir, repoDir, "Theirs.")
				if !strings.Contains(out, "merged with version "+current) {
					t.Errorf("output does not say what the merge brought:\n%s", out)
				}
			}
		})
	}
}

// F-0770 crit. 5: this session's own write, and the untouched template, do not
// refuse a file that names no version.
func TestCompleteFileOwnDraftAndTemplatePass(t *testing.T) {
	t.Run("own write", func(t *testing.T) {
		projDir, _, repoDir := completeFileProject(t, "Spec.")
		if err := app.SaveFeatureDoc(repoDir, projDir, "F-0001", "result", realDoc("F-0001", "My own draft.")); err != nil {
			t.Fatal(err)
		}
		if out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Final."))); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		assertCompletedWith(t, projDir, repoDir, "Final.")
	})
	t.Run("template", func(t *testing.T) {
		projDir, _, repoDir := setupProject(t)
		t.Setenv("CERNE_ACTOR", "agent:m")
		seedDocFeature(t, repoDir, "F-0001", domain.StateApproved, realDoc("F-0001", "Spec."), realDoc("F-0001", "Plan."))
		execCerneOK(t, "feature", "start", "F-0001", "--dir", projDir)
		if out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Final."))); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		assertCompletedWith(t, projDir, repoDir, "Final.")
	})
}

// F-0770 crit. 1, 3: under OKF the copy takes the projected form, and the next
// push has nothing to send.
func TestCompleteFileUnderOKF(t *testing.T) {
	projDir, _, repoDir := completeFileProject(t, "Spec.", "--okf=true")
	out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Result from the file.")))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	assertCompletedWith(t, projDir, repoDir, "Result from the file.")
	if got := readText(t, localResult(projDir)); !strings.Contains(got, "type: result") || !strings.Contains(got, "Result from the file.") {
		t.Errorf("local copy is not the OKF form of the file:\n%s", got)
	}
	if push := execCerneOKOut(t, "push", "--dir", projDir); !strings.Contains(push, "Nothing to send.") {
		t.Errorf("push:\n%s", push)
	}
}

// F-0770 crit. 1: --base and --merge go with --file only.
func TestCompleteFileFlagsNeedTheFile(t *testing.T) {
	projDir, _, _ := completeFileProject(t, "Spec.")
	for _, flag := range []string{"--base", "--merge"} {
		_, err := execCerne(t, "feature", "complete", "F-0001", flag, "0123456789ab", "--dir", projDir)
		if err == nil || !strings.Contains(err.Error(), "--file") {
			t.Errorf("%s alone: err = %v", flag, err)
		}
	}
}

const fixCommit = "https://example.com/o/r/commit/0123456789abcdef"

// deliveredThenSentBack completes F-0001 with a file, with the delivery block
// and the cost stamp cerne writes, and sends the card back.
func deliveredThenSentBack(t *testing.T) (projDir, repoDir, file string) {
	t.Helper()
	projDir, _, repoDir = completeFileProject(t, "Spec.")
	costSessions(t, repoDir)
	file = bodyFile(t, realDoc("F-0001", "Result from the file."))
	if out, err := runCompleteFile(t, projDir, file, "--commit", fixCommit); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := backendDoc(t, repoDir, "F-0001", "result"); !strings.Contains(got, "## Entrega") || !strings.Contains(got, "## Custo") {
		t.Fatalf("fixture: no stamped blocks:\n%s", got)
	}
	execCerneOKOut(t, "feature", "revert", "F-0001", "--reason", "button missing", "--dir", projDir)
	return projDir, repoDir, file
}

// F-0770 crit. 2: what cerne stamped in the stored result is no rewrite: the
// same file is still the result that was sent back.
func TestCompleteFileSentBackSameFile(t *testing.T) {
	for _, base := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "base"}[base], func(t *testing.T) {
			projDir, repoDir, file := deliveredThenSentBack(t)
			var extra []string
			if base {
				extra = []string{"--base", app.ContentHash([]byte(backendDoc(t, repoDir, "F-0001", "result")))[:12]}
			}
			_, err := runCompleteFile(t, projDir, file, extra...)
			if !errors.Is(err, app.ErrSentBackResultUnchanged) {
				t.Fatalf("err = %v, want ErrSentBackResultUnchanged", err)
			}
			if !strings.Contains(err.Error(), "record the adjustment in the result in the file you passed with --file\n") {
				t.Errorf("sentence: %v", err)
			}
		})
	}
}

// F-0770 crit. 5: cerne's own stamp is nobody's text: the corrected file goes
// through, keeping the stored cost and delivery blocks over its own.
func TestCompleteFileSentBackCorrected(t *testing.T) {
	projDir, repoDir, _ := deliveredThenSentBack(t)
	stored := backendDoc(t, repoDir, "F-0001", "result")
	custo := stored[strings.Index(stored, "## Custo"):]
	fixed := realDoc("F-0001", "Result corrected.\n\n```\n## Custo\nquoted\n```") + "\n## Custo\n\nInvented, lower.\n"

	if out, err := runCompleteFile(t, projDir, bodyFile(t, fixed)); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	assertCompletedWith(t, projDir, repoDir, "Result corrected.")
	got := backendDoc(t, repoDir, "F-0001", "result")
	for _, want := range []string{strings.TrimSpace(custo), "```\n## Custo\nquoted\n```", "## Entrega", fixCommit} {
		if !strings.Contains(got, want) {
			t.Errorf("result lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Invented, lower.") {
		t.Errorf("the file's cost block replaced the stored one:\n%s", got)
	}
}

// F-0770 crit. 5: a result pushed before a complete that stamped the delivery
// takes a corrected file too.
func TestCompleteFileAfterAPlainComplete(t *testing.T) {
	projDir, _, repoDir := completeFileProject(t, "Spec.")
	execCerneOKOut(t, "feature", "complete", "F-0001", "--commit", fixCommit, "--no-stamp", "--dir", projDir)
	execCerneOKOut(t, "feature", "revert", "F-0001", "--reason", "button missing", "--dir", projDir)

	if out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Result corrected."))); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	assertCompletedWith(t, projDir, repoDir, "Result corrected.")
}

// F-0770 crit. 5: another session's change stays another's when cerne's cost
// stamp is the last write.
func TestCompleteFileOtherSessionUnderAStamp(t *testing.T) {
	projDir, repoDir, file := deliveredThenSentBack(t)
	execCerneOKOut(t, "feature", "complete", "F-0001", "--file", bodyFile(t, realDoc("F-0001", "Result corrected.")), "--dir", projDir)
	theirs := strings.Replace(backendDoc(t, repoDir, "F-0001", "result"), "Result corrected.", "Result corrected.\nTheirs.", 1)
	t.Setenv("CERNE_SESSION", "sess-them")
	if _, _, err := app.AmendFeatureResult(repoDir, projDir, "F-0001", theirs, "their fix"); err != nil {
		t.Fatal(err)
	}
	stamped := strings.Replace(backendDoc(t, repoDir, "F-0001", "result"), "## Custo\n", "## Custo\n\nStamped again.\n", 1)
	if _, _, err := app.AmendFeatureResult(repoDir, projDir, "F-0001", stamped, cost.ReasonStamp); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_SESSION", "sess-me")
	execCerneOKOut(t, "feature", "revert", "F-0001", "--reason", "again", "--dir", projDir)

	_, err := runCompleteFile(t, projDir, file)
	if !errors.Is(err, app.ErrContentConflict) || !strings.Contains(err.Error(), "- Theirs.") {
		t.Fatalf("err = %v, want ErrContentConflict showing the line", err)
	}
}

// F-0770 crit. 3: a .docs/ copy edited while the card was completing is left
// as it is, and the output says to pull.
func TestCompleteFileKeepsAnEditMadeMeanwhile(t *testing.T) {
	projDir, _, _ := completeFileProject(t, "Spec.")
	local := localResult(projDir)
	read := readDocFile
	t.Cleanup(func() { readDocFile = read })
	readDocFile = func(p string) ([]byte, error) {
		if p == local {
			mustWrite(t, local, "Edited meanwhile.\n")
		}
		return read(p)
	}

	out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Result from the file.")))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := readText(t, local); got != "Edited meanwhile.\n" {
		t.Errorf("the edit was overwritten:\n%s", got)
	}
	if !strings.Contains(out, "run 'cerne pull'") {
		t.Errorf("no warning:\n%s", out)
	}
}


// F-0770 crit. 2: with --file the refusal points at that file alone, never at
// the .docs/ copy, a push or the path.
func TestCompleteFileRefusalNamesTheFile(t *testing.T) {
	projDir, _, repoDir := completeFileProject(t, "## Objetivo e critérios de aceitação\n\n1. um")
	if err := store.SavePending(repoDir, store.Pending{ID: "P-0001", Title: "Debt", State: domain.PendingPromoted, PromotedTo: "F-0001"}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	file := bodyFile(t, "# Result\n\nNo proof here.\n")

	_, err := runCompleteFile(t, projDir, file)
	if !errors.Is(err, app.ErrResultIncomplete) || !errors.Is(err, app.ErrPaidPendingUncited) {
		t.Fatalf("err = %v", err)
	}
	msg := err.Error()
	for _, gone := range []string{"cerne push", "cerne pull", ".docs/", file, "<result.md>"} {
		if strings.Contains(msg, gone) {
			t.Errorf("refusal names %q:\n%s", gone, msg)
		}
	}
	if !strings.HasSuffix(msg, "nothing was written: fix these, changing the result in the file you passed with --file, then run the same command again") {
		t.Errorf("refusal does not end with the one instruction:\n%s", msg)
	}
}


// F-0770 crit. 5: the version is checked against the tip of origin, so a write
// this machine has not fetched refuses.
func TestCompleteFileSeesAWriteFromAnotherClone(t *testing.T) {
	projDir, origin, repoDir := completeFileProject(t, "Spec.")
	mine := bodyFile(t, realDoc("F-0001", "Mine."))
	rel := "content/features/F-0001/result.md"
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(other, filepath.FromSlash(rel)), backendDoc(t, repoDir, "F-0001", "result")+"\nTheirs.\n")
	if _, err := gitback.CommitAndPush(other, "their write"); err != nil {
		t.Fatal(err)
	}

	_, err := runCompleteFile(t, projDir, mine)
	if !errors.Is(err, app.ErrContentConflict) || !strings.Contains(err.Error(), "- Theirs.") {
		t.Fatalf("err = %v, want ErrContentConflict showing the line", err)
	}
}

// F-0770 crit. 3: a project never pulled gets no copy, and a conflict copy of
// the result goes away with the refresh.
func TestCompleteFileLocalCopyEdges(t *testing.T) {
	t.Run("never pulled", func(t *testing.T) {
		projDir, _, _ := completeFileProject(t, "Spec.")
		if err := os.RemoveAll(filepath.Join(projDir, ".docs")); err != nil {
			t.Fatal(err)
		}
		if out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Final."))); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if got := localResult(projDir); got != "" {
			t.Errorf("a copy was written: %s", got)
		}
	})
	t.Run("conflict copy", func(t *testing.T) {
		projDir, _, _ := completeFileProject(t, "Spec.")
		rel, _ := filepath.Rel(filepath.Join(projDir, ".docs"), localResult(projDir))
		stash := conflictCopyPath(filepath.Join(projDir, ".docs"), filepath.ToSlash(rel))
		mustWriteAt(t, stash, "their remote copy\n")
		if out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Final."))); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if _, err := os.Stat(stash); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("conflict copy kept: %v", err)
		}
	})
}

// F-0770 crit. 5: what a person adds after cerne's blocks is their text: it
// makes the result a new one and lands in the backend and in the copy.
func TestCompleteFileKeepsTextAfterTheBlocks(t *testing.T) {
	for name, tc := range map[string]struct{ edit, added string }{
		"paragraph": {"Result first.", "Added by hand."},
		"heading":   {"Result first.", "### follow-up\n\nLater."},
		"only":      {"Result from the file.", "Added by hand."},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, repoDir, _ := deliveredThenSentBack(t)
			local := localResult(projDir)
			text := strings.Replace(readText(t, local), "Result from the file.", tc.edit, 1)
			mustWrite(t, local, strings.TrimRight(text, "\n")+"\n\n"+tc.added+"\n")

			if out, err := runCompleteFile(t, projDir, local); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			for where, got := range map[string]string{"backend": backendDoc(t, repoDir, "F-0001", "result"), "copy": readText(t, local)} {
				for _, want := range []string{tc.edit, tc.added, "## Custo", "## Entrega"} {
					if !strings.Contains(got, want) {
						t.Errorf("%s lacks %q:\n%s", where, want, got)
					}
				}
			}
		})
	}
}

// F-0770 crit. 5: without a new stamp the stored cost block is still there
// after a file that has none.
func TestCompleteFileNoStampKeepsTheCost(t *testing.T) {
	projDir, repoDir, _ := deliveredThenSentBack(t)
	stored := backendDoc(t, repoDir, "F-0001", "result")
	custo := strings.TrimSpace(stored[strings.Index(stored, "## Custo"):])

	if out, err := runCompleteFile(t, projDir, bodyFile(t, realDoc("F-0001", "Result corrected.")), "--no-stamp"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := backendDoc(t, repoDir, "F-0001", "result"); !strings.Contains(got, custo) {
		t.Errorf("the cost block was lost:\n%s", got)
	}
}
