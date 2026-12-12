package gauntlet

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// refFixture: the checkout is on main; feature/x (two commits, the last one
// citing F-0001) was never checked out here.
func refFixture(t *testing.T) string {
	t.Helper()
	dir := fixture(t, "main", false)
	write(t, dir, "x_test.go", "package x\n// F-0001 crit. 1\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "feat: x (F-0001)")
	git(t, dir, "checkout", "-q", "main")
	return dir
}

func TestResolveRef(t *testing.T) { // F-0592 crit. 2
	dir := refFixture(t)
	if sha, err := ResolveRef(dir, "feature/x"); err != nil || len(sha) != 40 {
		t.Fatalf("ResolveRef = %q, %v", sha, err)
	}
	if _, err := ResolveRef(dir, "nope"); !errors.Is(err, ErrBadRef) || !strings.Contains(err.Error(), "ref not found: nope") {
		t.Fatalf("err = %v, want ErrBadRef", err)
	}
}

func TestDiffAtRefEqualsCheckout(t *testing.T) { // F-0592 crit. 1
	dir := refFixture(t)
	at, base, err := DiffAt(dir, "", "", nil, "feature/x")
	if err != nil || base != "main" || !strings.Contains(at, "x_test.go") {
		t.Fatalf("DiffAt = %q, %q, %v", at, base, err)
	}
	git(t, dir, "checkout", "-q", "feature/x")
	here, _, err := Diff(dir, "", "", nil)
	if err != nil || here != at {
		t.Fatalf("diff from the checkout differs from the ref's:\n%q\n%q (%v)", here, at, err)
	}
}

func TestCitesIDRange(t *testing.T) { // F-0592 crit. 4, 7
	dir := refFixture(t)
	for _, tc := range []struct {
		id   string
		want bool
	}{{"F-0001", true}, {"F-0002", false}} {
		if got, err := CitesID(dir, "main", "feature/x", tc.id); err != nil || got != tc.want {
			t.Errorf("CitesID(%s) = %v, %v; want %v", tc.id, got, err, tc.want)
		}
	}
	if got, _ := CitesID(dir, "main", "HEAD", "F-0001"); got { // main carries no commit of the feature
		t.Error("main cites F-0001")
	}
}

func TestReadDeliveryAtRef(t *testing.T) { // F-0592 crit. 6
	dir := refFixture(t)
	write(t, dir, "dirty.txt", "not committed\n")
	d, err := ReadDeliveryAt(dir, "", "feature/x")
	if err != nil {
		t.Fatal(err)
	}
	sha, _ := ResolveRef(dir, "feature/x")
	if d.Head != sha || !d.Cites("F-0001") || len(d.Dirty) != 0 || !slices.Contains(d.Files, "x_test.go") {
		t.Fatalf("delivery = %+v", d)
	}
	if here, _ := ReadDelivery(dir, ""); len(here.Files) != 0 || len(here.Dirty) == 0 {
		t.Fatalf("the checkout read changed: %+v", here)
	}
}

func TestTreeFilesAndReadBlobs(t *testing.T) { // F-0592 crit. 5
	dir := refFixture(t)
	write(t, dir, "untracked_test.go", "// F-0001 crit. 9\n")
	files, err := TreeFiles(dir, "feature/x", "")
	if err != nil {
		t.Fatal(err)
	}
	var objs, paths []string
	for _, f := range files {
		objs, paths = append(objs, f.Object), append(paths, f.Path)
	}
	if !slices.Contains(paths, "x_test.go") || !slices.Contains(paths, "ui/dist/a.js") || slices.Contains(paths, "untracked_test.go") {
		t.Fatalf("paths = %v", paths)
	}
	blobs, err := ReadBlobs(dir, objs)
	if err != nil || len(blobs) != len(files) {
		t.Fatalf("ReadBlobs = %d blobs, %v", len(blobs), err)
	}
	for i, f := range files {
		if f.Path == "x_test.go" && string(blobs[i]) != "package x\n// F-0001 crit. 1\n" {
			t.Errorf("x_test.go = %q", blobs[i])
		}
		if int64(len(blobs[i])) != f.Size {
			t.Errorf("%s: %d bytes, listed %d", f.Path, len(blobs[i]), f.Size)
		}
	}
	// under a directory of the repository, the paths stay from its root
	sub, err := TreeFiles(dir, "feature/x", "ui")
	if err != nil || len(sub) != 1 || sub[0].Path != "ui/dist/a.js" {
		t.Fatalf("sub = %+v, %v", sub, err)
	}
	write(t, dir, "ui/local.txt", "x\n")
	if p, err := RepoPrefix(dir + "/ui"); err != nil || p != "ui/" {
		t.Errorf("RepoPrefix = %q, %v", p, err)
	}
}
