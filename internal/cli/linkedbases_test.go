package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// linkedFixture is a reader project and owner projects, each with its own
// backend, on one cache root, as on one machine.
type linkedProj struct {
	name, dir, origin, repo string
}

func newLinkedProj(t *testing.T, name, note string) linkedProj {
	t.Helper()
	p := linkedProj{name: name, dir: t.TempDir(), origin: newOrigin(t), repo: filepath.Join(os.Getenv("CERNE_CACHE_DIR"), name, "repo")}
	if out, err := execInit(t, "--docs-language", "en", "--name", name, "--backend", p.origin, "--dir", p.dir); err != nil {
		t.Fatalf("init %s: %v\n%s", name, err, out)
	}
	p.save(t,
		func() error {
			return store.SaveNote(p.repo, store.Note{ID: "N-0001", Title: note, State: domain.NoteActive, CreatedAt: time.Now()})
		},
		writeIn(p.repo, "content/notes/N-0001.md", "# "+note+"\n\nThe body of "+note+".\n"))
	return p
}

func writeIn(repo, rel, body string) func() error {
	return func() error {
		path := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(body), 0o644)
	}
}

// save writes into the owner's clone and publishes it.
func (p linkedProj) save(t *testing.T, writes ...func() error) {
	t.Helper()
	for _, w := range writes {
		if err := w(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitback.CommitAndPush(p.repo, "owner change"); err != nil {
		t.Fatal(err)
	}
}

// head is the backend's main, what "nobody wrote to the base" compares.
func (p linkedProj) head(t *testing.T) string {
	t.Helper()
	refs, err := gitback.LocalRefs(p.origin)
	if err != nil {
		t.Fatal(err)
	}
	return refs["refs/heads/main"]
}

// inProcessRefresh runs the update the detached child would, in this process,
// and counts the bases it was asked for.
func inProcessRefresh(t *testing.T) *[]string {
	t.Helper()
	var asked []string
	prev := startBaseRefresh
	t.Cleanup(func() { startBaseRefresh = prev })
	startBaseRefresh = func(projDir, _ string, b app.Base) (<-chan struct{}, error) {
		asked = append(asked, b.Name)
		_ = app.RefreshBase(projDir, b.LinkedBase)
		done := make(chan struct{})
		close(done)
		return done, nil
	}
	return &asked
}

// ageCopy makes the copy of base name older than the 60 s window.
func ageCopy(t *testing.T, projDir, name string) {
	t.Helper()
	bases, _ := app.OpenBases(projDir)
	for _, b := range bases {
		if b.Name == name && b.RepoDir != "" {
			gitback.ResetSyncMarks()
			old := time.Now().Add(-time.Hour)
			if err := os.MkdirAll(filepath.Join(b.RepoDir, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(b.RepoDir, ".git", "cerne-synced"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(filepath.Join(b.RepoDir, ".git", "cerne-synced"), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func linkedFixture(t *testing.T) (reader, plat linkedProj) {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	plat = newLinkedProj(t, "plat", "platform rule")
	reader = newLinkedProj(t, "reader", "reader rule")
	inProcessRefresh(t)
	return reader, plat
}

func (p linkedProj) run(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	return execCerneSplit(t, append(args, "--dir", p.dir)...)
}

func (p linkedProj) ok(t *testing.T, args ...string) string {
	t.Helper()
	out, errOut, err := p.run(t, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s%s", args, err, out, errOut)
	}
	return out
}

func (p linkedProj) cernerc(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(p.dir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// F-0763 crit. 2: link tests the access, copies and indexes before it records,
// and records nothing when a step fails.
func TestBackendLink(t *testing.T) {
	reader, plat := linkedFixture(t)
	before := reader.cernerc(t)
	for _, args := range [][]string{
		{"backend", "link", "gone", plat.origin + ".nothing"},
		{"backend", "link", "plat", plat.origin, "--branch", "nope"},
		{"backend", "link", "Plat", plat.origin},
		{"backend", "link", "self", reader.origin},
		{"backend", "link", "p", "https://u:tok@h.example/o/r"},
	} {
		out, errOut, err := reader.run(t, args...)
		if err == nil {
			t.Fatalf("%v succeeded:\n%s%s", args, out, errOut)
		}
		if strings.Contains(err.Error(), ":tok@") {
			t.Errorf("%v echoes the secret: %v", args, err)
		}
		if got := reader.cernerc(t); got != before {
			t.Fatalf("%v recorded something:\n%s", args, got)
		}
	}
	out := reader.ok(t, "backend", "link", "plat", plat.origin)
	if !strings.Contains(out, "Linked plat") || !strings.Contains(reader.cernerc(t), `bases = [{name = "plat"`) {
		t.Fatalf("link:\n%s\n%s", out, reader.cernerc(t))
	}
	bases, notices := app.OpenBases(reader.dir)
	if len(bases) != 1 || bases[0].RepoDir == "" || len(notices) != 0 {
		t.Fatalf("after link: %+v %v", bases, notices)
	}
	if _, err := os.Stat(bases[0].IndexPath); err != nil {
		t.Fatal("no index:", err)
	}
	// F-0763 crit. 5: the same backend and branch again, and the same name.
	for _, args := range [][]string{{"backend", "link", "again", "file://" + plat.origin}, {"backend", "link", "plat", newOrigin(t)}} {
		if _, _, err := reader.run(t, args...); err == nil {
			t.Fatalf("%v succeeded", args)
		}
	}
	if _, errOut, err := reader.run(t, "settings", "set", "knowledge.bases", `[{"name":"self","backend":"`+reader.origin+`"}]`, "--scope", "project"); err == nil || !strings.Contains(err.Error(), "own backend") {
		t.Fatalf("settings set of the own backend: %v %s", err, errOut)
	}
}

// F-0763 crit. 4: linking and unlinking are a person's acts.
func TestBackendLinkIsHumanOnly(t *testing.T) {
	reader, plat := linkedFixture(t)
	t.Setenv("CERNE_ACTOR", "agent")
	if _, _, err := reader.run(t, "backend", "link", "plat", plat.origin); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("link as agent: %v", err)
	}
	t.Setenv("CERNE_ACTOR", "")
	reader.ok(t, "backend", "link", "plat", plat.origin)
	before := reader.cernerc(t)
	t.Setenv("CERNE_ACTOR", "agent")
	if _, _, err := reader.run(t, "backend", "unlink", "plat"); !errors.Is(err, app.ErrHumanGate) {
		t.Fatalf("unlink as agent: %v", err)
	}
	if reader.cernerc(t) != before {
		t.Fatal("an agent changed the list")
	}
}

// F-0763 crit. 3: list shows each base with the date of the copy and the count
// per kind; unlink says how many documents cite it.
func TestBackendListAndUnlink(t *testing.T) {
	reader, plat := linkedFixture(t)
	if out := reader.ok(t, "backend", "list"); !strings.Contains(out, "No linked bases") {
		t.Fatalf("list without bases:\n%s", out)
	}
	before := reader.cernerc(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	out := reader.ok(t, "backend", "list")
	for _, want := range []string{"plat", plat.origin, "copy from " + time.Now().UTC().Format("2006-01-02"), "1 note(s), 0 decision(s), 0 runbook(s), 0 reference(s), 0 research"} {
		if !strings.Contains(out, want) {
			t.Errorf("list misses %q:\n%s", want, out)
		}
	}
	var listed []struct {
		Name     string         `json:"name"`
		SyncedAt time.Time      `json:"synced_at"`
		Counts   map[string]int `json:"counts"`
	}
	if err := json.Unmarshal([]byte(reader.ok(t, "backend", "list", "--json")), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Name != "plat" || listed[0].SyncedAt.IsZero() || listed[0].Counts["note"] != 1 {
		t.Fatalf("list --json = %+v", listed)
	}
	reader.save(t, writeIn(reader.repo, "content/notes/N-0001.md", "# reader\n\nsee plat:N-0001 and plat:D-0002\n"),
		writeIn(reader.repo, "content/notes/N-0002.md", "# other\n\nsee [[plat:N-0001]]\n"),
		writeIn(reader.repo, "content/notes/N-0003.md", "# none\n\nsee N-0001 and splat:N-0001\n"))
	out = reader.ok(t, "backend", "unlink", "plat")
	if !strings.Contains(out, "Unlinked plat") || !strings.Contains(out, "2 document(s)") {
		t.Fatalf("unlink:\n%s", out)
	}
	if reader.cernerc(t) != before {
		t.Fatalf("after unlink:\n%s", reader.cernerc(t))
	}
	if _, _, err := reader.run(t, "backend", "unlink", "plat"); err == nil {
		t.Fatal("unlink of an unlinked base succeeded")
	}
}

// B-0178: a base's note says where it came from and where it went, and the ids
// of those other backends do not take the base's name: plat:N-0001 is another rule.
func TestLinkedShowOriginOfAPromotedNote(t *testing.T) {
	reader, plat := linkedFixture(t)
	third := newLinkedProj(t, "third", "third rule")
	plat.save(t, func() error {
		return store.SaveNote(plat.repo, store.Note{ID: "N-0002", Title: "came from shop, see N-0001", State: domain.NoteSuperseded, CreatedAt: time.Now(),
			Origin:     &store.BaseRef{Backend: "/srv/shop.git", Branch: "main", ID: "N-0001"},
			PromotedTo: &store.BaseRef{Backend: filepath.ToSlash(third.origin), Branch: "main", ID: "N-0001"}})
	})
	reader.ok(t, "backend", "link", "plat", plat.origin)
	reader.ok(t, "backend", "link", "third", third.origin)

	out := reader.ok(t, "show", "plat:N-0002")
	for _, want := range []string{"came from shop, see plat:N-0001\n", "\norigin: N-0001 of /srv/shop.git, branch main\n", "\npromoted to: third:N-0001\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("show plat:N-0002 misses %q:\n%s", want, out)
		}
	}
	var j struct {
		Entity struct {
			ID         string        `json:"id"`
			Origin     store.BaseRef `json:"origin"`
			PromotedTo store.BaseRef `json:"promoted_to"`
		} `json:"entity"`
	}
	if err := json.Unmarshal([]byte(reader.ok(t, "show", "plat:N-0002", "--json")), &j); err != nil {
		t.Fatal(err)
	}
	if j.Entity.ID != "plat:N-0002" || j.Entity.Origin.ID != "N-0001" || j.Entity.PromotedTo.ID != "N-0001" {
		t.Fatalf("json = %+v", j)
	}
}

// F-0763 crit. 6, 8, 9, 16: show plat:ID opens the base's document with its
// errata, every id carrying the name; the read is logged in the reader's cache.
func TestLinkedShow(t *testing.T) {
	reader, plat := linkedFixture(t)
	third := newLinkedProj(t, "third", "third rule")
	plat.save(t,
		func() error {
			return store.SaveNote(plat.repo, store.Note{ID: "N-0002", Title: "old, see N-0001", State: domain.NoteSuperseded, SupersededBy: "N-0001", CreatedAt: time.Now()})
		},
		writeIn(plat.repo, "content/notes/N-0002.md", "# old\n\nReplaced by [[N-0001|the rule]]. See D-0001.\n"),
		func() error {
			return store.AppendErrata(plat.repo, "N-0002", "PLATFORM-ERRATA about RB-0001", "ana", time.Now())
		})
	reader.ok(t, "backend", "link", "plat", plat.origin)
	reader.ok(t, "backend", "link", "third", third.origin)
	platHead, thirdHead := plat.head(t), third.head(t)
	ownerCache := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "plat")
	ownerBefore := treeSums(t, ownerCache)

	out := reader.ok(t, "show", "plat:N-0002")
	for _, want := range []string{"base: plat — copy of ", "plat:N-0002  note  [superseded]  old, see plat:N-0001", "superseded by: plat:N-0001", "[[plat:N-0001|the rule]]", "See plat:D-0001.", "PLATFORM-ERRATA about plat:RB-0001"} {
		if !strings.Contains(out, want) {
			t.Errorf("show plat:N-0002 misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "enforced") {
		t.Errorf("a base's note shows the marks of this code:\n%s", out)
	}
	for id, want := range map[string]string{"plat:N-0001": "platform rule", "third:N-0001": "third rule", "N-0001": "reader rule", "n-0001": "reader rule"} {
		if out := reader.ok(t, "show", id); !strings.Contains(out, "The body of "+want+".") {
			t.Errorf("show %s:\n%s", id, out)
		}
	}
	var j struct {
		Base   struct{ Name string } `json:"base"`
		Entity struct {
			ID           string `json:"id"`
			SupersededBy string `json:"superseded_by"`
		} `json:"entity"`
	}
	if err := json.Unmarshal([]byte(reader.ok(t, "show", "plat:n-0002", "--json")), &j); err != nil {
		t.Fatal(err)
	}
	if j.Base.Name != "plat" || j.Entity.ID != "plat:N-0002" || j.Entity.SupersededBy != "plat:N-0001" {
		t.Fatalf("json = %+v", j)
	}
	if _, _, err := reader.run(t, "show", "N-0002"); err == nil {
		t.Error("show N-0002 opened the base's note")
	}
	reads, err := os.ReadFile(filepath.Join(filepath.Dir(reader.repo), "readlog.ndjson"))
	if err != nil || !strings.Contains(string(reads), `"plat:N-0002"`) {
		t.Errorf("the reader's read log: %v\n%s", err, reads)
	}
	if after := treeSums(t, ownerCache); after != ownerBefore {
		t.Error("reading a base changed the owner's cache")
	}
	if plat.head(t) != platHead || third.head(t) != thirdHead {
		t.Error("a base's backend moved")
	}
	// F-0763 crit. 16: nothing of the base in .docs/, the project or its backend.
	reader.ok(t, "pull")
	for _, root := range []string{reader.dir, reader.repo} {
		if found := filesWith(t, root, "PLATFORM-ERRATA", "platform rule"); len(found) > 0 {
			t.Errorf("content of a base reached %v", found)
		}
	}
	for _, args := range [][]string{{"show", "plat:N-9999"}, {"show", "nope:N-0001"}, {"show", "plat:third:N-0001"}} {
		_, _, err := reader.run(t, args...)
		if err == nil {
			t.Errorf("%v succeeded", args)
		}
	}
	_, _, err = reader.run(t, "show", "plat:third:N-0001")
	if err == nil || !strings.Contains(err.Error(), "linked by a linked base") {
		t.Errorf("nested: %v", err)
	}
}

// F-0763 crit. 7: notes, decisions, runbooks, references and research open;
// cards, works, ideas and pendings are refused with the reason.
func TestLinkedShowKinds(t *testing.T) {
	reader, plat := linkedFixture(t)
	now := time.Now()
	plat.save(t,
		func() error {
			return store.SaveDecision(plat.repo, store.Decision{ID: "D-0001", Title: "a decision", State: domain.DecisionActive, CreatedAt: now})
		},
		writeIn(plat.repo, "content/decisions/D-0001.md", "# a decision\n\nDecision body.\n"),
		func() error {
			return store.SaveRunbook(plat.repo, store.Runbook{ID: "RB-0001", Title: "a runbook", State: domain.RunbookActive, CreatedAt: now})
		},
		writeIn(plat.repo, "content/runbooks/RB-0001.md", "# a runbook\n\n## 1. Step\n\nRunbook body.\n"),
		func() error {
			return store.SaveReference(plat.repo, store.Reference{ID: "R-0001", Title: "a reference", State: domain.ReferenceCurrent, CreatedAt: now})
		},
		writeIn(plat.repo, "content/references/R-0001.md", "# a reference\n\nReference body.\n"),
		func() error {
			return store.SaveResearch(plat.repo, store.Research{ID: "Q-0001", Title: "a question", CreatedAt: now})
		},
		writeIn(plat.repo, "content/research/Q-0001.md", "# a question\n\nResearch body.\n"))
	reader.ok(t, "backend", "link", "plat", plat.origin)
	for id, want := range map[string]string{"plat:D-0001": "Decision body.", "plat:RB-0001": "Runbook body.", "plat:R-0001": "Reference body.", "plat:Q-0001": "Research body."} {
		if out := reader.ok(t, "show", id); !strings.Contains(out, want) {
			t.Errorf("show %s:\n%s", id, out)
		}
	}
	if out := reader.ok(t, "show", "plat:RB-0001", "--consolidated"); !strings.Contains(out, "Runbook body.") {
		t.Errorf("--consolidated:\n%s", out)
	}
	for _, id := range []string{"plat:F-0001", "plat:E-0001", "plat:T-0001", "plat:B-0001", "plat:W-0001", "plat:I-0001", "plat:P-0001", "plat:HO-0001"} {
		_, _, err := reader.run(t, "show", id)
		if err == nil || !strings.Contains(err.Error(), "only notes, decisions, runbooks, references and research") {
			t.Errorf("show %s: %v", id, err)
		}
	}
}

// F-0763 crit. 10, 11: pull and next update the bases, and say how old the copy
// is when one cannot be updated.
func TestLinkedRefreshOnPullAndNext(t *testing.T) {
	reader, plat := linkedFixture(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	asked := inProcessRefresh(t)
	reader.ok(t, "next")
	if len(*asked) != 0 {
		t.Fatalf("a copy synced seconds ago was updated: %v", *asked)
	}
	for i, args := range [][]string{{"pull"}, {"next"}, {"next", "--json"}, {"next", "F-0001"}} {
		changed := fmt.Sprintf("change number %d", i)
		plat.save(t, writeIn(plat.repo, "content/notes/N-0001.md", "# x\n\n"+changed+"\n"))
		ageCopy(t, reader.dir, "plat")
		n := len(*asked)
		_, errOut, _ := reader.run(t, args...)
		if len(*asked) != n+1 {
			t.Fatalf("%v did not update the base: %v\n%s", args, *asked, errOut)
		}
		if out := reader.ok(t, "show", "plat:N-0001"); !strings.Contains(out, changed) {
			t.Fatalf("after %v:\n%s", args, out)
		}
	}
	// F-0763 crit. 11: the backend away.
	if err := os.Rename(plat.origin, plat.origin+".away"); err != nil {
		t.Fatal(err)
	}
	ageCopy(t, reader.dir, "plat")
	out, errOut, err := reader.run(t, "next")
	if err != nil || out == "" {
		t.Fatalf("next: %v\n%s", err, errOut)
	}
	if !strings.Contains(errOut, "base plat could not be updated") || !strings.Contains(errOut, "the copy in use is from ") {
		t.Errorf("stderr:\n%s", errOut)
	}
	if _, errOut, err = reader.run(t, "show", "plat:N-0001"); err != nil || !strings.Contains(errOut, "the copy in use is from ") {
		t.Errorf("show of an outdated copy: %v\n%s", err, errOut)
	}
}

// F-0763 crit. 10: past the cap the command goes on with the copy it has, and
// every base is started before any is waited for.
func TestLinkedRefreshCapAndParallel(t *testing.T) {
	reader, plat := linkedFixture(t)
	third := newLinkedProj(t, "third", "third rule")
	reader.ok(t, "backend", "link", "plat", plat.origin)
	reader.ok(t, "backend", "link", "third", third.origin)
	ageCopy(t, reader.dir, "plat")
	ageCopy(t, reader.dir, "third")
	prevCap := baseRefreshCap
	t.Cleanup(func() { baseRefreshCap = prevCap })

	var chans []chan struct{}
	startBaseRefresh = func(string, string, app.Base) (<-chan struct{}, error) {
		c := make(chan struct{})
		chans = append(chans, c)
		if len(chans) == 2 { // only both started lets either end
			close(chans[0])
			close(chans[1])
		}
		return c, nil
	}
	baseRefreshCap = time.Hour
	if _, errOut, err := reader.run(t, "next"); err != nil || strings.Contains(errOut, "still updating") {
		t.Fatalf("parallel: %v\n%s", err, errOut)
	}
	startBaseRefresh = func(string, string, app.Base) (<-chan struct{}, error) { return make(chan struct{}), nil }
	baseRefreshCap = time.Millisecond
	_, errOut, err := reader.run(t, "next")
	if err != nil || !strings.Contains(errOut, "base plat is still updating; the copy in use is from ") || !strings.Contains(errOut, "base third is still updating") {
		t.Fatalf("past the cap: %v\n%s", err, errOut)
	}
}

// F-0763 crit. 12: a machine without the copy starts it outside the cap and is
// not held by it.
func TestLinkedFirstCopyOutsideTheCap(t *testing.T) {
	reader, plat := linkedFixture(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	if err := os.RemoveAll(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "linked")); err != nil {
		t.Fatal(err)
	}
	prevCap := baseRefreshCap
	t.Cleanup(func() { baseRefreshCap = prevCap })
	baseRefreshCap = time.Hour // waiting for it would hang the test
	started := 0
	startBaseRefresh = func(string, string, app.Base) (<-chan struct{}, error) {
		started++
		return make(chan struct{}), nil
	}
	_, errOut, err := reader.run(t, "pull")
	if err != nil || started != 1 || !strings.Contains(errOut, "base plat was not consulted") {
		t.Fatalf("pull: %v, started %d\n%s", err, started, errOut)
	}
	_, _, err = reader.run(t, "show", "plat:N-0001")
	if err == nil || !strings.Contains(err.Error(), "base plat was not consulted") || strings.Contains(err.Error(), "not found") {
		t.Fatalf("show without a copy: %v", err)
	}
}

// F-0763 crit. 12: the update is a detached child that runs the hidden command,
// with no pipe of the parent's.
func TestLinkedRefreshChildAndItsCommand(t *testing.T) {
	reader, plat := linkedFixture(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	log, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	c := baseRefreshCmd("cerne", reader.dir, "plat", log)
	want := []string{"cerne", "hook", "refresh-base", "--base", "plat", "--dir", reader.dir}
	if strings.Join(c.Args, " ") != strings.Join(want, " ") || c.Stdin != nil || c.Stdout != io.Writer(log) || c.Stderr != io.Writer(log) {
		t.Fatalf("child = %v", c.Args)
	}
	plat.save(t, writeIn(plat.repo, "content/notes/N-0001.md", "# x\n\nfrom the child\n"))
	reader.ok(t, c.Args[1:5]...)
	if out := reader.ok(t, "show", "plat:N-0001"); !strings.Contains(out, "from the child") {
		t.Fatalf("after refresh-base:\n%s", out)
	}
}

// F-0763 crit. 15: a write to an id of a base is refused, pointing to the
// project that owns it; text that only cites it passes.
func TestLinkedWriteRefused(t *testing.T) {
	reader, plat := linkedFixture(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	platHead := plat.head(t)
	for _, args := range [][]string{
		{"note", "supersede", "plat:N-0001", "--reason", "x"},
		{"note", "supersede", "N-0001", "--reason", "x", "--by", "plat:N-0001"},
		{"note", "new", "a title", "--informs", "N-0001,plat:N-0001", "--gist", "g"},
		{"note", "errata", "plat:N-0001", "x"},
		{"feature", "start", "plat:F-0001"},
		{"context", "plat:N-0001"},
		{"note", "link", "N-0001", "--informs", "plat:N-0001"},
	} {
		_, _, err := reader.run(t, args...)
		if !errors.Is(err, errLinkedBaseID) || !strings.Contains(err.Error(), plat.origin) {
			t.Errorf("%v: %v", args, err)
		}
	}
	if plat.head(t) != platHead {
		t.Error("the base moved")
	}
	out, errOut, err := reader.run(t, "note", "new", "plat:N-0001 also applies here", "--gist", "see plat:N-0001")
	if err != nil {
		t.Fatalf("a title that cites passes: %v\n%s%s", err, out, errOut)
	}
}

// F-0763 crit. 17: two projects linked to each other work.
func TestLinkedEachOther(t *testing.T) {
	reader, plat := linkedFixture(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	plat.ok(t, "backend", "link", "reader", reader.origin)
	ageCopy(t, reader.dir, "plat")
	ageCopy(t, plat.dir, "reader")
	reader.ok(t, "next")
	plat.ok(t, "pull")
	if out := reader.ok(t, "show", "plat:N-0001"); !strings.Contains(out, "platform rule") {
		t.Errorf("reader:\n%s", out)
	}
	if out := plat.ok(t, "show", "reader:N-0001"); !strings.Contains(out, "reader rule") {
		t.Errorf("plat:\n%s", out)
	}
}

// F-0763 crit. 18: without knowledge.bases nothing changes: no update, no line
// on either stream, the old refusals.
func TestLinkedNothingWithoutBases(t *testing.T) {
	reader, _ := linkedFixture(t)
	asked := inProcessRefresh(t)
	for _, args := range [][]string{{"next"}, {"next", "--json"}, {"pull"}, {"show", "N-0001"}, {"search", "plat:N-0001"}} {
		_, errOut, err := reader.run(t, args...)
		if err != nil || strings.Contains(errOut, "base") {
			t.Errorf("%v: %v\n%s", args, err, errOut)
		}
	}
	if len(*asked) != 0 {
		t.Errorf("updated %v", *asked)
	}
	if _, _, err := reader.run(t, "show", "plat:N-0001"); !errors.Is(err, ErrUnknownIDPrefix) {
		t.Errorf("show: %v, want today's refusal", err)
	}
	if _, _, err := reader.run(t, "note", "supersede", "plat:N-0001", "--reason", "x"); err == nil || errors.Is(err, errLinkedBaseID) {
		t.Errorf("write: %v, want today's refusal", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "linked")); !os.IsNotExist(err) {
		t.Error("a linked/ folder appeared")
	}
}

// F-0763 crit. 15, 19: the MCP show takes the qualified id, and a write tool
// given one gets the refusal that names the owner.
func TestMCP_LinkedBase(t *testing.T) {
	reader, plat := linkedFixture(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	cs, _, stop := startMCP(t, reader.dir)
	got := callTool(t, cs, "show", map[string]any{"id": "plat:N-0001", "details": true})
	if !strings.Contains(got, "platform rule") || !strings.Contains(got, `"id": "plat:N-0001"`) {
		t.Errorf("show:\n%s", got)
	}
	if text, want := callTool(t, cs, "show", map[string]any{"id": "plat:N-0001"}), reader.ok(t, "show", "plat:N-0001"); text != want || !strings.Contains(text, "platform rule") {
		t.Errorf("show without details:\n%s\nwant\n%s", text, want)
	}
	for tool, args := range map[string]map[string]any{
		"note_supersede": {"id": "plat:N-0001", "reason": "x"},
		"note_new":       {"title": "t", "body": "b", "informs": []string{"plat:N-0001"}},
	} {
		res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		text := res.Content[0].(*sdk.TextContent).Text
		if !res.IsError || !strings.Contains(text, plat.origin) || !strings.Contains(text, "only reads") {
			t.Errorf("%s: %s", tool, text)
		}
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
}

// treeSums is every file under root with its size and content, to see that
// nothing there changed.
func treeSums(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		b.WriteString(p + " " + string(data) + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// filesWith is the files under root holding any of the words.
func filesWith(t *testing.T, root string, words ...string) []string {
	t.Helper()
	var found []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		for _, w := range words {
			if strings.Contains(string(data), w) {
				found = append(found, p)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// F-0763 crit. 5: a password net/url cannot read is refused too, by link and by
// settings set: nothing is written and the message does not repeat it.
func TestBackendLinkRefusesUnparsedSecret(t *testing.T) {
	reader, _ := linkedFixture(t)
	before := reader.cernerc(t)
	for _, url := range []string{"https://u:p%ss3cret@h.example/o/r", "https://u:12#s3cret@h.example/o/r"} {
		for _, args := range [][]string{
			{"backend", "link", "p", url},
			{"settings", "set", "knowledge.bases", `[{"name":"p","backend":"` + url + `"}]`, "--scope", "project"},
		} {
			out, errOut, err := reader.run(t, args...)
			if err == nil || !strings.Contains(err.Error(), "password or token") {
				t.Errorf("%v: %v", args, err)
			}
			if said := fmt.Sprint(out, errOut, err); strings.Contains(said, "s3cret") {
				t.Errorf("%v echoes the secret: %s", args, said)
			}
			if got := reader.cernerc(t); got != before {
				t.Fatalf("%v wrote:\n%s", args, got)
			}
		}
	}
}

// F-0763 crit. 5: an address that does not parse is refused whatever it hides,
// and never repeated.
func TestLinkedBaseRefusesAnUnreadableAddress(t *testing.T) {
	reader, _ := linkedFixture(t)
	before := reader.cernerc(t)
	for _, url := range []string{"https://u:pa/s3cret@h.example/o/r", "ssh://u:p%s3cret@h.example/o/r"} {
		for _, args := range [][]string{
			{"backend", "link", "p", url},
			{"settings", "set", "knowledge.bases", `[{"name":"p","backend":"` + url + `"}]`, "--scope", "project"},
		} {
			out, errOut, err := reader.run(t, args...)
			if err == nil || !strings.Contains(err.Error(), "is not a valid URL") {
				t.Errorf("%v: %v", args, err)
			}
			if said := fmt.Sprint(out, errOut, err); strings.Contains(said, "s3cret") {
				t.Errorf("%v echoes the address: %s", args, said)
			}
			if got := reader.cernerc(t); got != before {
				t.Fatalf("%v wrote:\n%s", args, got)
			}
		}
	}
}

// F-0763 crit. 5: a hand-written list with a secret is reported without it.
func TestSettingsListHidesLinkedBaseSecret(t *testing.T) {
	reader, _ := linkedFixture(t)
	line := "\n[knowledge]\nbases = [{name = \"p\", backend = \"https://u:s3cret@h.example/o/r\"}]\n"
	if err := os.WriteFile(filepath.Join(reader.dir, ".cernerc"), []byte(reader.cernerc(t)+line), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"settings", "list"}, {"settings", "list", "--json"}, {"settings", "get", "knowledge.bases"}, {"backend", "list"}} {
		out, errOut, err := reader.run(t, args...)
		if said := fmt.Sprint(out, errOut, err); strings.Contains(said, "s3cret") {
			t.Errorf("%v shows the secret:\n%s", args, said)
		}
	}
}

// F-0763 crit. 6: the failure of a base's show keeps its sentinel, its ids
// still carrying the name.
func TestLinkedShowErrorKeepsSentinel(t *testing.T) {
	reader, plat := linkedFixture(t)
	reader.ok(t, "backend", "link", "plat", plat.origin)
	_, _, err := reader.run(t, "show", "plat:N-0999")
	if !errors.Is(err, store.ErrNotFound) || !strings.Contains(err.Error(), "plat:N-0999") {
		t.Errorf("err = %v, want store.ErrNotFound naming plat:N-0999", err)
	}
}
