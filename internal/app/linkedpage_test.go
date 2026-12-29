package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

func pageNames(t *testing.T, projDir string) []string {
	t.Helper()
	list, err := project.LinkedBases(projDir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, b := range list {
		names = append(names, b.Name)
	}
	return names
}

func wantRefusal(t *testing.T, err error, code, field string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no refusal, want %s", code)
	}
	if c, f := BaseRefusal(err); c != code || f != field {
		t.Fatalf("BaseRefusal(%v) = %q %q, want %q %q", err, c, f, code, field)
	}
}

// F-0768 crit. 2, 6: a base is shown with what it holds, the date of the copy
// and, when the backend does not answer, the state and the reason apart.
func TestLinkedViewBases(t *testing.T) {
	o := newLinkedOwner(t, "keep it small")
	if err := store.SaveNote(o.clone, store.Note{ID: "N-0002", Title: "with a component", State: domain.NoteActive, Components: []string{"api"}}); err != nil {
		t.Fatal(err)
	}
	o.publish()
	gone := project.LinkedBase{Name: "gone", Backend: filepath.Join(t.TempDir(), "nothing.git"), Branch: "main"}
	dir := linkedReader(t, o.base("plat"), gone)
	refresh(t, dir, o.base("plat"))
	if err := RefreshBase(dir, gone); err == nil {
		t.Fatal("a backend that is not there refreshed")
	}
	views, err := ViewBases(dir)
	if err != nil || len(views) != 2 {
		t.Fatalf("ViewBases = %+v, %v", views, err)
	}
	p := views[0]
	if p.Name != "plat" || p.Address != filepath.ToSlash(o.origin) || p.Branch != "main" || p.Counts["note"] != 2 ||
		p.SyncedAt == nil || p.FailedAt != nil || p.State != "" || !slices.Equal(p.Available, []BaseComponent{{"api", 1}}) {
		t.Fatalf("plat = %+v", p)
	}
	if g := views[1]; g.State != "no_copy" || g.Reason == "" || g.SyncedAt != nil || g.Counts != nil {
		t.Fatalf("gone = %+v", g)
	}
	// A copy whose backend went away keeps its date and says why.
	if err := os.RemoveAll(o.origin); err != nil {
		t.Fatal(err)
	}
	_ = RefreshBase(dir, o.base("plat"))
	views, _ = ViewBases(dir)
	if p := views[0]; p.State != "update_failed" || p.Reason == "" || p.SyncedAt == nil || p.FailedAt == nil || p.FailedAt.Before(*p.SyncedAt) {
		t.Fatalf("plat without its backend = %+v", p)
	}
	b := openBase(dir, o.base("plat"))
	if want := "base plat could not be updated (" + b.Reason + "); the copy in use is from " + CopyDate(b.SyncedAt); b.Notice != want {
		t.Fatalf("Notice = %q, want %q", b.Notice, want)
	}
}

// F-0768 crit. 2: no user of an address reaches the screen.
func TestLinkedShownAddressHasNoUser(t *testing.T) {
	for in, want := range map[string]string{
		"git@host.example:team/plat.git":         "host.example:team/plat.git",
		"ssh://git@host.example/team/plat.git":   "ssh://host.example/team/plat.git",
		"https://host.example/team/a@b/plat.git": "https://host.example/team/a@b/plat.git",
		"../plat.git":                            "../plat.git",
	} {
		if got := shownAddress(in); got != want {
			t.Errorf("shownAddress(%q) = %q, want %q", in, got, want)
		}
	}
	got := HideAddressUser("ssh: git@host.example: Permission denied for git@host.example:team/plat.git", "git@host.example:team/plat.git")
	if strings.Contains(got, "git@") {
		t.Fatalf("HideAddressUser left the user: %q", got)
	}
}

// F-0768 crit. 3: the order is the whole list of names, and another one is
// refused without writing.
func TestLinkedOrder(t *testing.T) {
	o, other := newLinkedOwner(t, "a"), newLinkedOwner(t, "b")
	dir := linkedReader(t, o.base("plat"), other.base("ops"))
	for _, stale := range [][]string{{"ops"}, {"ops", "ops"}, {"ops", "plat", "new"}} {
		wantRefusal(t, OrderBases(dir, stale), "changed", "")
	}
	if got := pageNames(t, dir); !slices.Equal(got, []string{"plat", "ops"}) {
		t.Fatalf("a refused order wrote: %v", got)
	}
	if err := OrderBases(dir, []string{"ops", "plat"}); err != nil {
		t.Fatal(err)
	}
	if got := pageNames(t, dir); !slices.Equal(got, []string{"ops", "plat"}) {
		t.Fatalf("order = %v", got)
	}
}

// F-0768 crit. 3, 9: the components of one base are chosen; what the registry
// refuses is refused, and an unknown base is ErrNoSuchBase.
func TestLinkedSetComponents(t *testing.T) {
	o := newLinkedOwner(t, "a")
	dir := linkedReader(t, o.base("plat"))
	if err := SetBaseComponents(dir, "plat", []string{"api", "web"}); err != nil {
		t.Fatal(err)
	}
	list, _ := project.LinkedBases(dir)
	if !slices.Equal(list[0].Components, []string{"api", "web"}) {
		t.Fatalf("components = %v", list[0].Components)
	}
	wantRefusal(t, SetBaseComponents(dir, "plat", []string{strings.Repeat("x", 300)}), "too_long", "components")
	if err := SetBaseComponents(dir, "nope", nil); !errors.Is(err, ErrNoSuchBase) {
		t.Fatalf("unknown base = %v", err)
	}
	if err := SetBaseComponents(dir, "plat", nil); err != nil {
		t.Fatal(err)
	}
	if list, _ := project.LinkedBases(dir); len(list[0].Components) != 0 {
		t.Fatalf("components not cleared: %v", list[0].Components)
	}
}

// F-0768 crit. 4, 9: a refused link names the field to correct, with the
// command's own words, and never repeats a refused address.
func TestLinkedLinkRefusals(t *testing.T) {
	o := newLinkedOwner(t, "a")
	dir := linkedReader(t)
	for _, c := range []struct{ name, url, branch, code, field string }{
		{"", o.origin, "", "required", "name"},
		{"Bad Name", o.origin, "", "name_invalid", "name"},
		{"wiki", o.origin, "", "name_reserved", "name"},
		{"plat", "", "", "backend_required", "backend"},
		{"plat", "https://u:pw@host.example/x.git", "", "backend_secret", "backend"},
		{"plat", "https://host.example:port/x", "", "backend_invalid", "backend"},
		{"plat", o.origin, "bad branch", "branch_invalid", "branch"},
		{"plat", "/srv/reader.git", "", "own_backend", "backend"},
		{"plat", filepath.Join(t.TempDir(), "no.git"), "", "access", "backend"},
		{"plat", o.origin, "nobranch", "not_a_backend", "backend"},
	} {
		_, err := LinkBase(dir, c.name, c.url, c.branch)
		wantRefusal(t, err, c.code, c.field)
		if strings.Contains(err.Error(), "pw@") {
			t.Fatalf("echoed: %v", err)
		}
	}
	if _, err := LinkBase(dir, "plat", o.origin, ""); err != nil {
		t.Fatal(err)
	}
	_, err := LinkBase(dir, "plat", newLinkedOwner(t, "b").origin, "")
	wantRefusal(t, err, "duplicate", "name")
	_, err = LinkBase(dir, "again", o.origin, "")
	wantRefusal(t, err, "already_linked", "backend")
	wantRefusal(t, RefreshNamedBase(dir, "nope"), "no_such_base", "")
}

// F-0768 crit. 4: a change made while the first copy ran is not undone.
func TestLinkedLinkKeepsWhatChangedMeanwhile(t *testing.T) {
	first, second := newLinkedOwner(t, "a"), newLinkedOwner(t, "b")
	dir := linkedReader(t, first.base("plat"))
	afterBaseCopy = func() {
		if err := UnlinkBase(dir, "plat"); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { afterBaseCopy = func() {} }()
	if _, err := LinkBase(dir, "ops", second.origin, ""); err != nil {
		t.Fatal(err)
	}
	if got := pageNames(t, dir); !slices.Equal(got, []string{"ops"}) {
		t.Fatalf("list = %v, want the unlink kept", got)
	}
}

// F-0768 crit. 5: the documents of the project that cite a base.
func TestLinkedCitingDocs(t *testing.T) {
	repo := t.TempDir()
	o := linkedOwner{t: t, clone: repo}
	o.write("content/notes/N-0001.md", "see plat:N-0136\n")
	o.write("content/notes/N-0002.md", "nothing\n")
	got, err := CitingDocs(repo, "plat")
	if err != nil || !slices.Equal(got, []string{"content/notes/N-0001.md"}) {
		t.Fatalf("CitingDocs = %v, %v", got, err)
	}
}

// F-0768 crit. 6: a retry that did not try, or that found no branch, says so:
// only the text of the error loses the user of the address.
func TestLinkedRefreshNamedKeepsWhatFailed(t *testing.T) {
	o := newLinkedOwner(t, "a")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	copyDir, err := baseDir(dir, o.base("plat"))
	if err != nil {
		t.Fatal(err)
	}
	if err := gitback.WithLock(filepath.Join(copyDir, "lock"), func() error {
		wantRefusal(t, RefreshNamedBase(dir, "plat"), "busy", "")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "--git-dir", o.origin, "update-ref", "-d", "refs/heads/main").CombinedOutput(); err != nil {
		t.Fatalf("update-ref: %s %v", out, err)
	}
	wantRefusal(t, RefreshNamedBase(dir, "plat"), "not_a_backend", "backend")
}

// F-0768 crit. 9: a .cernerc that does not parse is an error of the list, never
// an empty one.
func TestLinkedViewBasesUnparsableConfig(t *testing.T) {
	dir := linkedReader(t)
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte("[knowledge\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	views, err := ViewBases(dir)
	if !errors.Is(err, project.ErrConfigParse) || views != nil {
		t.Fatalf("ViewBases = %+v, %v", views, err)
	}
}
