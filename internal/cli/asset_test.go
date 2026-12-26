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

// F-0760 crit. 8
func TestPushSendsAssetsWithDocuments(t *testing.T) {
	projDir, origin, _, specPath := pulledProject(t)
	spec := realDoc("F-0001", "![a](../../assets/a.png)")
	mustWrite(t, specPath, spec)
	assets := filepath.Join(projDir, ".docs", "current", "assets")
	mustWriteAt(t, filepath.Join(assets, "a.png"), cliPNG)
	mustWriteAt(t, filepath.Join(assets, ".DS_Store"), "x")

	// the dry run's exit is the fixture's own template debt; the image resolves
	out, _ := execCerne(t, "push", "--dry-run", "--dir", projDir)
	if !strings.Contains(out, "content/assets/a.png") || strings.Contains(out, "BROKEN-LINK") {
		t.Fatalf("dry-run does not list the image:\n%s", out)
	}
	before, err := gitback.HeadSHA(origin)
	if err != nil {
		t.Fatal(err)
	}
	out = execCerneOKOut(t, "push", "--dir", projDir)
	if !strings.Contains(out, "Sent: 2 document(s)") {
		t.Fatalf("push:\n%s", out)
	}
	verify := filepath.Join(t.TempDir(), "verify")
	if err := gitback.Clone(origin, verify); err != nil {
		t.Fatal(err)
	}
	wantFile(t, filepath.Join(verify, "content", "assets", "a.png"), cliPNG)
	wantFile(t, filepath.Join(verify, "content", "features", "F-0001", "spec.md"), spec)
	if _, err := os.Stat(filepath.Join(verify, "content", "assets", ".DS_Store")); err == nil {
		t.Error("hidden file sent")
	}
	// one commit holds both
	for _, rel := range []string{"content/assets/a.png", "content/features/F-0001/spec.md"} {
		if _, ok, err := gitback.FileBlobAt(verify, before, rel); err != nil || (ok && rel == "content/assets/a.png") {
			t.Errorf("%s before the push: %v %v", rel, ok, err)
		}
	}
	if out := execCerneOKOut(t, "push", "--dir", projDir); !strings.Contains(out, "Nothing to send.") {
		t.Fatalf("second push:\n%s", out)
	}
}

// F-0760 crit. 10
func TestPushRefusesBadAssetsWhole(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"Pasted image 1.png", cliPNG, "pasted-image-1.png"},
		{"A.PNG", cliPNG, "a.png"},
		{"fake.png", "not an image", "content is not image/png"},
		{"big.png", cliPNG + strings.Repeat("x", app.MaxAssetBytes), "larger than 10 MB"},
	} {
		t.Run(c.name, func(t *testing.T) {
			projDir, origin, _, specPath := pulledProject(t)
			mustWrite(t, specPath, "---\ncerne_id: F-0001\n---\n\n# P\n\nEdit.\n")
			mustWriteAt(t, filepath.Join(projDir, ".docs", "current", "assets", c.name), c.body)
			before, err := gitback.HeadSHA(origin)
			if err != nil {
				t.Fatal(err)
			}
			out, err := execCerne(t, "push", "--dir", projDir)
			if !errors.Is(err, app.ErrAsset) || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), c.name) {
				t.Fatalf("push = %v, want ErrAsset naming %q and %q\n%s", err, c.name, c.want, out)
			}
			if after, _ := gitback.HeadSHA(origin); after != before {
				t.Error("something was sent")
			}
		})
	}
}

// F-0760 crit. 10, 11: a loose file or a link never holds the documents back.
func TestPushWarnsAboutLooseAssetsAndSendsTheRest(t *testing.T) {
	projDir, origin, _, specPath := pulledProject(t)
	mustWrite(t, specPath, "---\ncerne_id: F-0001\n---\n\n# P\n\nEdit.\n")
	assets := filepath.Join(projDir, ".docs", "current", "assets")
	mustWriteAt(t, filepath.Join(assets, "notes.txt"), "x")
	mustWriteAt(t, filepath.Join(assets, "sub", "a.png"), cliPNG)
	outside := filepath.Join(t.TempDir(), "s.png")
	mustWrite(t, outside, cliPNG+"secret")
	if err := os.Symlink(outside, filepath.Join(assets, "link.png")); err != nil {
		t.Skip(err)
	}
	stdout, stderr, err := execCerneSplit(t, "push", "--dir", projDir)
	if err != nil || !strings.Contains(stdout, "Sent: 1 document(s)") {
		t.Fatalf("push: %v\n%s%s", err, stdout, stderr)
	}
	for _, name := range []string{"notes.txt", "sub", "link.png"} {
		if n := strings.Count(stderr, "current/assets/"+name); n != 1 {
			t.Errorf("warning about %s printed %d times:\n%s", name, n, stderr)
		}
	}
	verify := filepath.Join(t.TempDir(), "verify")
	if err := gitback.Clone(origin, verify); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(verify, "content", "assets")); err == nil {
		t.Error("a loose file reached the backend")
	}

	// the folder itself a link: nothing behind it is read
	elsewhere := t.TempDir()
	mustWrite(t, filepath.Join(elsewhere, "b.png"), cliPNG)
	if err := os.RemoveAll(assets); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, assets); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err = execCerneSplit(t, "push", "--dir", projDir)
	if err != nil || !strings.Contains(stdout, "Nothing to send.") || !strings.Contains(stderr, "current/assets") {
		t.Fatalf("push over a linked folder: %v\n%s%s", err, stdout, stderr)
	}
}

// F-0760 crit. 9: push never overwrites a remote image .docs/ did not receive,
// even with the snapshot past it and under OKF.
func TestPushAssetNeverOverwritesUnseenRemote(t *testing.T) {
	for _, okf := range []string{"false", "true"} {
		t.Run("okf="+okf, func(t *testing.T) {
			projDir, origin, _, _ := pulledProject(t)
			advanceOrigin(t, origin, "content/assets/a.png", cliPNG+"one")
			execCerneOK(t, "pull", "--okf="+okf, "--dir", projDir)
			assets := filepath.Join(projDir, ".docs", "current", "assets")
			advanceOrigin(t, origin, "content/assets/a.png", cliPNG+"theirs")
			advanceOrigin(t, origin, "content/assets/b.svg", "<svg>theirs</svg>")
			newFeature(t, projDir, "Outra", 2) // moves the snapshot past them
			mustWrite(t, filepath.Join(assets, "a.png"), cliPNG+"mine")
			mustWrite(t, filepath.Join(assets, "b.svg"), "<svg>mine</svg>")

			out, err := execCerne(t, "push", "--dir", projDir)
			if !errors.Is(err, app.ErrConflict) {
				t.Fatalf("push = %v, want a conflict\n%s", err, out)
			}
			for _, want := range []string{"content/assets/a.png", "content/assets/b.svg", "bytes", "sha256"} {
				if !strings.Contains(out, want) {
					t.Errorf("conflict lacks %q:\n%s", want, out)
				}
			}
			for _, bytesShown := range []string{"IHDR", "<svg>"} {
				if strings.Contains(out, bytesShown) {
					t.Errorf("conflict shows image bytes %q:\n%s", bytesShown, out)
				}
			}
			verify := filepath.Join(t.TempDir(), "verify")
			if err := gitback.Clone(origin, verify); err != nil {
				t.Fatal(err)
			}
			wantFile(t, filepath.Join(verify, "content", "assets", "a.png"), cliPNG+"theirs")

			// the pull stashes theirs; push refuses until it is reconciled
			if _, err := execCerne(t, "pull", "--okf="+okf, "--dir", projDir); !errors.Is(err, app.ErrConflict) {
				t.Fatalf("pull = %v", err)
			}
			if _, err := execCerne(t, "push", "--dir", projDir); !errors.Is(err, errUnreconciledConflict) {
				t.Fatalf("push = %v, want the unreconciled refusal", err)
			}
		})
	}
}

// F-0760 crit. 12: the staged lint sees the new image.
func TestStagedLintSeesNewAsset(t *testing.T) {
	projDir, _, repoDir, specPath := pulledProject(t)
	mustWrite(t, specPath, "---\ncerne_id: F-0001\n---\n\n# P\n\n![a](../../assets/a.png)\n")
	broken := func() bool {
		root, _, cleanup, err := stagedLintRoot(repoDir, projDir, false)
		if err != nil {
			t.Fatal(err)
		}
		defer cleanup()
		_, err = os.Stat(filepath.Join(root, "content", "assets", "a.png"))
		return err != nil
	}
	if !broken() {
		t.Fatal("image present before it was added")
	}
	mustWriteAt(t, filepath.Join(projDir, ".docs", "current", "assets", "a.png"), cliPNG)
	if broken() {
		t.Error("the staged tree lacks the new image")
	}
}

func execCerneOKOut(t *testing.T, args ...string) string {
	t.Helper()
	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

// fileNames are the names in dir as the disk spells them.
func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// F-0760 crit. 9: an unsent Foto.PNG and a new backend foto.png are the same
// file to a disk that ignores case. The remote copy is stashed, and the rename
// push suggests does not overwrite it.
func TestPullAssetOtherSpellingIsAConflict(t *testing.T) {
	projDir, origin, _, _ := pulledProject(t)
	assets := filepath.Join(projDir, ".docs", "current", "assets")
	mine, theirs := cliPNG+"mine", cliPNG+"theirs"
	mustWriteAt(t, filepath.Join(assets, "Foto.PNG"), mine)
	advanceOrigin(t, origin, "content/assets/foto.png", theirs)
	stash := filepath.Join(projDir, ".docs", ".conflicts", "current", "assets")

	for _, pull := range []string{"first", "second"} {
		out, err := execCerne(t, "pull", "--dir", projDir)
		if !errors.Is(err, app.ErrConflict) {
			t.Fatalf("%s pull = %v, want a conflict\n%s", pull, err, out)
		}
		if got := fileNames(t, assets); len(got) != 1 || got[0] != "Foto.PNG" {
			t.Fatalf("%s pull: assets = %v, want only Foto.PNG", pull, got)
		}
		wantFile(t, filepath.Join(assets, "Foto.PNG"), mine)
		if got := fileNames(t, stash); len(got) != 1 || got[0] != "foto.png" {
			t.Fatalf("%s pull: stash = %v, want foto.png", pull, got)
		}
		wantFile(t, filepath.Join(stash, "foto.png"), theirs)
	}

	if err := os.Rename(filepath.Join(assets, "Foto.PNG"), filepath.Join(assets, "foto.png")); err != nil {
		t.Fatal(err)
	}
	refused := func() {
		t.Helper()
		if out, err := execCerne(t, "push", "--dir", projDir); !errors.Is(err, errUnreconciledConflict) {
			t.Fatalf("push = %v, want the unreconciled refusal\n%s", err, out)
		}
		verify := filepath.Join(t.TempDir(), "verify")
		if err := gitback.Clone(origin, verify); err != nil {
			t.Fatal(err)
		}
		wantFile(t, filepath.Join(verify, "content", "assets", "foto.png"), theirs)
	}
	refused()
	// a later pull keeps both
	if _, err := execCerne(t, "pull", "--dir", projDir); !errors.Is(err, app.ErrConflict) {
		t.Fatalf("pull after the rename = %v", err)
	}
	wantFile(t, filepath.Join(assets, "foto.png"), mine)
	wantFile(t, filepath.Join(stash, "foto.png"), theirs)
	refused()
}

// F-0760 crit. 10: an image push refuses neither blocks the push of one other
// document nor reads as a send in the staged lint.
func TestRefusedAssetElsewhere(t *testing.T) {
	projDir, _, repoDir, specPath := pulledProject(t)
	spec := "---\ncerne_id: F-0001\n---\n\n# P\n\nEdit.\n"
	mustWrite(t, specPath, spec)
	mustWriteAt(t, filepath.Join(projDir, ".docs", "current", "assets", "fake.png"), "not an image")

	out, err := execCerne(t, "lint", "--staged", "--dir", projDir)
	if !errors.Is(err, app.ErrAsset) || !strings.Contains(err.Error(), "current/assets/fake.png") ||
		!strings.Contains(err.Error(), "content is not image/png") || strings.Contains(err.Error()+out, "sent") {
		t.Fatalf("lint --staged = %v\n%s", err, out)
	}

	err = runPush(newPushCmd(), projDir, false, false, "", "current/features/F-0001-parcelamento/spec.md")
	if err != nil {
		t.Fatalf("push of one document: %v", err)
	}
	wantFile(t, filepath.Join(repoDir, "content", "features", "F-0001", "spec.md"), spec)

	// the ordinary push still refuses whole
	mustWrite(t, specPath, spec+"More.\n")
	_, err = execCerne(t, "push", "--dir", projDir)
	if !errors.Is(err, app.ErrAsset) || !strings.Contains(err.Error(), "nothing sent") {
		t.Fatalf("push = %v", err)
	}
	wantFile(t, filepath.Join(repoDir, "content", "features", "F-0001", "spec.md"), spec)
}

// F-0760 crit. 9: with two unsent spellings of one pulled image, the second
// finds the pulled file already gone, on a disk that tells case apart. The pull
// must not stop there: it has rebuilt .docs/ and still holds unsent edits.
func TestReapplyAssetPulledCopyAlreadyGone(t *testing.T) {
	docs := t.TempDir()
	rel := "current/assets/FOTO.png"
	stashed, err := reapplyAsset(docs, rel, map[string][]byte{rel: []byte("mine")}, nil,
		map[string]string{"current/assets/foto.png": sha256OfString("theirs")})
	if err != nil || stashed != "" {
		t.Fatalf("reapplyAsset = %q, %v", stashed, err)
	}
	wantFile(t, filepath.Join(docs, "current", "assets", "FOTO.png"), "mine")
}

// F-0760 crit. 9, 10: push does not send an image that differs only in case
// from one the backend holds, which this .docs/ never received: to a disk that
// ignores case they are one file.
func TestPushRefusesAssetOtherSpellingAtBackend(t *testing.T) {
	projDir, origin, _, specPath := pulledProject(t)
	advanceOrigin(t, origin, "content/assets/Foto.PNG", cliPNG+"theirs")
	spec := "---\ncerne_id: F-0001\n---\n\n# P\n\nEdit.\n"
	mustWrite(t, specPath, spec)
	mustWriteAt(t, filepath.Join(projDir, ".docs", "current", "assets", "foto.png"), cliPNG+"mine")
	before, err := gitback.HeadSHA(origin)
	if err != nil {
		t.Fatal(err)
	}

	out, err := execCerne(t, "push", "--dir", projDir)
	sum := sha256OfString(cliPNG + "mine")[:8]
	for _, want := range []string{"content/assets/foto.png", "Foto.PNG", "rename yours to foto-" + sum + ".png", "nothing sent"} {
		if !errors.Is(err, app.ErrAsset) || !strings.Contains(err.Error(), want) {
			t.Fatalf("push = %v, want ErrAsset with %q\n%s", err, want, out)
		}
	}
	if after, _ := gitback.HeadSHA(origin); after != before {
		t.Error("something was sent")
	}

	// one other document still goes
	if err := runPush(newPushCmd(), projDir, false, false, "", "current/features/F-0001-parcelamento/spec.md"); err != nil {
		t.Fatalf("push of one document: %v", err)
	}
}

// F-0760 crit. 10: the dry run of one document behaves like its push: an image
// refused elsewhere does not fail it.
func TestRefusedAssetElsewhereDryRunOfOne(t *testing.T) {
	projDir, _, _, specPath := pulledProject(t)
	mustWrite(t, specPath, "---\ncerne_id: F-0001\n---\n\n# P\n\nEdit.\n")
	mustWriteAt(t, filepath.Join(projDir, ".docs", "current", "assets", "fake.png"), "not an image")

	err := runPush(newPushCmd(), projDir, true, false, "", "current/features/F-0001-parcelamento/spec.md")
	// the fixture's thin spec may still fail the dry run's lint; the image must not
	if errors.Is(err, app.ErrAsset) {
		t.Fatalf("dry run of one document: %v", err)
	}
	// the ordinary dry run still refuses it
	if _, err := execCerne(t, "push", "--dry-run", "--dir", projDir); !errors.Is(err, app.ErrAsset) {
		t.Fatalf("push --dry-run = %v", err)
	}
}
