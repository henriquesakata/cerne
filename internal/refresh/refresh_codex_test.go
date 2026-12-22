package refresh

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// B-0145: a Codex install from before the Stop flag is renewed by cerne update
// without asking: its bare command is one a release wrote.
func TestClassifyCodexBareStopIsRenewable(t *testing.T) {
	dir := t.TempDir()
	if _, err := hooks.Install(dir, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".codex", "hooks.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(raw), "cerne hook stop-check --format codex", "cerne hook stop-check", 1)
	if old == string(raw) {
		t.Fatalf("no Stop --format codex in:\n%s", raw)
	}
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := Classify(dir, hooks.ProviderCodex, false); v.State != Renewable {
		t.Fatalf("verdict = %+v, want renewable", v)
	}
}
