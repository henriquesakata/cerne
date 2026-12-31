package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

// B-0190: what a start says only once — that it renewed the managed files —
// keeps a short form where nothing else fits, and does not ask for the update
// that was just made.
func TestSessionStartKeepsWhatIsSaidOnce(t *testing.T) {
	for _, format := range []string{"codex", "droid"} {
		t.Run(format, func(t *testing.T) {
			releaseAhead(t)
			tb := newStartTable(t, tableProject{large: true})
			t.Setenv("HOME", t.TempDir())
			t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
			tb.prepare(t, startRow{direction: 2000, oneOff: true}, "once", hooks.Provider(format))
			copyFixtureTree(t, filepath.Join(v0143, ".codex"), filepath.Join(tb.projDir, ".codex"))
			out, err := execCerneStdin(t, sessionPayload("once", tb.projDir, "startup"), "hook", "session-context", "--format", format)
			if err != nil {
				t.Fatal(err, out)
			}
			text := contextEnvelope(t, out).HookSpecificOutput.AdditionalContext
			for _, want := range []string{"renewed", "(/hooks)"} {
				if !strings.Contains(text, want) {
					t.Errorf("the renewal is not said (%q):\n%s", want, strings.ReplaceAll(text, "north ", ""))
				}
			}
			if n := len([]rune(text)); n >= 10000 {
				t.Errorf("%d characters", n)
			}
		})
	}
}

// B-0190: with no room left, a stale clone and a .docs/ materialized from the
// cache are not told as a renewal, and the second, said only once, stays.
func TestSessionStartWithNoRoomSaysNoRenewalThatDidNotHappen(t *testing.T) {
	releaseAhead(t)
	tb := newStartTable(t, tableProject{large: true})
	tb.prepare(t, startRow{direction: 2000, oneOff: true}, "full", hooks.ProviderClaude)
	t.Setenv("CERNE_HOOK_RULES_CHARS", "9999")
	out, err := execCerneStdin(t, sessionPayload("full", tb.projDir, "startup"), "hook", "channel", "--point", "session-start")
	if err != nil {
		t.Fatal(err, out)
	}
	if strings.Contains(out, "renewed") {
		t.Errorf("claude: says a renewal that did not happen:\n%s", strings.ReplaceAll(out, "north ", ""))
	}
	if err := os.RemoveAll(filepath.Join(tb.projDir, ".docs")); err != nil {
		t.Fatal(err)
	}
	out, err = execCerneStdin(t, sessionPayload("cache", tb.projDir, "startup"), "hook", "session-context", "--format", "codex")
	if err != nil {
		t.Fatal(err, out)
	}
	text := contextEnvelope(t, out).HookSpecificOutput.AdditionalContext
	if strings.Contains(text, "renewed") || !strings.Contains(text, "`cerne pull`") {
		t.Errorf("codex:\n%s", strings.ReplaceAll(text, "north ", ""))
	}
}
