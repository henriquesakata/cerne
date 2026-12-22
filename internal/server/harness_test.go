package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/harness"
	"github.com/henriquesakata/cerne/internal/hooks"
)

// TestHarnessEndpoint: GET /api/harness returns the inventory with the hooks
// class populated and the layer report, HTTP 200 even with degraded layers
// (F-0251 crits. 1, 14, 15).
func TestHarnessEndpoint(t *testing.T) {
	repoDir, projDir := newBackend(t)
	if _, err := hooks.Install(projDir); err != nil {
		t.Fatal(err)
	}
	// Malformed local settings: degraded layer, never a blank error.
	if err := os.WriteFile(filepath.Join(projDir, ".claude", "settings.local.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}

	fakeHome := t.TempDir()
	orig := harnessHome
	harnessHome = func() string { return fakeHome }
	defer func() { harnessHome = orig }()

	h := New(repoDir, projDir, "proj")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(http.MethodGet, "/api/harness", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var inv harness.Inventory
	if err := json.NewDecoder(rec.Body).Decode(&inv); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if inv.Version == "" {
		t.Error("payload without cerne version")
	}
	var hookOK, layerMarked bool
	for _, c := range inv.Classes {
		if c.Name == "hooks" {
			for _, it := range c.Items {
				if it.State == harness.StateOK {
					hookOK = true
				}
			}
		}
	}
	for _, l := range inv.Layers {
		if !l.Readable && filepath.Base(l.Path) == "settings.local.json" && l.Error != "" {
			layerMarked = true
		}
	}
	if !hookOK {
		t.Error("installed hooks not reported ok")
	}
	if !layerMarked {
		t.Error("malformed layer not marked with reason")
	}
}

// TestHarnessEndpointCodexSandboxItem (F-0563 crit. 6): the Harness screen of
// cerne ui reads /api/harness, which carries the Codex sandbox profile item
// with the same state and fix as cerne harness.
func TestHarnessEndpointCodexSandboxItem(t *testing.T) { // F-0563 crit. 6
	repoDir, projDir := newBackend(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CERNE_CACHE_DIR", "")
	t.Setenv("XDG_CACHE_HOME", "")
	if err := os.MkdirAll(filepath.Join(projDir, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A remote backend: cerne needs its cache folder opened, and no file opens it.
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("project_id = \"demo\"\nbackend = \"git@example.com:o/r.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeHome := t.TempDir()
	orig := harnessHome
	harnessHome = func() string { return fakeHome }
	defer func() { harnessHome = orig }()

	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/harness", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var inv harness.Inventory
	if err := json.NewDecoder(rec.Body).Decode(&inv); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, c := range inv.Classes {
		for _, it := range c.Items {
			if it.Name != "codex: sandbox profile" {
				continue
			}
			if c.Name != "providers" || it.State != harness.StateMissing || it.Fix != "cerne hook install --provider codex" {
				t.Fatalf("item = class %q %+v, want providers, missing, with the hook install fix", c.Name, it)
			}
			return
		}
	}
	t.Fatal("no codex: sandbox profile item in /api/harness")
}

// TestHarnessEndpointCopilotHome (F-0624 crit. 3): the endpoint resolves the
// Copilot user layer the way the CLI does and never serves its config.json.
// F-0624 crit. 3
func TestHarnessEndpointCopilotHome(t *testing.T) {
	repoDir, projDir := newBackend(t)
	fakeHome, cp := t.TempDir(), t.TempDir()
	t.Setenv("COPILOT_HOME", cp)
	const sentinel = "SENTINEL-LOGIN-TOKEN"
	if err := os.WriteFile(filepath.Join(cp, "config.json"), []byte(sentinel), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cp, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cp, "hooks", "mine.json"), []byte(`{"hooks":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	orig := harnessHome
	harnessHome = func() string { return fakeHome }
	defer func() { harnessHome = orig }()

	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/harness", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, "mine.json") {
		t.Fatalf("status %d, COPILOT_HOME layer absent: %s", rec.Code, body)
	}
	if strings.Contains(body, sentinel) {
		t.Errorf("config.json leaked: %s", body)
	}
}

// TestHarnessEndpointCopilotFolderTrust (F-0638 crit. 5): the endpoint carries
// the folder trust item, broken for a folder the Copilot does not list.
// F-0638 crit. 5
func TestHarnessEndpointCopilotFolderTrust(t *testing.T) {
	repoDir, projDir := newBackend(t)
	cp := t.TempDir()
	t.Setenv("COPILOT_HOME", cp)
	t.Setenv("COPILOT_ALLOW_ALL", "")
	if _, err := hooks.Install(projDir, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cp, "config.json"), []byte(`{"trustedFolders":["/elsewhere"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/harness", nil))
	var inv harness.Inventory
	if err := json.NewDecoder(rec.Body).Decode(&inv); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, c := range inv.Classes {
		for _, it := range c.Items {
			if it.Name == "copilot folder trust" {
				if c.Name != "providers" || it.State != harness.StateBroken || it.Path != filepath.Join(cp, "config.json") {
					t.Fatalf("item = class %q %+v", c.Name, it)
				}
				return
			}
		}
	}
	t.Fatal("no copilot folder trust item in /api/harness")
}

// TestHarnessEndpointCoverage: the endpoint serves the coverage the inventory
// computes, state, counts, assets and steps. F-0662 crit. 5
func TestHarnessEndpointCoverage(t *testing.T) {
	repoDir, projDir := newBackend(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", "")
	fakeHome := t.TempDir()
	orig := harnessHome
	harnessHome = func() string { return fakeHome }
	defer func() { harnessHome = orig }()

	rec := httptest.NewRecorder()
	New(repoDir, projDir, "proj").ServeHTTP(rec, localRequest(http.MethodGet, "/api/harness", nil))
	var got harness.Inventory
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("status %d: %v", rec.Code, err)
	}
	want := harness.Inspect(harness.Options{ProjDir: projDir, RepoDir: repoDir, Home: fakeHome, CopilotHome: harness.CopilotHomeDir(fakeHome)})
	gj, _ := json.Marshal(got.Coverage)
	wj, _ := json.Marshal(want.Coverage)
	if string(gj) != string(wj) {
		t.Errorf("coverage differs:\n%s\nwant:\n%s", gj, wj)
	}
	for _, field := range []string{`"state"`, `"detectedBy"`, `"counts"`, `"assets"`, `"steps"`} {
		if !strings.Contains(string(gj), field) {
			t.Errorf("payload lacks %s", field)
		}
	}
}
