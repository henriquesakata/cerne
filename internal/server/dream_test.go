package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/store"
)

// dreamServer is a project with one note, an instruction file, a project
// proposal that supersedes the note (#1), a personal one in the cache (#2) and
// an instruction one (#3).
func dreamServer(t *testing.T) (h http.Handler, repoDir, projDir string, note store.Note) {
	t.Helper()
	repoDir, projDir, _ = newGitBackend(t)
	t.Setenv("CERNE_ACTOR", "human")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	note, err := app.CreateNote(repoDir, projDir, "Test command", "Run make test.", nil, nil, nil, nil, "", nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "AGENTS.md"), []byte("# Rules\nRun `make test` before you push.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	base := store.DreamProposal{Count: 3, Sessions: []string{"s1", "s2", "s3"}, Status: store.DreamOpen, Reason: "repeated",
		Excerpts: []store.DreamExcerpt{{Session: "s1", Text: "always go test"}}}
	one, two, three := base, base, base
	one.N, one.Kind, one.Scope, one.Target, one.Text = 1, "supersede", "project", note.ID, "Run go test."
	two.N, two.Kind, two.Scope, two.Text = 2, "new", "personal", "Answer in Portuguese."
	three.N, three.Kind, three.Scope, three.Target, three.Line, three.Text = 3, "instruction", "project", "AGENTS.md", "Run `make test` before you push.", "Run `go test ./...` before you push."
	err = app.MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		return "cerne: dream queue", store.SaveDreamProposals(repoDir, []store.DreamProposal{one, three})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SavePersonalDream(filepath.Dir(repoDir), []store.DreamProposal{two}); err != nil {
		t.Fatal(err)
	}
	return New(repoDir, projDir, ""), repoDir, projDir, note
}

// F-0618 crit. 9
func TestDreamRoutes_ListShowsWhatEachProposalWouldChange(t *testing.T) {
	h, _, _, note := dreamServer(t)
	var got struct {
		Proposals []struct {
			store.DreamProposal
			Current string `json:"current"`
		} `json:"proposals"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &got); rec.Code != http.StatusOK || len(got.Proposals) != 3 {
		t.Fatalf("GET = %d %s", rec.Code, rec.Body)
	}
	p := got.Proposals
	if p[0].Target != note.ID || !strings.Contains(p[0].Current, "Run make test.") || p[0].Count != 3 || len(p[0].Excerpts) != 1 || p[0].Excerpts[0].Session != "s1" {
		t.Errorf("note proposal = %+v; want the current note body, the count and the excerpt with its session", p[0])
	}
	if p[1].Scope != "personal" || p[1].Current != "" {
		t.Errorf("personal proposal = %+v", p[1])
	}
	if p[2].Current != "Run `make test` before you push." {
		t.Errorf("instruction proposal current = %q; want the line as the file has it", p[2].Current)
	}
}

// F-0618 crit. 9
func TestDreamRoutes_AcceptAndReject(t *testing.T) {
	h, repoDir, projDir, note := dreamServer(t)
	var out struct {
		ID   string `json:"id"`
		Diff string `json:"diff"`
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/1/accept", "", &out); rec.Code != http.StatusOK || out.ID == "" || out.ID == note.ID {
		t.Fatalf("accept #1 = %d %s", rec.Code, rec.Body)
	}
	if old, _ := store.LoadNote(repoDir, note.ID); old.SupersededBy != out.ID {
		t.Fatalf("the old note = %+v; want it superseded by %s", old, out.ID)
	}
	var e map[string]any
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/1/accept", "", &e); rec.Code != http.StatusConflict {
		t.Fatalf("accept twice = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/9/accept", "", &e); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown = %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/3/accept", "", &out); rec.Code != http.StatusOK || !strings.Contains(out.Diff, "+Run `go test ./...` before you push.") {
		t.Fatalf("accept instruction = %d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(projDir, "AGENTS.md")); !strings.Contains(string(b), "go test ./...") {
		t.Fatalf("AGENTS.md = %q", b)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/dream/proposals/2/reject", `{"reason":"mine only"}`, &e); rec.Code != http.StatusOK {
		t.Fatalf("reject = %d %s", rec.Code, rec.Body)
	}
	var left struct {
		Proposals []store.DreamProposal `json:"proposals"`
	}
	if rec := doJSON(t, h, http.MethodGet, "/api/dream/proposals", "", &left); rec.Code != http.StatusOK || len(left.Proposals) != 0 {
		t.Fatalf("GET after every decision = %d %s", rec.Code, rec.Body)
	}
}
