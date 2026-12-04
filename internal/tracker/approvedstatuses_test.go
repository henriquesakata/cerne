package tracker_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/tracker"
)

// TestTrackerApprovedStatusesOnlyJira: only a tracker that lists the status
// of an issue by name takes approved_statuses; every other kind refuses the
// record, naming its kind, and takes it fine with the field empty.
// F-0567 crit. 2
func TestTrackerApprovedStatusesOnlyJira(t *testing.T) {
	for _, tc := range []struct {
		kind, url string
		ok        bool
	}{
		{"jira", "https://jira.example.com/browse/PROJ", true},
		{"github", "https://github.com/o/r", false},
		{"gitlab", "https://gitlab.example.com/g/p", false},
		{"gitea", "https://git.example.com/o/r", false},
		{"trello", "https://trello.com/b/AbCd1234/cerne-board", false},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			c := tracker.Config{Name: "t", Kind: tc.kind, URL: tc.url, ApprovedStatuses: []string{"Ready for Dev"}}
			_, err := tracker.New(c)
			if tc.ok && err != nil {
				t.Fatalf("New(%s) with approved_statuses: %v", tc.kind, err)
			}
			if !tc.ok && (!errors.Is(err, tracker.ErrApprovedStatuses) || !strings.Contains(err.Error(), `"`+tc.kind+`"`)) {
				t.Fatalf("New(%s) with approved_statuses: err = %v, want ErrApprovedStatuses naming the kind", tc.kind, err)
			}
			c.ApprovedStatuses = nil
			if _, err := tracker.New(c); err != nil {
				t.Fatalf("New(%s) with no approved_statuses: %v", tc.kind, err)
			}
		})
	}
}
