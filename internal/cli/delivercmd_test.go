package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedDeliveryFeature saves one feature in the given state, with real
// lifecycle docs, and pushes the seed to origin.
func seedDeliveryFeature(t *testing.T, repoDir, id string, state domain.FeatureState, docs ...string) {
	t.Helper()
	now := time.Now().UTC()
	f := store.Feature{ID: id, Title: "Feature " + id, State: state, CreatedAt: now, UpdatedAt: now}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	for _, doc := range docs {
		path := filepath.Join(repoDir, "content", "features", id, doc)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		body := "# Doc\n\n## Conteúdo real\n\nCorpo real do documento, não um stub.\n"
		if doc == "result.md" {
			body += "\n## Gauntlet\n\nBarra: fixture de teste — referência nomeada\nRodada 1 — vitória: \"fixture\"\n" // complete result gate (F-0303)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("WriteFile %s: %v", doc, err)
		}
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed "+id); err != nil {
		t.Fatalf("CommitAndPush seed: %v", err)
	}
}

// TestCompleteWithDeliveryFlags (F-0179 crit. 1, 2): `feature complete
// --commit --mr` persists both links on the entity.
func TestCompleteWithDeliveryFlags(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDeliveryFeature(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md", "result.md")

	out, err := execCerne(t, "feature", "complete", "F-0001",
		"--commit", "https://gitlab.example/repo/-/commit/abc1234",
		"--mr", "https://gitlab.example/repo/-/merge_requests/7",
		"--dir", projDir)
	if err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatalf("LoadFeature: %v", err)
	}
	if f.DeliveryCommitURL != "https://gitlab.example/repo/-/commit/abc1234" ||
		f.DeliveryMRURL != "https://gitlab.example/repo/-/merge_requests/7" {
		t.Fatalf("delivery = %q / %q", f.DeliveryCommitURL, f.DeliveryMRURL)
	}
}

// TestCompleteDeliveryFlagsRejectedOnOtherActions: --commit/--mr belong to
// complete only.
func TestCompleteDeliveryFlagsRejectedOnOtherActions(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDeliveryFeature(t, repoDir, "F-0001", domain.StateCandidate, "spec.md")

	out, err := execCerne(t, "feature", "reject", "F-0001", "--reason", "x",
		"--commit", "abc1234", "--dir", projDir)
	if err == nil {
		t.Fatalf("reject with --commit must fail\n%s", out)
	}
}

// TestCompleteBareSHAWithoutTemplateFails (crit. 4): fail fast, feature stays
// in_development.
func TestCompleteBareSHAWithoutTemplateFails(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDeliveryFeature(t, repoDir, "F-0001", domain.StateInDevelopment, "spec.md", "plan.md", "result.md")

	out, err := execCerne(t, "feature", "complete", "F-0001", "--commit", "abc1234", "--dir", projDir)
	if err == nil {
		t.Fatalf("bare SHA without template must fail\n%s", out)
	}
	f, _ := store.LoadFeature(repoDir, "F-0001")
	if f.State != domain.StateInDevelopment {
		t.Fatalf("state = %s, want in_development untouched", f.State)
	}
}

// TestFeatureDeliverPostHoc (crit. 7): post-hoc capture on an implemented
// feature, resolving a bare SHA through the .cernerc template.
func TestFeatureDeliverPostHoc(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cernerc := filepath.Join(projDir, ".cernerc")
	data, err := os.ReadFile(cernerc)
	if err != nil {
		t.Fatalf("read .cernerc: %v", err)
	}
	data = append(data, []byte("\n[delivery]\ncommit_url = \"https://gitlab.example/repo/-/commit/{sha}\"\n")...)
	if err := os.WriteFile(cernerc, data, 0o644); err != nil {
		t.Fatalf("write .cernerc: %v", err)
	}
	seedDeliveryFeature(t, repoDir, "F-0001", domain.StateImplemented)

	out, err := execCerne(t, "feature", "deliver", "F-0001",
		"--commit", "def5678",
		"--mr", "https://gitlab.example/repo/-/merge_requests/9",
		"--dir", projDir)
	if err != nil {
		t.Fatalf("deliver: %v\n%s", err, out)
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatalf("LoadFeature: %v", err)
	}
	if f.DeliveryCommitURL != "https://gitlab.example/repo/-/commit/def5678" ||
		f.DeliveryMRURL != "https://gitlab.example/repo/-/merge_requests/9" {
		t.Fatalf("delivery = %q / %q", f.DeliveryCommitURL, f.DeliveryMRURL)
	}
	if f.State != domain.StateImplemented {
		t.Fatalf("state = %s, want implemented untouched", f.State)
	}
}

// F-0554 crit. 1, 2, 7: a second deliver adds its PR to the first, a PR
// recorded already is not repeated, and --replace swaps the PRs for the one it
// carries, keeping the commits.
func TestDeliverAccumulatesAndReplaceCorrects(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDeliveryFeature(t, repoDir, "F-0001", domain.StateImplemented)
	const pr = "https://github.com/o/r/pull/"
	for _, args := range [][]string{
		{"--mr", pr + "11", "--commit", "https://github.com/o/r/commit/aaaaaaa"},
		{"--mr", pr + "13"},
		{"--mr", pr + "11"},
	} {
		if out, err := execCerne(t, append([]string{"feature", "deliver", "F-0001", "--dir", projDir}, args...)...); err != nil {
			t.Fatalf("deliver %v: %v\n%s", args, err, out)
		}
	}
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.DeliveryMRs(), " "); got != pr+"11 "+pr+"13" {
		t.Fatalf("PRs = %s, want #11 then #13, no repeat", got)
	}

	if out, err := execCerne(t, "feature", "deliver", "F-0001", "--replace", "--mr", pr+"14", "--dir", projDir); err != nil {
		t.Fatalf("deliver --replace: %v\n%s", err, out)
	}
	f, _ = store.LoadFeature(repoDir, "F-0001")
	if got := strings.Join(f.DeliveryMRs(), " "); got != pr+"14" {
		t.Fatalf("PRs after --replace = %s, want only #14", got)
	}
	if got := strings.Join(f.DeliveryCommits(), " "); got != "https://github.com/o/r/commit/aaaaaaa" {
		t.Fatalf("commits after --replace --mr = %s, want them untouched", got)
	}
}

// TestFeatureDeliverTerminalFails (crit. 8).
func TestFeatureDeliverTerminalFails(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedDeliveryFeature(t, repoDir, "F-0001", domain.StateRejected)

	out, err := execCerne(t, "feature", "deliver", "F-0001",
		"--mr", "https://gitlab.example/repo/-/merge_requests/9", "--dir", projDir)
	if err == nil {
		t.Fatalf("deliver on rejected must fail\n%s", out)
	}
}

// TestShowRendersDelivery (crit. 9): `cerne show` prints the delivery links.
func TestShowRendersDelivery(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	now := time.Now().UTC()
	f := store.Feature{ID: "F-0001", Title: "Com entrega", State: domain.StateImplemented,
		DeliveryCommitURL: "https://gitlab.example/repo/-/commit/abc1234",
		DeliveryMRURL:     "https://gitlab.example/repo/-/merge_requests/7",
		CreatedAt:         now, UpdatedAt: now}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}

	out, err := execCerne(t, "show", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	}
	if !strings.Contains(out, "https://gitlab.example/repo/-/commit/abc1234") ||
		!strings.Contains(out, "https://gitlab.example/repo/-/merge_requests/7") {
		t.Fatalf("show output missing delivery links:\n%s", out)
	}
}

// F-0554 crit. 5: show prints every delivery PR and commit, one line each, and
// --json carries the lists with the single fields holding the last of each.
func TestShowListsEveryDelivery(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	now := time.Now().UTC()
	f := store.Feature{ID: "F-0001", Title: "Em dois PRs", State: domain.StateDone, AcceptedVia: "merge",
		DeliveryCommitURLs: []string{"https://github.com/o/r/commit/aaaaaaa", "https://github.com/o/r/commit/bbbbbbb"},
		DeliveryMRURLs:     []string{"https://github.com/o/r/pull/11", "https://github.com/o/r/pull/13"},
		CreatedAt:          now, UpdatedAt: now}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}

	out, err := execCerne(t, "show", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("show: %v\n%s", err, out)
	}
	for _, want := range []string{
		"delivery commit: https://github.com/o/r/commit/aaaaaaa\ndelivery commit: https://github.com/o/r/commit/bbbbbbb\n",
		"delivery mr: https://github.com/o/r/pull/11\ndelivery mr: https://github.com/o/r/pull/13\n",
		"accepted: on merge of https://github.com/o/r/pull/11, https://github.com/o/r/pull/13\n",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("show lacks %q:\n%s", want, out)
		}
	}

	out, err = execCerne(t, "show", "F-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("show --json: %v\n%s", err, out)
	}
	var got struct {
		Entity struct {
			MR   string   `json:"delivery_mr_url"`
			MRs  []string `json:"delivery_mr_urls"`
			Cmts []string `json:"delivery_commit_urls"`
		} `json:"entity"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if len(got.Entity.MRs) != 2 || len(got.Entity.Cmts) != 2 || got.Entity.MR != "https://github.com/o/r/pull/13" {
		t.Fatalf("--json entity = %+v, want both lists and the last PR in the single field", got.Entity)
	}
}
