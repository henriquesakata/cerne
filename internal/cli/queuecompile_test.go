package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/wiki"
)

const wikiPage = "content/wiki/modules/finance.md"

// duringCompile runs the queue's process after each change compile makes in the
// clone, before its commit.
func duringCompile(t *testing.T, repoDir string, before func()) {
	t.Helper()
	t.Cleanup(func() { afterCompileWrite = func() {} })
	afterCompileWrite = func() {
		if before != nil {
			before()
		}
		if err := app.ApplyQueue(repoDir, time.Now()); err != nil {
			t.Error(err)
		}
	}
}

// inOrigin is the page as the backend has it, "" for none.
func inOrigin(t *testing.T, origin, rel string) string {
	t.Helper()
	head, err := gitback.HeadSHA(origin)
	if err != nil {
		t.Fatal(err)
	}
	blob, ok, err := gitback.FileBlobAt(origin, head, rel)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return ""
	}
	return string(blob)
}

// compiledProject has a finance page in the backend and a work to log on.
func compiledProject(t *testing.T) (projDir, origin, repoDir string) {
	t.Helper()
	projDir, origin, repoDir = setupProject(t, "finance")
	mustCerne(t, "feature", "new", "Boletos", "--context", "ctx de teste", "--module", "finance", "--dir", projDir)
	mustCerne(t, "work", "start", "investigate the queue", "--dir", projDir)
	writePage(t, repoDir, "finance", "old body")
	commitBackend(t, repoDir)
	return projDir, origin, repoDir
}

func writePage(t *testing.T, repoDir, page, body string) {
	t.Helper()
	path := filepath.Join(repoDir, "content", "wiki", "modules", page+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	text := wiki.RenderProvenance(wiki.Provenance{Page: page, Sources: []string{"F-0001"}, InputHash: "x"}) + "\n# " + page + "\n" + body + "\n"
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F-0806 crit. 8: what waits is applied before compile synthesizes, so the
// queue's process does not reset the clone under the pages it wrote.
func TestCompileAppliesTheQueueBeforeSynthesis(t *testing.T) {
	projDir, origin, repoDir := compiledProject(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"`+testWikiPageJSON+`"}]}`)
	}))
	defer srv.Close()
	t.Setenv("TEST_BYO_KEY", "sk-byo")
	enableByoKey(t, projDir, srv.URL, "TEST_BYO_KEY")
	holdQueueProcess(t, nil)
	mustCerne(t, "work", "log", "W-0001", "waits", "--dir", projDir)
	duringCompile(t, repoDir, nil)

	mustCerne(t, "compile", "--force", "--dir", projDir)
	if page := inOrigin(t, origin, wikiPage); !strings.Contains(page, "Síntese byo-key") {
		t.Fatalf("page = %q", page)
	}
	if len(waitingIn(t, repoDir)) != 0 || entries(t, repoDir) != 1 {
		t.Fatalf("queue = %+v", waitingIn(t, repoDir))
	}
}

// F-0806 crit. 8: compile holds the queue while it removes a page and commits.
func TestCompileHoldsTheQueueWhileItRemovesAPage(t *testing.T) {
	projDir, origin, repoDir := compiledProject(t)
	writePage(t, repoDir, "identity", "no source left")
	commitBackend(t, repoDir)
	holdQueueProcess(t, nil)
	duringCompile(t, repoDir, func() { mustCerne(t, "work", "log", "W-0001", "meanwhile", "--dir", projDir) })

	mustCerne(t, "compile", "--scope", "identity", "--dir", projDir)
	if page := inOrigin(t, origin, "content/wiki/modules/identity.md"); page != "" {
		t.Fatalf("page still in the backend: %q", page)
	}
}

// F-0806 crit. 8: compile holds the queue while it ingests and commits.
func TestCompileHoldsTheQueueWhileItIngests(t *testing.T) {
	projDir, origin, repoDir := compiledProject(t)
	holdQueueProcess(t, nil)
	mustCerne(t, "compile", "--dir", projDir)
	e := readPendingManifest(t, projDir).Entries[0]
	body := "---\nrun_id: " + e.RunID + "\n---\n# Finance\n\nGera boletos." + testPageProse
	if err := os.WriteFile(filepath.Join(projDir, filepath.FromSlash(e.ResponsePath)), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	duringCompile(t, repoDir, func() { mustCerne(t, "work", "log", "W-0001", "meanwhile", "--dir", projDir) })

	mustCerne(t, "compile", "--ingest", "--dir", projDir)
	if page := inOrigin(t, origin, wikiPage); !strings.Contains(page, "Gera boletos") {
		t.Fatalf("page = %q", page)
	}
}
