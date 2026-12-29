package app

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0775 crit. 7: the sync picks what to do with a refused card by its first
// problem: a missing module with a taken title still leaves the issue waiting,
// not turned into an idea or reported as a title to change.
func TestSyncDecidesByTheFirstRefusal(t *testing.T) {
	repoDir, projDir, pub := trackerApproveProject(t, project.GateTracker, "Approved")
	held := pub.Open("Already here", "Body", "")
	pub.Issues[held.ID].Status = "Backlog"
	syncOrFail(t, repoDir, projDir) // arrives as an idea
	if _, err := CreateFeature(repoDir, projDir, "Already here", "", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProject(repoDir, store.Project{Name: "demo", Modules: []string{"core", "web"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "two modules"); err != nil {
		t.Fatal(err)
	}
	pub.Issues[held.ID].Status = "Approved"
	fresh := pub.Open("Already here", "Another body", "")
	pub.Issues[fresh.ID].Status = "Approved"

	rep := syncOrFail(t, repoDir, projDir)
	all := strings.Join(append(rep.Warnings, rep.Notes...), "\n")
	if strings.Contains(all, "its title is taken") || strings.Contains(all, "imported as an idea") {
		t.Errorf("decided by the second problem:\n%s", all)
	}
	for _, want := range []string{"2 problems", "--module is required"} {
		if !strings.Contains(all, want) {
			t.Errorf("report lacks %q:\n%s", want, all)
		}
	}
	if _, ok := ideaByURL(t, repoDir, fresh.URL); ok {
		t.Error("the new issue was imported as an idea")
	}
}
