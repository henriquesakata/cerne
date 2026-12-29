package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// otherBase is the bare backend of one more project.
func otherBase(t *testing.T) string {
	t.Helper()
	_, _, origin := newGitBackend(t)
	return filepath.ToSlash(origin)
}

// basesServer is a project with no base yet and the bare backend of another
// one, holding a note.
func basesServer(t *testing.T) (h http.Handler, repoDir, projDir, base string) {
	t.Helper()
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	t.Setenv("CERNE_ACTOR", "")
	repoDir, projDir, origin := newGitBackend(t)
	baseRepo, _, baseOrigin := newGitBackend(t)
	if err := store.SaveNote(baseRepo, store.Note{ID: "N-0001", Title: "a rule", State: domain.NoteActive, Components: []string{"api"}}); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, baseRepo)
	cernerc := "project_id = \"reader\"\nbackend = \"" + filepath.ToSlash(origin) + "\"\n"
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	return New(repoDir, projDir, ""), repoDir, projDir, filepath.ToSlash(baseOrigin)
}

type basesAnswer struct {
	Bases    []app.BaseView `json:"bases"`
	Invalid  string         `json:"invalid"`
	Writable bool           `json:"writable"`
}

type refusal struct{ Error, Code, Field string }

func getBases(t *testing.T, h http.Handler) basesAnswer {
	t.Helper()
	var got basesAnswer
	if rec := doJSON(t, h, http.MethodGet, "/api/bases", "", &got); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/bases = %d %s", rec.Code, rec.Body)
	}
	return got
}

func callBases(t *testing.T, h http.Handler, method, path, body string, want int) refusal {
	t.Helper()
	var got refusal
	if rec := doJSON(t, h, method, path, body, &got); rec.Code != want {
		t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body, want)
	}
	return got
}

func linkBody(name, url string) string { return `{"name":"` + name + `","url":"` + url + `"}` }

// F-0768 crit. 2, 3, 5, 6, 7: the page lists, links, chooses components,
// orders, counts the citations, retries and unlinks.
func TestBasesRoutes(t *testing.T) {
	h, repoDir, _, base := basesServer(t)
	if got := getBases(t, h); got.Bases == nil || len(got.Bases) != 0 || !got.Writable {
		t.Fatalf("empty = %+v", got)
	}
	callBases(t, h, http.MethodPost, "/api/bases", linkBody("plat", base), http.StatusOK)
	got := getBases(t, h)
	if len(got.Bases) != 1 || got.Bases[0].Counts["note"] != 1 || got.Bases[0].SyncedAt == nil || got.Bases[0].Address != base ||
		len(got.Bases[0].Available) != 1 || got.Bases[0].Available[0].Name != "api" {
		t.Fatalf("linked = %+v", got)
	}
	callBases(t, h, http.MethodPut, "/api/bases/plat/components", `{"components":["api"]}`, http.StatusOK)
	other := otherBase(t)
	callBases(t, h, http.MethodPost, "/api/bases", linkBody("ops", other), http.StatusOK)
	callBases(t, h, http.MethodPut, "/api/bases/order", `{"names":["ops","plat"]}`, http.StatusOK)
	got = getBases(t, h)
	if got.Bases[0].Name != "ops" || !slices.Equal(got.Bases[1].Components, []string{"api"}) {
		t.Fatalf("ordered = %+v", got)
	}
	if e := callBases(t, h, http.MethodPut, "/api/bases/order", `{"names":["plat"]}`, http.StatusConflict); e.Code != "changed" {
		t.Fatalf("stale order = %+v", e)
	}

	doc := filepath.Join(repoDir, "content", "notes", "N-0009.md")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte("see plat:N-0001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var cited struct{ Documents []string }
	doJSON(t, h, http.MethodGet, "/api/bases/plat/citations", "", &cited)
	if !slices.Equal(cited.Documents, []string{"content/notes/N-0009.md"}) {
		t.Fatalf("citations = %v", cited.Documents)
	}

	callBases(t, h, http.MethodPost, "/api/bases/plat/refresh", `{}`, http.StatusOK)
	if err := os.RemoveAll(base); err != nil {
		t.Fatal(err)
	}
	if e := callBases(t, h, http.MethodPost, "/api/bases/plat/refresh", `{}`, http.StatusUnprocessableEntity); e.Code != "access" || e.Error == "" {
		t.Fatalf("refresh of a gone backend = %+v", e)
	}
	if b := getBases(t, h).Bases[1]; b.State != "update_failed" || b.Reason == "" || b.SyncedAt == nil {
		t.Fatalf("gone = %+v", b)
	}

	callBases(t, h, http.MethodDelete, "/api/bases/plat", `{}`, http.StatusOK)
	if got := getBases(t, h); len(got.Bases) != 1 || got.Bases[0].Name != "ops" {
		t.Fatalf("unlinked = %+v", got)
	}
	if e := callBases(t, h, http.MethodDelete, "/api/bases/plat", `{}`, http.StatusNotFound); e.Code != "no_such_base" {
		t.Fatalf("unlink again = %+v", e)
	}
}

// F-0768 crit. 4, 9: what the command refuses the page refuses, in the same
// words, with the field to correct, and no refused address comes back.
func TestBasesRoutesRefuse(t *testing.T) {
	h, _, projDir, base := basesServer(t)
	secret := "https://someone:hunter2@host.example/x.git"
	for _, c := range []struct{ name, url, code, field string }{
		{"Bad", base, "name_invalid", "name"},
		{"plat", secret, "backend_secret", "backend"},
		{secret, base, "name_invalid", "name"},
		{"plat", base + ".gone", "access", "backend"},
	} {
		e := callBases(t, h, http.MethodPost, "/api/bases", linkBody(c.name, c.url), http.StatusUnprocessableEntity)
		_, err := app.LinkBase(projDir, c.name, c.url, "")
		if e.Code != c.code || e.Field != c.field {
			t.Errorf("%s: %+v", c.code, e)
		}
		if c.name != secret && e.Error != err.Error() {
			t.Errorf("%s: page %q, command %q", c.code, e.Error, err)
		}
		if strings.Contains(e.Error, "hunter2") || strings.Contains(e.Error, "someone") {
			t.Errorf("echoed: %q", e.Error)
		}
	}
	bad := "project_id = \"reader\"\nbackend = \"/srv/r.git\"\n[knowledge]\nbases = [{name = \"Bad\", backend = \"" + secret + "\"}]\n"
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	got := getBases(t, h)
	if got.Invalid == "" || len(got.Bases) != 0 || strings.Contains(got.Invalid, "hunter2") {
		t.Fatalf("invalid list = %+v", got)
	}
	if e := callBases(t, h, http.MethodPost, "/api/bases", linkBody("plat", base), http.StatusUnprocessableEntity); e.Code != "list_refused" {
		t.Fatalf("link over a refused list = %+v", e)
	}
	if after, _ := os.ReadFile(filepath.Join(projDir, ".cernerc")); string(after) != bad {
		t.Fatalf("the refused list was rewritten:\n%s", after)
	}
}

// F-0768 crit. 8: everything that writes, tests or refreshes is taken only from
// cerne ui on this machine; cerne serve only shows.
func TestBasesRoutesAreLocal(t *testing.T) {
	h, _, projDir, base := basesServer(t)
	writes := []struct{ method, path, body string }{
		{http.MethodPost, "/api/bases", linkBody("plat", base)},
		{http.MethodDelete, "/api/bases/plat", `{}`},
		{http.MethodPut, "/api/bases/order", `{"names":[]}`},
		{http.MethodPut, "/api/bases/plat/components", `{"components":[]}`},
		{http.MethodPost, "/api/bases/plat/refresh", `{}`},
	}
	before, _ := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	for _, w := range writes {
		for name, headers := range map[string]map[string]string{
			"another host":   {"Host": "evil.example"},
			"another origin": {"Origin": "http://evil.example"},
			"another body":   {"Content-Type": "text/plain"},
		} {
			var e map[string]any
			if rec := doJSONWith(t, h, w.method, w.path, w.body, headers, &e); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s from %s = %d", w.method, w.path, name, rec.Code)
			}
		}
	}
	if after, _ := os.ReadFile(filepath.Join(projDir, ".cernerc")); string(after) != string(before) {
		t.Fatal("a refused request wrote")
	}
	remote := []string{}
	for _, r := range dataRoutes() {
		if strings.HasPrefix(r.pattern, "/bases") && r.remote {
			remote = append(remote, r.method+" "+r.pattern)
		}
	}
	if !slices.Equal(remote, []string{"GET /bases"}) {
		t.Fatalf("cerne serve mounts %v", remote)
	}
	rec := httptest.NewRecorder()
	markRemote(func(w http.ResponseWriter, r *http.Request) { handleBasesGet(w, r, projDir) })(rec, localRequest(http.MethodGet, "/api/bases", nil))
	if !strings.Contains(rec.Body.String(), `"writable": false`) {
		t.Fatalf("served = %s", rec.Body)
	}
}

// F-0768 crit. 2, 9: the settings view, which the page does not read the bases
// from, repeats no address of them, stored or refused.
func TestBasesSettingsViewHasNoAddress(t *testing.T) {
	h, _, projDir, _ := basesServer(t)
	for _, row := range []string{
		`{name = "plat", backend = "git@host.example:team/plat.git"}`,
		`{name = "plat", backend = "git@host.example:team/plat.git", branch = "bad branch"}`,
	} {
		cernerc := "project_id = \"reader\"\nbackend = \"/srv/r.git\"\n[knowledge]\nbases = [" + row + "]\n"
		if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
			t.Fatal(err)
		}
		var view map[string]any
		rec := doJSON(t, h, http.MethodGet, "/api/settings", "", &view)
		if !strings.Contains(rec.Body.String(), "knowledge.bases") || strings.Contains(rec.Body.String(), "host.example") {
			t.Fatalf("settings view = %s", rec.Body)
		}
	}
}

// F-0768 crit. 6: the retry route answers a locked copy and a deleted branch
// with their own codes, not as an access that failed.
func TestBasesRetryCodes(t *testing.T) {
	h, _, _, base := basesServer(t)
	callBases(t, h, http.MethodPost, "/api/bases", linkBody("plat", base), http.StatusOK)
	copies, err := filepath.Glob(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "linked", "*"))
	if err != nil || len(copies) != 1 {
		t.Fatalf("copies = %v %v", copies, err)
	}
	if err := gitback.WithLock(filepath.Join(copies[0], "lock"), func() error {
		if e := callBases(t, h, http.MethodPost, "/api/bases/plat/refresh", `{}`, http.StatusConflict); e.Code != "busy" {
			t.Errorf("locked = %+v", e)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "--git-dir", base, "update-ref", "-d", "refs/heads/main").CombinedOutput(); err != nil {
		t.Fatalf("update-ref: %s %v", out, err)
	}
	if e := callBases(t, h, http.MethodPost, "/api/bases/plat/refresh", `{}`, http.StatusUnprocessableEntity); e.Code != "not_a_backend" {
		t.Errorf("no branch = %+v", e)
	}
}

// F-0768 crit. 9: a hand-written name that is an address shows its password on
// no route.
func TestBasesRoutesNameThatIsAnAddress(t *testing.T) {
	h, _, projDir, _ := basesServer(t)
	cernerc := "project_id = \"reader\"\nbackend = \"/srv/r.git\"\n[knowledge]\nbases = [{name = \"https://someone:hunter2@host.example/x.git\", backend = \"/srv/x.git\"}]\n"
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(cernerc), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/bases", "/api/settings"} {
		var got map[string]any
		rec := doJSON(t, h, http.MethodGet, path, "", &got)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "lower-case letters") || strings.Contains(rec.Body.String(), "hunter2") {
			t.Errorf("GET %s = %d %s", path, rec.Code, rec.Body)
		}
	}
}

// F-0768 crit. 9: a .cernerc that does not parse is not a project with no
// base, and the answer repeats no password of it.
func TestBasesRoutesUnparsableConfig(t *testing.T) {
	h, _, projDir, _ := basesServer(t)
	broken := "[knowledge]\nbases = [{name = \"plat\", backend = https://someone:hunter2@host.example/x.git}]\n"
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	got := getBases(t, h)
	if !strings.Contains(got.Invalid, "cannot parse config file") || strings.Contains(got.Invalid, "hunter2") || len(got.Bases) != 0 {
		t.Fatalf("unparsable = %+v", got)
	}
}
