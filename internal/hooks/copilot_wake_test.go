package hooks

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// F-0640 crit. 2 and 4: the Node tests of the extension run with a fake
// joinSession. CI has node; a laptop without it skips.
func TestCopilotWakeExtensionNode(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("node not installed on CI: criteria 2 and 4 would go unproven")
		}
		t.Skip("node not installed")
	}
	ext, err := filepath.Abs("assets/copilot-wake.mjs")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--test", "testdata/copilot_wake_test.mjs")
	cmd.Env = append(os.Environ(), "CERNE_WAKE_TEST=1", "CERNE_WAKE_EXT="+ext)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("node --test failed: %v\n%s", err, out.String())
	}
}

// F-0640 crit. 2: the registry name ties the Node file to the Go reader.
func TestCopilotWakeExtensionNamesTheRegistry(t *testing.T) {
	if !strings.Contains(string(copilotWakeExtension), `"`+CopilotWakeRegistry+`"`) {
		t.Fatalf("the embedded extension does not name %q", CopilotWakeRegistry)
	}
}

func copilotWakeResult(t *testing.T, dir string) Result {
	t.Helper()
	res, err := Install(dir, ProviderCopilot)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if r.Asset == "copilot: wake" {
			return r
		}
	}
	t.Fatal("no copilot: wake line in the install result")
	return Result{}
}

// F-0640 crit. 1 and 8: the install writes the extension whole, says its gates
// and leaves nothing skipped on the wake line.
func TestInstallCopilotWakeExtension(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, filepath.FromSlash(copilotExtensionFile))

	r := copilotWakeResult(t, dir)
	if r.Status != StatusCreated {
		t.Fatalf("first write = %s (%s), want created", r.Status, r.Note)
	}
	for _, want := range []string{"--experimental", "trusted folder", "Yes, and always allow", "allow-all", "--allow-all-tools"} {
		if !strings.Contains(r.Note, want) {
			t.Errorf("note lacks %q: %s", want, r.Note)
		}
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, copilotWakeExtension) {
		t.Fatal("the written extension differs from the embedded one")
	}

	if r := copilotWakeResult(t, dir); r.Status != StatusUnchanged {
		t.Fatalf("second write = %s, want unchanged", r.Status)
	}

	if err := os.WriteFile(dst, []byte("// mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r = copilotWakeResult(t, dir)
	if r.Status != StatusUpdated || !strings.Contains(r.Note, "rewritten whole") {
		t.Fatalf("after an edit = %s (%s), want updated, rewritten whole", r.Status, r.Note)
	}
	if got, _ := os.ReadFile(dst); !bytes.Equal(got, copilotWakeExtension) {
		t.Fatal("the edit was not rewritten")
	}
}

func TestInstallCopilotWakeExtensionRefusesSymlinks(t *testing.T) {
	t.Run("folder", func(t *testing.T) { // F-0640 crit. 1
		dir, other := t.TempDir(), t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, filepath.Join(dir, ".github", "extensions")); err != nil {
			t.Fatal(err)
		}
		r := copilotWakeResult(t, dir)
		if r.Status != StatusSkipped || !strings.Contains(r.Note, ".github/extensions") {
			t.Fatalf("result = %s (%s), want skipped naming the link", r.Status, r.Note)
		}
		if ents, _ := os.ReadDir(other); len(ents) != 0 {
			t.Fatalf("the link target was written: %v", ents)
		}
	})
	t.Run("file", func(t *testing.T) { // F-0640 crit. 1
		dir, other := t.TempDir(), t.TempDir()
		target := filepath.Join(other, "x.mjs")
		if err := os.WriteFile(target, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, filepath.FromSlash(copilotExtensionFile))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, dst); err != nil {
			t.Fatal(err)
		}
		r := copilotWakeResult(t, dir)
		if r.Status != StatusSkipped || !strings.Contains(r.Note, "extension.mjs") {
			t.Fatalf("result = %s (%s), want skipped naming the link", r.Status, r.Note)
		}
		if got, _ := os.ReadFile(target); string(got) != "mine\n" {
			t.Fatalf("the link target was written: %q", got)
		}
	})
}
