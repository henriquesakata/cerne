package server

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/ui"
)

const (
	wantRevalidate = "no-cache"
	wantImmutable  = "public, max-age=31536000, immutable"
)

// realAsset returns the path of one hashed file the binary embeds under
// dist/assets, so the test follows whatever the committed build holds.
func realAsset(t *testing.T) string {
	t.Helper()
	entries, err := fs.ReadDir(ui.Dist, "dist/assets")
	if err != nil {
		t.Fatalf("read embedded dist/assets: %v", err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			return "/assets/" + e.Name()
		}
	}
	t.Fatal("embedded dist/assets holds no file")
	return ""
}

// F-0560: after an upgrade the browser must fetch the new index.html, while
// the hashed assets stay cached for good.
func TestSPAHandlerCacheControl(t *testing.T) {
	cases := []struct {
		name, path, want string
		html             bool // the body is the index.html fallback
	}{
		{"root", "/", wantRevalidate, true},                                        // F-0560 crit. 1
		{"spa route", "/features/F-0001", wantRevalidate, true},                    // F-0560 crit. 2
		{"hashed asset", realAsset(t), wantImmutable, false},                       // F-0560 crit. 3
		{"asset of an older build", "/assets/index-gone.js", wantRevalidate, true}, // F-0560 crit. 4
		{"unhashed root file", "/favicon.svg", wantRevalidate, false},              // F-0560 crit. 5
	}
	h := spaHandler()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, localRequest(http.MethodGet, c.path, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s: status %d, want 200", c.path, rec.Code)
			}
			if got := rec.Header().Get("Cache-Control"); got != c.want {
				t.Errorf("GET %s: Cache-Control %q, want %q", c.path, got, c.want)
			}
			if isHTML := strings.HasPrefix(rec.Body.String(), "<!doctype html"); isHTML != c.html {
				t.Errorf("GET %s: body is index.html = %v, want %v", c.path, isHTML, c.html)
			}
		})
	}
}

// F-0560 crit. 6: `cerne ui` serves the multi-project panel, so the headers
// must hold through its mux too, not only through spaHandler alone.
func TestUIMultiServesUICacheHeaders(t *testing.T) {
	repoDir, projDir, _ := newGitBackendNoClean(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h, err := NewUIMulti(ctx, func(string) (string, string, string, string, error) {
		return repoDir, projDir, "proj-a", "Projeto A", nil
	}, 0, "A")
	if err != nil {
		t.Fatalf("NewUIMulti: %v", err)
	}
	for path, want := range map[string]string{"/": wantRevalidate, realAsset(t): wantImmutable} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, localRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status %d, want 200", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("GET %s: Cache-Control %q, want %q", path, got, want)
		}
	}
}
