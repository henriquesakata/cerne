package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

const bornText = "# Report\n\nSaving fails with a full disk.\n"

func bornBug(t *testing.T, body string) (repoDir, projDir, origin string, f store.Feature) {
	t.Helper()
	t.Setenv("CERNE_ACTOR", "")
	repoDir, projDir, origin = newFeatureBackend(t)
	f, err := CreateBugByHuman(repoDir, projDir, "Saving fails", "", nil, nil, body, DocAuthor{})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if f.State != domain.StateApproved {
		t.Fatalf("state = %s, want approved", f.State)
	}
	return repoDir, projDir, origin, f
}

func bornCopy(repoDir, id string) string {
	data, _ := os.ReadFile(store.ApprovedSpecPath(repoDir, id))
	return string(data)
}

func isStale(t *testing.T, repoDir, id string) bool {
	t.Helper()
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	stale, _, _ := lint.SpecChangedAfterApproval(repoDir, f)
	return stale
}

// lastCommitOf is the commit that last touched a backend path.
func lastCommitOf(t *testing.T, repoDir, path string) string {
	t.Helper()
	v, err := gitback.FileVersions(repoDir, path, 1)
	if err != nil || len(v) == 0 {
		t.Fatalf("log %s: %v, %v", path, v, err)
	}
	return v[0].SHA
}

func assertSameCommit(t *testing.T, repoDir, id string) {
	t.Helper()
	spec := lastCommitOf(t, repoDir, "content/features/"+id+"/spec.md")
	if cp := lastCommitOf(t, repoDir, "content/approved/"+id+"/spec.md"); cp != spec {
		t.Errorf("copy committed in %s, its spec in %s", cp, spec)
	}
}

// B-0192: a card born approved with real text keeps the copy at registration,
// and a later change stales the approval.
func TestBornApprovedKeepsCopy(t *testing.T) {
	repoDir, projDir, origin, f := bornBug(t, bornText)

	fresh := filepath.Join(t.TempDir(), "fresh")
	if err := gitback.Clone(origin, fresh); err != nil {
		t.Fatal(err)
	}
	if bornCopy(fresh, f.ID) == "" {
		t.Fatal("no approved copy in the origin")
	}
	assertSameCommit(t, repoDir, f.ID)

	if err := SaveFeatureDoc(repoDir, projDir, f.ID, "spec", bornText+"\nNew scope.\n"); err != nil {
		t.Fatal(err)
	}
	if !isStale(t, repoDir, f.ID) {
		t.Fatal("approval not stale after the spec changed")
	}
	if _, err := TransitionFeature(repoDir, projDir, f.ID, domain.ActionStart, "", "", nil); !errors.Is(err, ErrApprovalStale) {
		t.Fatalf("start err = %v, want ErrApprovalStale", err)
	}
}

// B-0192: a task born under an approved parent is the same case.
func TestBornApprovedTaskKeepsCopy(t *testing.T) {
	repoDir, projDir, _ := approveFixture(t)
	f, err := CreateTaskWithSpec(repoDir, projDir, "Write the codec", "", "F-0001", nil, nil, bornText, false, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if bornCopy(repoDir, f.ID) == "" {
		t.Fatalf("task born %s has no approved copy", f.State)
	}
}

// B-0192: the first real text of a seed spec is the approved version, on every
// write path, in the commit that writes it; the next change stales it.
func TestSeedFillBecomesApprovedVersion(t *testing.T) {
	paths := map[string]func(t *testing.T, repoDir, projDir, id, body string){
		"save": func(t *testing.T, repoDir, projDir, id, body string) {
			if err := SaveFeatureDoc(repoDir, projDir, id, "spec", body); err != nil {
				t.Fatal(err)
			}
		},
		"update": func(t *testing.T, repoDir, projDir, id, body string) {
			if _, _, err := UpdateCandidateSpec(repoDir, projDir, id, body); err != nil {
				t.Fatal(err)
			}
		},
		"push": func(t *testing.T, repoDir, projDir, id, body string) {
			base, err := gitback.HeadSHA(repoDir)
			if err != nil {
				t.Fatal(err)
			}
			_, conflicts, _, err := ReconcileCommitPushMutate(repoDir, projDir, base, "cerne: push",
				[]FileChange{{Path: "content/features/" + id + "/spec.md", Content: []byte(body)}},
				func() error { return nil })
			if err != nil || len(conflicts) > 0 {
				t.Fatal(err, conflicts)
			}
		},
	}
	for name, write := range paths {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, _, f := bornBug(t, "")
			if got := bornCopy(repoDir, f.ID); got != "" {
				t.Fatalf("seed kept as approved: %q", got)
			}
			write(t, repoDir, projDir, f.ID, "---\ncerne_id: "+f.ID+"\n---\n\n"+bornText)
			if bornCopy(repoDir, f.ID) == "" {
				t.Fatal("filling the seed kept no copy")
			}
			assertSameCommit(t, repoDir, f.ID)
			if isStale(t, repoDir, f.ID) {
				t.Fatal("filling the seed staled the approval")
			}
			write(t, repoDir, projDir, f.ID, "---\ncerne_id: "+f.ID+"\n---\n\n"+bornText+"\nMore.\n")
			if !isStale(t, repoDir, f.ID) {
				t.Fatal("second change did not stale the approval")
			}
		})
	}
}

// B-0192: a card with no birth mark — registered before this — stays as it was.
func TestOldCardWithoutCopyUntouched(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCandidateSpec(t, repoDir, "F-0001", approvedSpecA)
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.State = domain.StateApproved
	if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) { return "old card", store.SaveFeature(repoDir, f) }); err != nil {
		t.Fatal(err)
	}
	if err := SaveFeatureDoc(repoDir, projDir, "F-0001", "spec", approvedSpecA+"\nMore.\n"); err != nil {
		t.Fatal(err)
	}
	if got := bornCopy(repoDir, "F-0001"); got != "" {
		t.Fatalf("old card got a copy: %q", got)
	}
}

// B-0192: a seed filled after an older cerne already wrote real text is not a
// first fill, and a card sent back to candidate has no approval to record.
func TestBirthCopyOnlyForTheFirstTextOfAnApproval(t *testing.T) {
	t.Run("already filled", func(t *testing.T) {
		repoDir, projDir, _, f := bornBug(t, bornText)
		if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
			return "older cerne: filled with no copy", os.Remove(store.ApprovedSpecPath(repoDir, f.ID))
		}); err != nil {
			t.Fatal(err)
		}
		if err := SaveFeatureDoc(repoDir, projDir, f.ID, "spec", bornText+"\nMore.\n"); err != nil {
			t.Fatal(err)
		}
		if got := bornCopy(repoDir, f.ID); got != "" {
			t.Fatalf("unapproved text recorded as approved: %q", got)
		}
	})
	t.Run("reverted", func(t *testing.T) {
		repoDir, projDir, _, f := bornBug(t, "")
		if _, err := TransitionFeature(repoDir, projDir, f.ID, domain.ActionRevert, "", "not yet", nil); err != nil {
			t.Fatal(err)
		}
		if err := SaveFeatureDoc(repoDir, projDir, f.ID, "spec", bornText); err != nil {
			t.Fatal(err)
		}
		if got := bornCopy(repoDir, f.ID); got != "" {
			t.Fatalf("candidate got a copy: %q", got)
		}
	})
}

// B-0192: a registration that loses its id to another writer keeps the copy
// under the id it ends with.
func TestBornApprovedCopyFollowsRemint(t *testing.T) {
	t.Setenv("CERNE_ACTOR", "")
	repoDir, projDir, origin := newFeatureBackend(t)
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	reconcileHookBeforePush = func(int) {
		reconcileHookBeforePush = nil
		if err := store.SaveFeature(other, store.Feature{ID: "B-0001", Title: "Other", State: domain.StateCandidate}); err != nil {
			t.Fatal(err)
		}
		if _, err := gitback.CommitAndPush(other, "other"); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { reconcileHookBeforePush = nil }()

	f, err := CreateBugByHuman(repoDir, projDir, "Saving fails", "", nil, nil, bornText, DocAuthor{})
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != "B-0002" || bornCopy(repoDir, "B-0002") == "" || bornCopy(repoDir, "B-0001") != "" {
		t.Fatalf("id %s, copy B-0002 %q, copy B-0001 %q", f.ID, bornCopy(repoDir, "B-0002"), bornCopy(repoDir, "B-0001"))
	}
}
