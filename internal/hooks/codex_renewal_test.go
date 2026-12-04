package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0562 crit. 1, 2, 3 (P-0079): the renewal path (Install, what the automatic
// refresh, cerne next and cerne update run, outside the sandbox) never creates
// or widens the Codex sandbox block from a .cernerc the agent edited — only the
// explicit hook install (InstallNetwork) does. The rest of the Codex files are
// still renewed.
func TestInstallCodexRenewalNeverWritesSandbox(t *testing.T) {
	proj, home := codexProject(t, "git@example.com:o/r.git")
	other := filepath.Join(home, "other.git")
	bareRepo(t, other)
	editRC := func() {
		t.Helper()
		if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte("project_id = \"demo\"\nbackend = \""+other+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := filepath.Join(proj, ".codex", "config.toml")

	// Crit. 1 + 3: no block yet and an agent-edited .cernerc.
	editRC()
	results, err := Install(proj, ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatalf("renewal no longer writes config.toml: %v", err)
	}
	if strings.Contains(string(raw), "default_permissions") || strings.Contains(string(raw), "[permissions.cerne") {
		t.Errorf("renewal wrote the sandbox block:\n%s", raw)
	}
	if !strings.Contains(string(raw), `CERNE_ACTOR = "agent"`) {
		t.Errorf("renewal lost the env fragment:\n%s", raw)
	}
	for _, r := range results {
		if r.Asset == codexSandboxAsset {
			t.Errorf("renewal reported the sandbox asset: %+v", r)
		}
	}
	if _, err := os.Stat(filepath.Join(proj, ".codex", "hooks.json")); err != nil {
		t.Errorf("renewal no longer writes hooks.json: %v", err)
	}

	// Crit. 2: the explicit install writes the block; a later renewal after
	// another .cernerc edit leaves the file byte for byte.
	if err := os.WriteFile(filepath.Join(proj, ".cernerc"), []byte("project_id = \"demo\"\nbackend = \"git@example.com:o/r.git\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallNetwork(proj, false, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(cfg)
	if !strings.Contains(string(before), codexSandboxMarker) {
		t.Fatalf("explicit install did not write the block:\n%s", before)
	}
	editRC()
	if _, err := Install(proj, ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(cfg); string(after) != string(before) {
		t.Errorf("renewal changed the sandbox block:\n%s\n---\n%s", before, after)
	}
}

// F-0562 crit. 5: the parity matrix says who writes the Codex sandbox block.
func TestParityCodexSandboxOnlyExplicit(t *testing.T) {
	for _, r := range ParityRows() {
		if strings.HasPrefix(r.Capability, "Agent sandbox") {
			if !strings.Contains(r.Codex, "written only by an explicit hook install (never by a renewal)") {
				t.Errorf("Codex sandbox cell = %q, want it to say only an explicit hook install writes it", r.Codex)
			}
			return
		}
	}
	t.Fatal("no Agent sandbox row in the parity matrix")
}
