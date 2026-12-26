package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
)

const cliPNG = "\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"

func mustWriteAt(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, content)
}

// advanceOrigin writes rel in another clone of origin and pushes it.
func advanceOrigin(t *testing.T, origin, rel, content string) {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	if err := gitback.Clone(origin, other); err != nil {
		t.Fatal(err)
	}
	mustWriteAt(t, filepath.Join(other, filepath.FromSlash(rel)), content)
	if _, err := gitback.CommitAndPush(other, "advance "+rel); err != nil {
		t.Fatal(err)
	}
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%s = %q, %v; want %q", path, got, err, want)
	}
}

// F-0760 crit. 9: no unsent image is lost, one push would refuse included.
func TestPullKeepsUnsentAssets(t *testing.T) {
	projDir, origin, _, _ := pulledProject(t)
	advanceOrigin(t, origin, "content/assets/old.png", cliPNG)
	execCerneOK(t, "pull", "--dir", projDir)
	assets := filepath.Join(projDir, ".docs", "current", "assets")
	wantFile(t, filepath.Join(assets, "old.png"), cliPNG)

	unsent := map[string]string{
		"new.png":            cliPNG + "new",
		"Foto.PNG":           cliPNG + "upper",
		"Pasted image 1.png": cliPNG + "space",
		"old.png":            cliPNG + "edited",
		"sub/deep.png":       cliPNG + "deep",
	}
	for name, body := range unsent {
		mustWriteAt(t, filepath.Join(assets, filepath.FromSlash(name)), body)
	}
	execCerneOK(t, "pull", "--dir", projDir)
	for name, body := range unsent {
		wantFile(t, filepath.Join(assets, filepath.FromSlash(name)), body)
	}
}

// F-0760 crit. 9: an image changed on both sides is never merged by line, not
// even an SVG, which is text.
func TestPullAssetConflictKeepsBothWhole(t *testing.T) {
	projDir, origin, _, _ := pulledProject(t)
	base := "<svg>\n<a/>\n<b/>\n<c/>\n<d/>\n</svg>\n"
	advanceOrigin(t, origin, "content/assets/d.svg", base)
	execCerneOK(t, "pull", "--dir", projDir)
	mine := strings.Replace(base, "<a/>", "<mine/>", 1)
	theirs := strings.Replace(base, "<d/>", "<theirs/>", 1)
	local := filepath.Join(projDir, ".docs", "current", "assets", "d.svg")
	mustWrite(t, local, mine)
	advanceOrigin(t, origin, "content/assets/d.svg", theirs)
	advanceOrigin(t, origin, "content/assets/n.png", cliPNG+"theirs")
	newLocal := filepath.Join(projDir, ".docs", "current", "assets", "n.png")
	mustWrite(t, newLocal, cliPNG+"mine")

	out, err := execCerne(t, "pull", "--dir", projDir)
	if !errors.Is(err, app.ErrConflict) {
		t.Fatalf("pull = %v, want a conflict\n%s", err, out)
	}
	wantFile(t, local, mine)
	wantFile(t, newLocal, cliPNG+"mine")
	stash := filepath.Join(projDir, ".docs", ".conflicts", "current", "assets")
	wantFile(t, filepath.Join(stash, "d.svg"), theirs)
	wantFile(t, filepath.Join(stash, "n.png"), cliPNG+"theirs")
}

