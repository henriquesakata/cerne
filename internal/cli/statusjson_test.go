package cli

import (
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0744 crit. 7: `status --json` on the command line answers, byte for byte,
// what it answered before the live map — scripts read it, --active included.
func TestStatusJSONUnchanged(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, f := range []store.Feature{
		{ID: "F-0001", Title: "Finished", State: domain.StateDone},
		{ID: "F-0002", Title: "Ready", State: domain.StateImplemented, Parent: "F-0001"},
	} {
		f.CreatedAt, f.UpdatedAt = at, at
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed"); err != nil {
		t.Fatal(err)
	}
	const want = `{
  "features": [
    {
      "id": "F-0001",
      "title": "Finished",
      "module": "",
      "state": "done",
      "created_at": "2026-01-02T03:04:05Z",
      "updated_at": "2026-01-02T03:04:05Z"
    },
    {
      "id": "F-0002",
      "title": "Ready",
      "module": "",
      "parent": "F-0001",
      "state": "implemented",
      "created_at": "2026-01-02T03:04:05Z",
      "updated_at": "2026-01-02T03:04:05Z"
    }
  ],
  "historicals": [],
  "gauntlet": "on"
}
`
	for _, args := range [][]string{
		{"status", "--json", "--dir", projDir},
		{"status", "--json", "--active", "--dir", projDir},
		{"status", "--json", "--all", "--dir", projDir},
	} {
		if got := runOK(t, args...); got != want {
			t.Errorf("%v:\n%s", args, got)
		}
	}
}
