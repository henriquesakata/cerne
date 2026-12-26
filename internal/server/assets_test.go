package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testAssetPNG = "\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR"

func writeAsset(t *testing.T, repoDir, name, content string) {
	t.Helper()
	dir := filepath.Join(repoDir, "content", "assets")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assetRequest(h http.Handler, method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	req := localRequest(method, target, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// F-0760 crit. 3, 11
func TestAssetGet(t *testing.T) {
	repoDir, projDir := newBackend(t)
	h := New(repoDir, projDir, "")
	svg := `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`
	writeAsset(t, repoDir, "a.svg", svg)
	writeAsset(t, repoDir, "b.png", testAssetPNG)
	writeAsset(t, repoDir, "c.txt", "no")
	for name, ct := range map[string]string{"a.svg": "image/svg+xml", "b.png": "image/png"} {
		rec := assetRequest(h, http.MethodGet, "/api/assets/"+name, "", nil)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != ct {
			t.Fatalf("%s = %d %q", name, rec.Code, rec.Header().Get("Content-Type"))
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("nosniff = %q", got)
		}
		want := "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; sandbox"
		if got := rec.Header().Get("Content-Security-Policy"); got != want {
			t.Errorf("CSP = %q", got)
		}
	}
	for target, code := range map[string]int{
		"/api/assets/nope.png":       http.StatusNotFound,
		"/api/assets/c.txt":          http.StatusNotFound,
		"/api/assets/.hidden.png":    http.StatusBadRequest,
		"/api/assets/..%2Fb.png":     http.StatusBadRequest,
		"/api/assets/x%5C..%5Cb.png": http.StatusBadRequest,
	} {
		if rec := assetRequest(h, http.MethodGet, target, "", nil); rec.Code != code {
			t.Errorf("GET %s = %d, want %d", target, rec.Code, code)
		}
	}
}

// F-0760 crit. 11
func TestAssetGetNeverFollowsSymlink(t *testing.T) {
	repoDir, projDir := newBackend(t)
	h := New(repoDir, projDir, "")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "s.png"), []byte(testAssetPNG), 0o644); err != nil {
		t.Fatal(err)
	}
	writeAsset(t, repoDir, "real.png", testAssetPNG)
	link := filepath.Join(repoDir, "content", "assets", "s.png")
	if err := os.Symlink(filepath.Join(outside, "s.png"), link); err != nil {
		t.Skip(err)
	}
	if rec := assetRequest(h, http.MethodGet, "/api/assets/s.png", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("linked file = %d, want 404", rec.Code)
	}
	dir := filepath.Join(repoDir, "content", "assets")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, dir); err != nil {
		t.Fatal(err)
	}
	if rec := assetRequest(h, http.MethodGet, "/api/assets/s.png", "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("linked folder = %d, want 404", rec.Code)
	}
}

// F-0760 crit. 6, 7, 10, 11
func TestAssetPost(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	h := New(repoDir, projDir, "")
	rec := assetRequest(h, http.MethodPost, "/api/assets?name=Mapa+Geral.png", testAssetPNG, nil)
	var got map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(got["name"], "mapa-geral-") {
		t.Fatalf("name = %q", got["name"])
	}
	if data, err := os.ReadFile(filepath.Join(repoDir, "content", "assets", got["name"])); err != nil || string(data) != testAssetPNG {
		t.Fatalf("stored = %q, %v", data, err)
	}
	for target, c := range map[string]struct {
		body string
		code int
	}{
		"/api/assets?name=a.png":      {"not an image", http.StatusUnsupportedMediaType},
		"/api/assets?name=big.png":    {testAssetPNG + strings.Repeat("x", 10<<20), http.StatusRequestEntityTooLarge},
		"/api/assets?name=..%2Fa.png": {testAssetPNG, http.StatusBadRequest},
		"/api/assets?name=a%2Fb.png":  {testAssetPNG, http.StatusBadRequest},
		"/api/assets?name=.a.png":     {testAssetPNG, http.StatusBadRequest},
		"/api/assets":                 {testAssetPNG, http.StatusBadRequest},
	} {
		if rec := assetRequest(h, http.MethodPost, target, c.body, nil); rec.Code != c.code {
			t.Errorf("POST %s = %d %s, want %d", target, rec.Code, rec.Body.String(), c.code)
		}
	}
	rec = assetRequest(h, http.MethodPost, "/api/assets?name=a.png", testAssetPNG, map[string]string{"Origin": "http://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("foreign origin = %d, want 403", rec.Code)
	}
}

// F-0760 crit. 3: cerne serve takes no Authorization from <img>, so the routes are local only.
func TestAssetRoutesAreLocalOnly(t *testing.T) {
	n := 0
	for _, r := range dataRoutes() {
		if strings.HasPrefix(r.pattern, "/assets") {
			n++
			if r.remote {
				t.Errorf("%s %s is remote", r.method, r.pattern)
			}
		}
	}
	if n != 2 {
		t.Errorf("asset routes = %d, want 2", n)
	}
}
