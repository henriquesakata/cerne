package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/store"
)

// searchedBases links one base per name, each owner holding the notes given
// (N-0001 upwards), and returns them copied and open.
func searchedBases(t *testing.T, names []string, notes map[string][]string) ([]Base, map[string]linkedOwner, string) {
	t.Helper()
	owners := map[string]linkedOwner{}
	for _, n := range names {
		o := newLinkedOwner(t, notes[n][0])
		for i, title := range notes[n][1:] {
			o.note("N-000"+string(rune('2'+i)), title)
		}
		owners[n] = o
	}
	dir := linkedReader(t)
	rows := []string{}
	for _, n := range names {
		rows = append(rows, "{name = \""+n+"\", backend = \""+owners[n].origin+"\"}")
	}
	cernerc := "project_id = \"reader\"\nbackend = \"/srv/reader.git\"\n[knowledge]\nbases = [" + strings.Join(rows, ", ") + "]\n"
	if err := os.WriteFile(dir+"/.cernerc", []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		refresh(t, dir, owners[n].base(n))
	}
	bases, notices := OpenBases(dir)
	if len(bases) != len(names) || len(notices) != 0 {
		t.Fatalf("bases %+v %v", bases, notices)
	}
	return bases, owners, dir
}

func groupIDs(g BaseGroup) string {
	var ids []string
	for _, r := range g.Items {
		ids = append(ids, r.EntityID)
	}
	return g.Base + "=" + strings.Join(ids, ",")
}

// F-0764 crit. 1, 2, 3, 4: a group per base with an answer, in the order of the
// configuration, each line with its base's id, at most 3 per base and 6 in all
// with the rest counted; the bases that cover the question take the places
// first.
func TestLinkedSearchGroups(t *testing.T) {
	covering := []string{"cpf field mask rule", "cpf field mask on forms", "cpf field mask in reports", "cpf field mask for exports",
		"deploy window", "retry queue", "night batch", "backup policy", "release notes"}
	bases, _, _ := searchedBases(t, []string{"loose", "plat", "web", "none"}, map[string][]string{
		"loose": {"cpf field of the old importer"},
		"plat":  covering,
		"web":   covering,
		"none":  {"deploy window"},
	})
	got := SearchBases(bases, "cpf field mask", 3, 6)
	if len(got) != 3 {
		t.Fatalf("groups = %+v", got)
	}
	for i, want := range []struct {
		base      string
		covers    bool
		shown, lf int
	}{{"loose", false, 0, 1}, {"plat", true, 3, 1}, {"web", true, 3, 1}} {
		g := got[i]
		if g.Base != want.base || g.Covers != want.covers || len(g.Items) != want.shown || g.Left != want.lf {
			t.Errorf("group %d = %s covers=%v left=%d, want %+v", i, groupIDs(g), g.Covers, g.Left, want)
		}
		for _, r := range g.Items {
			if !strings.HasPrefix(r.EntityID, g.Base+":N-000") || strings.Contains(r.Snippet, "\n") {
				t.Errorf("line of %s: %q %q", g.Base, r.EntityID, r.Snippet)
			}
		}
	}
	// crit. 5: no cap lists everything.
	one := SearchBases(bases[1:2], "cpf field mask", -1, -1)
	if len(one) != 1 || len(one[0].Items) != 4 || one[0].Left != 0 {
		t.Fatalf("uncapped: %+v", one)
	}
}

// F-0764 crit. 3: only knowledge in force: no card, no wiki page, nothing
// abandoned; a title citing an id carries the base's name. Each base swaps the
// words with its own glossary.
func TestLinkedSearchKindsAndGlossary(t *testing.T) {
	bases, owners, dir := searchedBases(t, []string{"plat"}, map[string][]string{"plat": {"masked input follows N-0002"}})
	o := owners["plat"]
	if err := store.SaveNote(o.clone, store.Note{ID: "N-0003", Title: "masked input old", State: domain.NoteSuperseded, SupersededBy: "N-0001"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveNote(o.clone, store.Note{ID: "N-0004", Title: "masked input", State: domain.NoteActive, Components: []string{domain.GlossaryComponent}, Forbid: []string{"cpfbox"}}); err != nil {
		t.Fatal(err)
	}
	o.write("content/notes/N-0003.md", "masked input old\n")
	o.write("content/notes/N-0004.md", "masked input\n")
	o.write("content/wiki/lessons/forms.md", "# masked input page\n\nmasked input\n")
	o.publish()
	refresh(t, dir, o.base("plat"))
	bases, _ = OpenBases(dir)
	got := SearchBases(bases, "cpfbox", 3, 6)
	if len(got) != 1 {
		t.Fatalf("groups = %+v", got)
	}
	var lines []string
	for _, r := range got[0].Items {
		lines = append(lines, r.EntityID+" "+r.Title)
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, "plat:N-0001 masked input follows plat:N-0002") || strings.Contains(all, "old") || strings.Contains(all, "page") {
		t.Errorf("lines:\n%s", all)
	}
	if len(got[0].Swaps) != 1 || got[0].Swaps[0].Note != "plat:N-0004" {
		t.Errorf("swaps: %+v", got[0].Swaps)
	}
}

// F-0764 crit. 5: the id of a base opens its document, abandoned or not.
func TestLinkedSearchByID(t *testing.T) {
	bases, _, _ := searchedBases(t, []string{"plat"}, map[string][]string{"plat": {"platform rule", "another rule about 0001"}})
	got := SearchBases(bases, "plat:N-0001", 3, 6)
	if len(got) != 1 || !got[0].ByID || groupIDs(got[0]) != "plat=plat:N-0001" {
		t.Fatalf("by id: %+v", got)
	}
	if got := SearchBases(bases, "plat:N-0009", 3, 6); len(got) != 0 {
		t.Fatalf("unknown id: %+v", got)
	}
}

// F-0764 crit. 6: a base with no copy or an unreadable index is reported as not
// consulted, with no items, and the others still answer.
func TestLinkedSearchNotConsulted(t *testing.T) {
	bases, _, _ := searchedBases(t, []string{"plat", "web"}, map[string][]string{"plat": {"cpf field mask"}, "web": {"cpf field mask"}})
	if err := os.WriteFile(bases[0].IndexPath, []byte("not a database, at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := Base{LinkedBase: bases[1].LinkedBase, Notice: "base gone was not consulted: no copy"}
	gone.Name = "gone"
	got := SearchBases(append(bases, gone), "cpf field mask", 3, 6)
	if len(got) != 3 || got[1].Base != "web" || len(got[1].Items) != 1 {
		t.Fatalf("groups = %+v", got)
	}
	for _, g := range []BaseGroup{got[0], got[2]} {
		if !g.Failed || len(g.Items) != 0 || g.Left != 0 || !strings.Contains(g.Notice, "was not consulted") {
			t.Errorf("group %+v", g)
		}
	}
}

// damagedInTheMiddle is the index at path with one page overwritten that the
// cheap check does not read.
func damagedInTheMiddle(t *testing.T, path string) []byte {
	t.Helper()
	whole, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const page = 4096
	probe := filepath.Join(t.TempDir(), "probe.db")
	for at := page; at+page <= len(whole); at += page {
		data := slices.Clone(whole)
		copy(data[at:at+page], bytes.Repeat([]byte{0xAB}, page))
		if err := os.WriteFile(probe, data, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := index.SearchCurrent(probe, "cpf field mask", -1); err != nil && index.HasWorks(probe) {
			return data
		}
	}
	t.Fatal("no page breaks a search and passes the cheap check")
	return nil
}

// F-0764 crit. 6: a search that cannot read an index leaves a mark beside it,
// and the next update builds a new generation, though the base did not change.
func TestLinkedRefreshRebuildsABrokenIndex(t *testing.T) {
	bases, owners, dir := searchedBases(t, []string{"plat"}, map[string][]string{"plat": {
		"cpf field mask", "deploy window", "retry queue", "night batch", "backup policy", "release notes", "log rotation", "cache warmup", "error budget"}})
	whole, err := os.ReadFile(bases[0].IndexPath)
	if err != nil {
		t.Fatal(err)
	}
	for name, damage := range map[string]func(*testing.T, string) []byte{
		"not a database":       func(*testing.T, string) []byte { return []byte("not a database, at all") },
		"damaged pages":        func(*testing.T, string) []byte { return append(whole[:4096:4096], make([]byte, len(whole)-4096)...) },
		"a page in the middle": damagedInTheMiddle,
	} {
		t.Run(name, func(t *testing.T) {
			bases, _ := OpenBases(dir)
			broken := bases[0].IndexPath
			// A healthy copy of an unchanged base is left as it is.
			refresh(t, dir, owners["plat"].base("plat"))
			if now, _ := OpenBases(dir); now[0].IndexPath != broken || now[0].IndexFailed() {
				t.Fatalf("a healthy copy was rebuilt or marked: %+v", now[0])
			}
			data := damage(t, broken)
			if err := os.WriteFile(broken, data, 0o644); err != nil {
				t.Fatal(err)
			}
			got := SearchBases(bases, "cpf field mask", 3, 6)
			if len(got) != 1 || !got[0].Failed || bases[0].IndexFailed() {
				t.Fatalf("the search alone: %+v", got)
			}
			MarkFailedIndexes(bases, got)
			if !bases[0].IndexFailed() || !strings.Contains(got[0].Notice, "'cerne pull' rebuilds it") {
				t.Fatalf("marked: %+v", got)
			}
			refresh(t, dir, owners["plat"].base("plat"))
			now, _ := OpenBases(dir)
			if now[0].IndexPath == broken || now[0].IndexFailed() {
				t.Fatalf("rebuilt in place, or not at all: %+v", now[0])
			}
			if got := SearchBases(now, "cpf field mask", 3, 6); len(got) != 1 || len(got[0].Items) == 0 {
				t.Fatalf("after the update: %+v", got)
			}
			if left, _ := os.ReadFile(broken); string(left) != string(data) {
				t.Error("the generation a reader may hold was written")
			}
		})
	}
}

// F-0764 crit. 6: only a failure of the index marks it.
func TestLinkedIndexFailure(t *testing.T) {
	for err, want := range map[error]bool{
		errors.New("file is not a database (26)"):           true,
		errors.New("database disk image is malformed (11)"): true,
		context.Canceled: false,
		fmt.Errorf("search: %w", context.DeadlineExceeded): false,
		errors.New("database is locked (5) (SQLITE_BUSY)"): false,
	} {
		if got := indexFailure(err); got != want {
			t.Errorf("indexFailure(%v) = %v, want %v", err, got, want)
		}
	}
}

// F-0765 crit. 1: a base's title in a search has no control character either,
// and no endless line.
func TestLinkedSearchTextOfABase(t *testing.T) {
	bases, _, _ := searchedBases(t, []string{"plat"}, map[string][]string{"plat": {"masked input \x1b[2K\x07 " + strings.Repeat("z", 400)}})
	got := SearchBases(bases, "masked input", 3, 6)
	if len(got) != 1 || len(got[0].Items) != 1 {
		t.Fatalf("groups = %+v", got)
	}
	r := got[0].Items[0]
	if strings.ContainsAny(r.Title+r.Snippet, "\x1b\x07") || len([]rune(r.Title)) > baseLineMax+1 {
		t.Errorf("title = %q snippet = %q", r.Title, r.Snippet)
	}
}
