package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// collisionHeader is the COLLISIONS block's first line (F-0600).
const collisionHeader = "COLLISIONS (1) — children of one epic change the same files: merge them in the order shown, each one after the previous merged"

// seedCollisionEpic saves epic E-0100 with three live children — F-0101 in
// development, F-0102 implemented, F-0103 in development — and F-0104, in
// development with no parent.
func seedCollisionEpic(t *testing.T, repoDir string) {
	t.Helper()
	now := time.Now().UTC()
	for _, f := range []store.Feature{
		{ID: "E-0100", Title: "Investments", State: domain.StateInDevelopment},
		{ID: "F-0101", Title: "Screen", Parent: "E-0100", State: domain.StateInDevelopment},
		{ID: "F-0102", Title: "Actions", Parent: "E-0100", State: domain.StateImplemented},
		{ID: "F-0103", Title: "Charts", Parent: "E-0100", State: domain.StateInDevelopment},
		{ID: "F-0104", Title: "Loose", State: domain.StateInDevelopment},
	} {
		f.CreatedAt, f.UpdatedAt = now, now
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed collisions"); err != nil {
		t.Fatal(err)
	}
}

// collisionProject is a project in a git repository whose main is the base:
// F-0101's branch is found by its name, F-0102's only by a `Cerne:` commit,
// both change shared/f1..f7; F-0103 has no branch; F-0104, with no parent,
// changes shared/f1 too.
func collisionProject(t *testing.T) string {
	t.Helper()
	projDir, _, repoDir := setupProject(t)
	seedCollisionEpic(t, repoDir)
	gitIn(t, projDir, "init", "-q", "-b", "main")
	gitIn(t, projDir, "commit", "-q", "--allow-empty", "-m", "base")
	for _, b := range []struct{ name, msg string }{
		{"feat/f0101-screen", "feat: screen"},
		{"worktree-agent-abc", "feat: actions\n\nCerne: F-0102"},
		{"feat/F-0104-loose", "feat: loose"},
	} {
		gitIn(t, projDir, "checkout", "-q", "-b", b.name, "main")
		n := 7
		if b.name == "feat/F-0104-loose" {
			n = 1
		}
		for i := 1; i <= n; i++ {
			p := filepath.Join(projDir, "shared", fmt.Sprintf("f%d.ts", i))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(b.name+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		gitIn(t, projDir, "add", "shared")
		gitIn(t, projDir, "commit", "-q", "-m", b.msg)
	}
	gitIn(t, projDir, "checkout", "-q", "main")
	return projDir
}

// collisionBlock cuts the COLLISIONS block out of a next output.
func collisionBlock(t *testing.T, out string) string {
	t.Helper()
	i := strings.Index(out, collisionHeader)
	if i < 0 {
		t.Fatalf("next has no COLLISIONS block:\n%s", out)
	}
	block, _, _ := strings.Cut(out[i:], "\n\n")
	return block
}

// F-0600 crit. 1, crit. 8: the block names the merge order and its rule, each
// shared file with the children that change it, capped at 5 files with the
// rest counted; --all lifts the cap. The loose feature is no one's sibling.
func TestNextCollisionsBlock(t *testing.T) {
	projDir := collisionProject(t)
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	block := collisionBlock(t, out)
	for _, want := range []string{
		"  E-0100  merge order: F-0102, F-0101 (implemented first, then the earliest start)",
		"    shared/f1.ts  F-0102, F-0101",
		"    shared/f5.ts  F-0102, F-0101",
		"    … and 2 more",
		"    no branch found: F-0103",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("block lacks %q:\n%s", want, block)
		}
	}
	for _, banned := range []string{"shared/f6.ts", "F-0104"} {
		if strings.Contains(block, banned) {
			t.Errorf("block holds %q:\n%s", banned, block)
		}
	}
	// The block comes after the queue's groups.
	if strings.Index(out, collisionHeader) < strings.Index(out, "IN PROGRESS") {
		t.Errorf("COLLISIONS comes before the queue:\n%s", out)
	}

	out, err = execCerne(t, "next", "--all", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --all: %v\n%s", err, out)
	}
	block = collisionBlock(t, out)
	if !strings.Contains(block, "    shared/f7.ts  F-0102, F-0101") || strings.Contains(block, "more") {
		t.Errorf("--all must list the 7 files with no cap:\n%s", block)
	}
}

// F-0600 crit. 9: --json carries collisions, one per epic, uncapped.
func TestNextCollisionsJSON(t *testing.T) {
	projDir := collisionProject(t)
	out, err := execCerne(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --json: %v\n%s", err, out)
	}
	var q struct {
		Collisions []struct {
			Epic  string   `json:"epic"`
			Order []string `json:"order"`
			Files []struct {
				Path     string   `json:"path"`
				Features []string `json:"features"`
			} `json:"files"`
			NoBranch []string `json:"no_branch"`
		} `json:"collisions"`
	}
	if err := json.Unmarshal([]byte(out), &q); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if len(q.Collisions) != 1 {
		t.Fatalf("collisions = %+v, want one epic", q.Collisions)
	}
	c := q.Collisions[0]
	if c.Epic != "E-0100" || strings.Join(c.Order, ",") != "F-0102,F-0101" || strings.Join(c.NoBranch, ",") != "F-0103" {
		t.Errorf("collision = %+v", c)
	}
	if len(c.Files) != 7 || c.Files[6].Path != "shared/f7.ts" || strings.Join(c.Files[6].Features, ",") != "F-0102,F-0101" {
		t.Errorf("files = %+v, want the 7 shared files with both children", c.Files)
	}
}

// F-0600 crit. 6: outside a git repository there is no block, no collisions
// key in --json, and next exits 0.
func TestNextCollisionsNoGit(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	seedCollisionEpic(t, repoDir)
	out, err := execCerne(t, "next", "--dir", projDir)
	if err != nil {
		t.Fatalf("next: %v\n%s", err, out)
	}
	if strings.Contains(out, "COLLISIONS") || !strings.Contains(out, "IN PROGRESS") {
		t.Errorf("next outside git must keep the queue and print no COLLISIONS:\n%s", out)
	}
	out, err = execCerne(t, "next", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("next --json: %v\n%s", err, out)
	}
	if strings.Contains(out, `"collisions"`) {
		t.Errorf("next --json outside git carries collisions:\n%s", out)
	}
}
