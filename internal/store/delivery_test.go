package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0554 crit. 4: a feature written before the lists, with one commit and one
// PR in the single fields, reads as a one-item list of each — no migration.
func TestFeatureDeliveryLegacyReadsAsOneItemList(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "entities", "features")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := `{"id":"F-0001","title":"t","module":"","state":"implemented",` +
		`"delivery_commit_url":"https://github.com/o/r/commit/abc1234",` +
		`"delivery_mr_url":"https://github.com/o/r/pull/7",` +
		`"created_at":"2026-06-01T00:00:00Z","updated_at":"2026-06-01T00:00:00Z"}`
	if err := os.WriteFile(filepath.Join(path, "F-0001.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := LoadFeature(dir, "F-0001")
	if err != nil {
		t.Fatalf("LoadFeature: %v", err)
	}
	if got := f.DeliveryCommits(); !slices.Equal(got, []string{"https://github.com/o/r/commit/abc1234"}) {
		t.Fatalf("DeliveryCommits = %q, want the single commit", got)
	}
	if got := f.DeliveryMRs(); !slices.Equal(got, []string{"https://github.com/o/r/pull/7"}) {
		t.Fatalf("DeliveryMRs = %q, want the single PR", got)
	}
	if none := (Feature{}); len(none.DeliveryCommits()) != 0 || len(none.DeliveryMRs()) != 0 {
		t.Fatalf("no delivery reads as %q / %q, want empty", none.DeliveryCommits(), none.DeliveryMRs())
	}
}

// F-0554 crit. 4: a new feature keeps both lists and writes the single fields
// with the last item of each, which is what a binary that knows only the
// single fields (the release on PATH) reads: the latest PR, not nothing.
func TestFeatureDeliverySavesListsAndLastItemForOldBinary(t *testing.T) {
	dir := t.TempDir()
	f := testFeature("F-0002")
	f.State = domain.StateImplemented
	f.DeliveryCommitURLs = []string{"https://github.com/o/r/commit/aaaaaaa", "https://github.com/o/r/commit/bbbbbbb"}
	f.DeliveryMRURLs = []string{"https://github.com/o/r/pull/11", "https://github.com/o/r/pull/13"}
	if err := SaveFeature(dir, f); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	got, err := LoadFeature(dir, "F-0002")
	if err != nil {
		t.Fatalf("LoadFeature: %v", err)
	}
	if !slices.Equal(got.DeliveryMRs(), f.DeliveryMRURLs) || !slices.Equal(got.DeliveryCommits(), f.DeliveryCommitURLs) {
		t.Fatalf("lists = %q / %q, want %q / %q", got.DeliveryCommits(), got.DeliveryMRs(), f.DeliveryCommitURLs, f.DeliveryMRURLs)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "entities", "features", "F-0002.json"))
	if err != nil {
		t.Fatal(err)
	}
	// The release's view of a feature: only the single fields.
	var old struct {
		ID                string `json:"id"`
		State             string `json:"state"`
		DeliveryCommitURL string `json:"delivery_commit_url,omitempty"`
		DeliveryMRURL     string `json:"delivery_mr_url,omitempty"`
	}
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatalf("the old struct cannot decode the new JSON: %v\n%s", err, raw)
	}
	if old.DeliveryMRURL != "https://github.com/o/r/pull/13" || old.DeliveryCommitURL != "https://github.com/o/r/commit/bbbbbbb" {
		t.Fatalf("old binary reads %q / %q, want the last commit and PR\n%s", old.DeliveryCommitURL, old.DeliveryMRURL, raw)
	}
}
