package materialize

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0760 crit. 1
func TestMaterializeCopiesAssetsByteForByte(t *testing.T) {
	repo := seedBackend(t, "finance")
	png := "\x89PNG\r\n\x1a\n\x00\xff\r\n"
	writeAssetFile(t, repo, "content/assets/a.png", png)
	writeAssetFile(t, repo, "content/assets/.DS_Store", "x")
	writeAssetFile(t, repo, "content/assets/sub/b.png", png)
	for _, scope := range []string{"", "finance"} {
		docs := filepath.Join(t.TempDir(), ".docs")
		manifest, err := Materialize(repo, docs, scope, false)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(docs, "current", "assets", "a.png"))
		if err != nil || string(got) != png {
			t.Fatalf("scope %q: asset = %q, %v", scope, got, err)
		}
		if manifest["current/assets/a.png"] != sha256HexString(png) {
			t.Errorf("manifest = %q", manifest["current/assets/a.png"])
		}
		mustNotExist(t, filepath.Join(docs, "current", "assets", ".DS_Store"))
		mustNotExist(t, filepath.Join(docs, "current", "assets", "sub"))
	}
}

// F-0760 crit. 2: the same relative path reaches the image from every kind of
// document, in the backend and in .docs/.
func TestAssetRelativePathsResolveInBothTrees(t *testing.T) {
	repo := seedBackend(t)
	writeAssetFile(t, repo, "content/assets/a.png", "png")
	addFeature(t, repo, "F-0001", "Um", "", domain.StateCandidate, map[string]string{"spec.md": "s\n", "plan.md": "p\n", "result.md": "r\n"})
	addDecision(t, repo, "D-0001", "Dec", domain.DecisionActive, "d\n")
	addNote(t, repo, "N-0001", "Nota", domain.NoteActive, "n\n")
	addReference(t, repo, "R-0001", "Ref", domain.ReferenceCurrent, "r\n")
	docs := filepath.Join(t.TempDir(), ".docs")
	manifest, err := Materialize(repo, docs, "", false)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for rel := range manifest {
		up := ""
		switch {
		case matches("current/features/*/*.md", rel):
			up = "../../assets/a.png"
		case matches("current/decisions/*.md", rel), matches("current/notes/*.md", rel), matches("current/references/*.md", rel):
			up = "../assets/a.png"
		default:
			continue
		}
		checked++
		if _, err := os.Stat(filepath.Join(docs, filepath.Dir(rel), up)); err != nil {
			t.Errorf(".docs %s: %v", rel, err)
		}
	}
	if checked < 4 {
		t.Fatalf("checked %d documents: %v", checked, manifest)
	}
	for _, rel := range []string{"content/features/F-0001/spec.md", "content/decisions/D-0001.md", "content/notes/N-0001.md", "content/references/R-0001.md"} {
		up := "../assets/a.png"
		if matches("content/features/*/*.md", rel) {
			up = "../../assets/a.png"
		}
		if _, err := os.Stat(filepath.Join(repo, filepath.Dir(rel), up)); err != nil {
			t.Errorf("backend %s: %v", rel, err)
		}
	}
}

// F-0760 crit. 11
func TestMaterializeNeverFollowsAssetSymlinks(t *testing.T) {
	repo := seedBackend(t)
	outside := t.TempDir()
	writeAssetFile(t, outside, "s.png", "secret")
	writeAssetFile(t, repo, "content/assets/a.png", "png")
	if err := os.Symlink(filepath.Join(outside, "s.png"), filepath.Join(repo, "content", "assets", "s.png")); err != nil {
		t.Skip(err)
	}
	docs := filepath.Join(t.TempDir(), ".docs")
	if _, err := Materialize(repo, docs, "", false); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, filepath.Join(docs, "current", "assets", "s.png"))

	if err := os.RemoveAll(filepath.Join(repo, "content", "assets")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, "content", "assets")); err != nil {
		t.Fatal(err)
	}
	if _, err := Materialize(repo, docs, "", false); err != nil {
		t.Fatal(err)
	}
	mustNotExist(t, filepath.Join(docs, "current", "assets"))
}

func writeAssetFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func matches(pattern, rel string) bool {
	ok, _ := filepath.Match(pattern, rel)
	return ok
}

func sha256HexString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
