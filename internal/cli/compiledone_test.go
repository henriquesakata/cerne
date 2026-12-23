package cli

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/ask"
	"github.com/henriquesakata/cerne/internal/compile"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/wiki"
)

func seedDone(t *testing.T, repoDir, module string, n int) {
	t.Helper()
	at := time.Unix(0, 0).UTC()
	for i := 1; i <= n; i++ {
		f := store.Feature{ID: fmt.Sprintf("F-%04d", i), Title: "T", Module: module, State: domain.StateDone, CreatedAt: at, UpdatedAt: at}
		if err := store.SaveFeature(repoDir, f); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(repoDir, "content", "features", f.ID, "result.md")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("## Resultado\n\n"+strings.Repeat("ação ", 100)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	commitBackend(t, repoDir)
}

// F-0716 crit. 4: the page says, in cerne's words and the project's language,
// how many features did not fit and how to find them; compile prints the same
// count.
func TestCompileSaysWhatWasLeftOut(t *testing.T) {
	projDir, _, repoDir := setupProject(t, "finance")
	seedDone(t, repoDir, "finance", 260)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"content":[{"type":"text","text":"`+testWikiPageJSON+`"}]}`)
	}))
	defer srv.Close()
	t.Setenv("TEST_BYO_KEY", "sk-byo")
	enableByoKey(t, projDir, srv.URL, "TEST_BYO_KEY")

	out, err := execCerne(t, "compile", "--dir", projDir)
	if err != nil {
		t.Fatalf("compile: %v\n%s", err, out)
	}
	pages, err := compile.Pages(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	n := pages[0].LeftOut
	if n == 0 {
		t.Fatal("the fixture fits the ceiling: nothing to prove")
	}
	if want := fmt.Sprintf("finance: %d feature(s) left out", n); !strings.Contains(out, want) {
		t.Errorf("output misses %q:\n%s", want, out)
	}
	body, ok := ask.ReadWikiPage(repoDir, "modules/finance")
	if !ok {
		t.Fatal("page not written")
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if !strings.HasPrefix(lines[0], "# ") || len(lines) < 3 || !strings.HasPrefix(lines[2], "> ") ||
		!strings.Contains(lines[2], fmt.Sprintf("Ficaram de fora %d features", n)) || !strings.Contains(lines[2], "cerne search") {
		t.Errorf("the page does not say under its title what was left out:\n%s", strings.Join(lines[:min(4, len(lines))], "\n"))
	}
}

// F-0716 crit. 6: compile removes the page of a module with no source left from
// the backend and names it, in both modes, and the next one finds nothing.
func TestCompileRemovesOrphanPage(t *testing.T) {
	for _, mode := range []string{"delegation", "byo-key"} {
		t.Run(mode, func(t *testing.T) {
			projDir, origin, repoDir := setupProject(t, "finance", "identity")
			if mode == "byo-key" {
				t.Setenv("TEST_BYO_KEY", "sk-byo")
				enableByoKey(t, projDir, "http://127.0.0.1:1", "TEST_BYO_KEY")
			}
			rel := filepath.Join("content", "wiki", "modules", "finance.md")
			page := filepath.Join(repoDir, rel)
			if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
				t.Fatal(err)
			}
			body := wiki.RenderProvenance(wiki.Provenance{Page: "finance", Sources: []string{"F-0001"}, InputHash: "x"}) + "\n# finance\n"
			if err := os.WriteFile(page, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			commitBackend(t, repoDir)

			if out, err := execCerne(t, "compile", "--scope", "identity", "--dir", projDir); err != nil || strings.Contains(out, "finance") {
				t.Fatalf("--scope of another page touched the orphan: %v\n%s", err, out)
			}
			out, err := execCerne(t, "compile", "--dir", projDir)
			if err != nil {
				t.Fatalf("compile: %v\n%s", err, out)
			}
			if !strings.Contains(out, "content/wiki/modules/finance.md") || !strings.Contains(out, "emoved") {
				t.Errorf("output does not name the removed page:\n%s", out)
			}
			if _, err := os.Stat(page); !os.IsNotExist(err) {
				t.Errorf("page still in the clone: %v", err)
			}
			head, err := gitback.HeadSHA(origin)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok, err := gitback.FileBlobAt(origin, head, filepath.ToSlash(rel)); err != nil || ok {
				t.Errorf("page still in the backend: ok=%v err=%v", ok, err)
			}
			if _, err := os.Stat(filepath.Join(projDir, ".docs", "wiki", "modules", "finance.md")); !os.IsNotExist(err) {
				t.Errorf("page still in .docs: %v", err)
			}
			if out, err := execCerne(t, "compile", "--dir", projDir); err != nil || strings.Contains(out, "finance") {
				t.Errorf("second compile: %v\n%s", err, out)
			}
		})
	}
}
