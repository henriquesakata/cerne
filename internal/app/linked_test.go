package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// linkedOwner is the project that owns a base: its bare backend and its own
// working clone.
type linkedOwner struct {
	t             *testing.T
	origin, clone string
}

func newLinkedOwner(t *testing.T, note string) linkedOwner {
	t.Helper()
	root := t.TempDir()
	o := linkedOwner{t, filepath.Join(root, "origin.git"), filepath.Join(root, "clone")}
	if err := gitback.InitBare(o.origin); err != nil {
		t.Fatal(err)
	}
	if err := gitback.Clone(o.origin, o.clone); err != nil {
		t.Fatal(err)
	}
	if err := store.InitLayout(o.clone, store.Project{Name: "Plat"}); err != nil {
		t.Fatal(err)
	}
	o.note("N-0001", note)
	return o
}

// note writes a note of the owner and publishes it.
func (o linkedOwner) note(id, title string) {
	o.t.Helper()
	if err := store.SaveNote(o.clone, store.Note{ID: id, Title: title, State: domain.NoteActive}); err != nil {
		o.t.Fatal(err)
	}
	o.write("content/notes/"+id+".md", "# "+title+"\n\nThe body of "+title+".\n")
	o.publish()
}

func (o linkedOwner) write(rel, body string) {
	o.t.Helper()
	p := filepath.Join(o.clone, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		o.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		o.t.Fatal(err)
	}
}

func (o linkedOwner) publish() {
	o.t.Helper()
	if _, err := gitback.CommitAndPush(o.clone, "owner change"); err != nil {
		o.t.Fatal(err)
	}
}

func (o linkedOwner) base(name string) project.LinkedBase {
	return project.LinkedBase{Name: name, Backend: o.origin, Branch: "main"}
}

// linkedReader is a project directory linking bases, on its own cache.
func linkedReader(t *testing.T, bases ...project.LinkedBase) string {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	dir := t.TempDir()
	cernerc := "project_id = \"reader\"\nbackend = \"/srv/reader.git\"\n"
	if len(bases) > 0 {
		var rows []string
		for _, b := range bases {
			rows = append(rows, "{name = \""+b.Name+"\", backend = \""+filepath.ToSlash(b.Backend)+"\"}")
		}
		cernerc += "[knowledge]\nbases = [" + strings.Join(rows, ", ") + "]\n"
	}
	if err := os.WriteFile(filepath.Join(dir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func openOne(t *testing.T, projDir string) Base {
	t.Helper()
	bases, _ := OpenBases(projDir)
	if len(bases) != 1 {
		t.Fatalf("OpenBases = %+v, want one", bases)
	}
	return bases[0]
}

func noteTitle(t *testing.T, b Base) string {
	t.Helper()
	n, err := store.LoadNote(b.RepoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	return n.Title
}

func refresh(t *testing.T, projDir string, b project.LinkedBase) {
	t.Helper()
	if err := RefreshBase(projDir, b); err != nil {
		t.Fatalf("RefreshBase: %v", err)
	}
}

// F-0763 crit. 13, 12: the copy is read only with its index whole, in a folder
// of its own, apart from any project's cache.
func TestLinkedRefreshBuildsTheCopyWithItsIndex(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	b := openOne(t, dir)
	if b.RepoDir != "" || !strings.Contains(b.Notice, "not consulted") {
		t.Fatalf("before the first copy: %+v", b)
	}
	refresh(t, dir, o.base("plat"))
	b = openOne(t, dir)
	if b.Name != "plat" || b.Notice != "" || b.SyncedAt.IsZero() || noteTitle(t, b) != "first" {
		t.Fatalf("after the copy: %+v", b)
	}
	cache := os.Getenv("CERNE_CACHE_DIR")
	if !strings.HasPrefix(b.RepoDir, filepath.Join(cache, "linked")+string(filepath.Separator)) {
		t.Fatalf("copy at %s, want under %s/linked", b.RepoDir, cache)
	}
	res, err := index.Search(b.IndexPath, "first", 5)
	if err != nil || len(res) == 0 {
		t.Fatalf("index of the copy: %v, %v", res, err)
	}
	// The same address and branch is one copy for every project on the machine.
	other := linkedReader(t, o.base("renamed"))
	t.Setenv("CERNE_CACHE_DIR", cache)
	if got := openOne(t, other); got.RepoDir != b.RepoDir {
		t.Fatalf("second project: %s, want the same copy %s", got.RepoDir, b.RepoDir)
	}
}

// F-0763 crit. 10, 14: an update swaps the copy whole: the old generation stays
// readable, the index follows the change, and nothing older than it is kept.
func TestLinkedRefreshSwapsGenerations(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	first := openOne(t, dir)
	o.note("N-0001", "second")
	o.note("N-0002", "uniqueword")
	refresh(t, dir, o.base("plat"))
	second := openOne(t, dir)
	if second.RepoDir == first.RepoDir || noteTitle(t, second) != "second" || noteTitle(t, first) != "first" {
		t.Fatalf("first %s=%q second %s=%q", first.RepoDir, noteTitle(t, first), second.RepoDir, noteTitle(t, second))
	}
	if res, err := index.Search(second.IndexPath, "uniqueword", 5); err != nil || len(res) != 1 {
		t.Fatalf("index after the update: %v, %v", res, err)
	}
	if origin, err := gitback.OriginURL(second.RepoDir); err != nil || origin != o.origin {
		t.Fatalf("origin = %q, %v; want the reader's address", origin, err)
	}
	// Unchanged remote: no new generation.
	refresh(t, dir, o.base("plat"))
	if got := openOne(t, dir); got.RepoDir != second.RepoDir {
		t.Fatalf("an unchanged base made a new copy: %s", got.RepoDir)
	}
	o.note("N-0001", "third")
	refresh(t, dir, o.base("plat"))
	gens, err := filepath.Glob(filepath.Join(filepath.Dir(filepath.Dir(second.RepoDir)), "gen-*"))
	if err != nil || len(gens) != 2 {
		t.Fatalf("generations kept = %v, %v; want the current and the previous", gens, err)
	}
	if _, err := os.Stat(first.RepoDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the oldest generation stayed: %v", err)
	}
}

// F-0763 crit. 14: a reader during updates sees the old state or the new one,
// never a half.
func TestLinkedReadDuringUpdate(t *testing.T) {
	o := newLinkedOwner(t, "v0")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	reads := 0
	go func() {
		defer wg.Done()
		for {
			bases, _ := OpenBases(dir)
			if len(bases) != 1 || bases[0].RepoDir == "" {
				t.Errorf("read during an update: %+v", bases)
				return
			}
			n, err := store.LoadNote(bases[0].RepoDir, "N-0001")
			body, berr := os.ReadFile(filepath.Join(bases[0].RepoDir, "content", "notes", "N-0001.md"))
			// A generation two swaps old is gone: that reader reads again.
			if now, _ := OpenBases(dir); now[0].RepoDir != bases[0].RepoDir {
				continue
			}
			if err != nil || berr != nil || !strings.Contains(string(body), "body of "+n.Title+".") {
				t.Errorf("half a copy: %v %v %q %q", err, berr, n.Title, body)
				return
			}
			reads++
			select {
			case <-done:
				return
			default:
			}
		}
	}()
	for _, v := range []string{"v1", "v2", "v3"} {
		o.note("N-0001", v)
		refresh(t, dir, o.base("plat"))
	}
	close(done)
	wg.Wait()
	if reads == 0 {
		t.Fatal("the reader never read")
	}
}

// F-0763 crit. 14: two updates never run on the same copy: the second gives up
// and what is there is used.
func TestLinkedSecondRefreshGivesUp(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	copyDir, err := baseDir(dir, o.base("plat"))
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(copyDir, "lock")
	if err := os.WriteFile(lock, []byte("1\n0\nelsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o.note("N-0001", "second")
	if err := RefreshBase(dir, o.base("plat")); !errors.Is(err, errBaseBusy) {
		t.Fatalf("err = %v, want errBaseBusy", err)
	}
	if b := openOne(t, dir); noteTitle(t, b) != "first" || b.Notice != "" {
		t.Fatalf("after giving up: %+v", b)
	}
}

// F-0763 crit. 12: a process killed in the middle of the first copy leaves a
// stale lock and half a folder; neither is read, and the next one copies.
func TestLinkedRefreshAfterAKilledFirstCopy(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	copyDir, err := baseDir(dir, o.base("plat"))
	if err != nil {
		t.Fatal(err)
	}
	half := filepath.Join(copyDir, "gen-half", "repo")
	if err := os.MkdirAll(half, 0o755); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(copyDir, "lock")
	if err := os.WriteFile(lock, []byte("1\n0\nelsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	if b := openOne(t, dir); b.RepoDir != "" {
		t.Fatalf("half a copy was opened: %+v", b)
	}
	refresh(t, dir, o.base("plat"))
	if b := openOne(t, dir); noteTitle(t, b) != "first" {
		t.Fatalf("after the retry: %+v", b)
	}
	if _, err := os.Stat(half); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the half folder stayed: %v", err)
	}
}

// F-0763 crit. 11: a base that cannot be updated says how old the copy is; one
// with no copy says it was not consulted, never that a document does not exist.
func TestLinkedUnreachableBaseSaysSo(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	gone := o.origin + ".away"
	if err := os.Rename(o.origin, gone); err != nil {
		t.Fatal(err)
	}
	if err := RefreshBase(dir, o.base("plat")); err == nil {
		t.Fatal("RefreshBase of an unreachable base succeeded")
	}
	b := openOne(t, dir)
	want := "the copy in use is from " + b.SyncedAt.UTC().Format("2006-01-02 15:04 UTC")
	if noteTitle(t, b) != "first" || !strings.Contains(b.Notice, "plat could not be updated") || !strings.Contains(b.Notice, want) {
		t.Fatalf("unreachable with a copy: %+v", b)
	}
	if _, notices := OpenBases(dir); len(notices) != 1 || notices[0] != b.Notice {
		t.Fatalf("notices = %v", notices)
	}
	// A success clears it.
	if err := os.Rename(gone, o.origin); err != nil {
		t.Fatal(err)
	}
	refresh(t, dir, o.base("plat"))
	if b := openOne(t, dir); b.Notice != "" {
		t.Fatalf("notice after a success: %q", b.Notice)
	}
	// No copy and unreachable.
	none := project.LinkedBase{Name: "gone", Backend: o.origin + ".nothing", Branch: "main"}
	dir = linkedReader(t, none)
	if err := RefreshBase(dir, none); err == nil {
		t.Fatal("RefreshBase of nothing succeeded")
	}
	if b := openOne(t, dir); b.RepoDir != "" || !strings.Contains(b.Notice, "gone was not consulted") || strings.Contains(b.Notice, "does not exist on") {
		t.Fatalf("no copy: %+v", b)
	}
}

// F-0763 crit. 2: a repository that is not a cerne backend is refused and
// nothing of it is read.
func TestLinkedRefreshRefusesAForeignRepository(t *testing.T) {
	root := t.TempDir()
	origin, clone := filepath.Join(root, "o.git"), filepath.Join(root, "c")
	if err := gitback.InitBare(origin); err != nil {
		t.Fatal(err)
	}
	if err := gitback.Clone(origin, clone); err != nil {
		t.Fatal(err)
	}
	b := project.LinkedBase{Name: "x", Backend: origin, Branch: "main"}
	dir := linkedReader(t, b)
	if err := RefreshBase(dir, b); !errors.Is(err, errNotABackend) {
		t.Fatalf("empty repository: err = %v, want errNotABackend", err)
	}
	o := linkedOwner{t, origin, clone}
	o.write("README.md", "code\n")
	o.publish()
	if err := RefreshBase(dir, b); !errors.Is(err, errNotABackend) {
		t.Fatalf("code repository: err = %v, want errNotABackend", err)
	}
	if got := openOne(t, dir); got.RepoDir != "" {
		t.Fatalf("opened: %+v", got)
	}
}

// F-0763 crit. 13: the owner on SSH and a reader on HTTPS are one copy, and
// another branch is another.
func TestLinkedCopyFolderByAddressAndBranch(t *testing.T) {
	dir := linkedReader(t)
	at := func(backend, branch string) string {
		t.Helper()
		d, err := baseDir(dir, project.LinkedBase{Name: "a", Backend: backend, Branch: branch})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if at("git@h.example:o/r.git", "main") != at("https://h.example/o/r", "main") {
		t.Error("SSH and HTTPS of one repository must share the copy")
	}
	if at("git@h.example:o/r.git", "main") == at("git@h.example:o/r.git", "other") {
		t.Error("another branch is another copy")
	}
}

// F-0763 crit. 17: the bases of a linked base do not come in; two projects
// linked to each other work.
func TestLinkedBasesOfABaseDoNotComeIn(t *testing.T) {
	o := newLinkedOwner(t, "first")
	third := newLinkedOwner(t, "third")
	o.write(".cernerc", "project_id = \"plat\"\nbackend = \"x\"\n[knowledge]\nbases = [{name = \"t\", backend = \""+filepath.ToSlash(third.origin)+"\"}]\n")
	o.publish()
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	bases, notices := OpenBases(dir)
	if len(bases) != 1 || len(notices) != 0 {
		t.Fatalf("OpenBases = %+v, %v; want only plat", bases, notices)
	}
}

// F-0763 crit. 18: without the key, nothing.
func TestLinkedNoneWithoutTheKey(t *testing.T) {
	dir := linkedReader(t)
	if bases, notices := OpenBases(dir); bases != nil || notices != nil {
		t.Fatalf("OpenBases = %+v, %v", bases, notices)
	}
}

// F-0763 crit. 11, 14: a copy whose index another version of cerne built is
// not consulted, and reading never rebuilds it; the next update does.
func TestLinkedIndexOfAnotherVersion(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	db := openOne(t, dir).IndexPath
	if err := os.Rename(db, filepath.Join(filepath.Dir(db), "index-00000000.db")); err != nil {
		t.Fatal(err)
	}
	b := openOne(t, dir)
	if b.RepoDir != "" || !strings.Contains(b.Notice, "another version of cerne") {
		t.Fatalf("other schema: %+v", b)
	}
	if _, err := os.Stat(db); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reading built an index")
	}
	refresh(t, dir, o.base("plat"))
	if b := openOne(t, dir); b.RepoDir == "" {
		t.Fatalf("after the update: %+v", b)
	}
}

// F-0763 crit. 2: a link that fails leaves no trace in a copy another project
// of the machine reads: that project is not told its base failed.
func TestLinkedFailedLinkLeavesTheSharedCopy(t *testing.T) {
	o := newLinkedOwner(t, "first")
	dir := linkedReader(t, o.base("plat"))
	refresh(t, dir, o.base("plat"))
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, ".cernerc"), []byte("project_id = \"other\"\nbackend = \"/srv/other.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	away := o.origin + ".away"
	if err := os.Rename(o.origin, away); err != nil {
		t.Fatal(err)
	}
	if _, err := LinkBase(other, "p", o.origin, ""); err == nil {
		t.Fatal("linked a backend that is away")
	}
	if b := openOne(t, dir); b.Notice != "" {
		t.Errorf("the other project is told: %s", b.Notice)
	}
}
