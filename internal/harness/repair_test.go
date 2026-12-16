package harness

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// TestUnreadableManagedFileSaysRepairFirst (B-0123): the install leaves a
// managed file it cannot parse untouched, so the line of that file says so —
// repair it, then run the fix — instead of offering only the install, which
// would skip it again. A file that parses but differs keeps the plain fix.
func TestUnreadableManagedFileSaysRepairFirst(t *testing.T) {
	// B-0123
	cases := []struct {
		name, path, corrupt, want string
		provider                  hooks.Provider
	}{
		{"copilot: hooks file", ".github/hooks/cerne.json", "{ not json", "not valid JSON", hooks.ProviderCopilot},
		{"cursor: hooks file", ".cursor/hooks.json", "{ not json", "not valid JSON", hooks.ProviderCursor},
		{"codex: sandbox profile", ".codex/config.toml", "[profiles.cerne\nnot toml", "not valid TOML", hooks.ProviderCodex},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proj := t.TempDir()
			writeFile(t, filepath.Join(proj, ".cernerc"), "project_id = \"p\"\n")
			if _, err := hooks.Install(proj, tc.provider); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(proj, filepath.FromSlash(tc.path)), tc.corrupt)
			it, ok := findItem(Inspect(Options{ProjDir: proj}), "providers", tc.name)
			if !ok || it.State != StateDivergent || it.Fix == "" {
				t.Fatalf("item %+v (found %v), want divergent with a fix", it, ok)
			}
			if !strings.Contains(it.Detail, tc.want) || !strings.Contains(it.Detail, "repair the file") {
				t.Fatalf("detail = %q, want it to say %q and to repair the file first", it.Detail, tc.want)
			}
		})
	}

	proj := t.TempDir()
	if _, err := hooks.Install(proj, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(proj, ".github", "hooks", "cerne.json"), `{"version":1,"hooks":{}}`)
	if it, _ := findItem(Inspect(Options{ProjDir: proj}), "providers", "copilot: hooks file"); it.State != StateDivergent || it.Detail != "" {
		t.Fatalf("a parsable divergent file: %+v, want divergent with no detail", it)
	}
}
