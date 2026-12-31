package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/project"
)

func initWithCLIs(t *testing.T, clis ...string) string {
	t.Helper()
	old := project.FoundSubscriptionCLIs
	project.FoundSubscriptionCLIs = func() []string { return clis }
	t.Cleanup(func() { project.FoundSubscriptionCLIs = old })
	// F-0580: a backend of its own, so init always creates it (never joins
	// one left in the real data root by an earlier run).
	localBackendEnv(t)
	// F-0630: --agents claude, so a CLI found on PATH is one init left out
	// (without the flag init would connect it and print no Connect step).
	out, err := execInit(t, "--name", "cx", "--agents", "claude", "--dir", gitRepoDir(t))
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	return out
}

// F-0474 crit. 4: a detected agent CLI that init did not connect gets its
// Connect step before "Ask your agent".
func TestInitClosingConnectsDetectedAgentFirst(t *testing.T) {
	out := initWithCLIs(t, "claude", "codex")
	connect := "  2. Connect codex (found on your PATH): cerne hook install --provider codex && cerne skill install"
	ask := `  4. Ask your agent: "` + guide.FirstFeatureAsk + `"` // F-0580: the interview is step 3
	ci, ai := strings.Index(out, connect), strings.Index(out, ask)
	if ci < 0 || ai < 0 || ci > ai {
		t.Fatalf("Connect step must come before Ask:\n%s", out)
	}
	if !strings.Contains(out, "  5. Approve the spec on the dashboard, if a critic agent has not approved it yet.") {
		t.Errorf("steps not renumbered:\n%s", out)
	}
	// F-0484: init never suggests opening the network.
	if strings.Contains(out, "--network") {
		t.Errorf("init closing suggests --network:\n%s", out)
	}
}

func TestInitClosingConnectsSeveralAgentsOnOneLine(t *testing.T) {
	out := initWithCLIs(t, "cursor-agent", "gemini")
	want := "  2. Connect cursor, gemini (found on your PATH): cerne hook install --provider cursor,gemini && cerne skill install"
	if !strings.Contains(out, want) {
		t.Fatalf("missing %q:\n%s", want, out)
	}
}

// No agent CLI on PATH: the closing is the one init always printed.
func TestInitClosingWithoutUnconnectedAgentsHasNoConnectStep(t *testing.T) {
	out := initWithCLIs(t, "claude")
	if strings.Contains(out, "Connect ") {
		t.Fatalf("unexpected Connect step:\n%s", out)
	}
	// F-0580: the interview (2) before the feature request (3).
	for _, want := range []string{
		`  2. Ask your agent: "` + guide.InterviewAsk + `"`,
		`  3. Ask your agent: "` + guide.FirstFeatureAsk + `"`,
		"  4. Approve the spec on the dashboard, if a critic agent has not approved it yet.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

// F-0569 crit. 7: droid on PATH is a sign the person uses Droid, though it is
// no subscription CLI of the AI layer.
func TestInitClosingConnectsDroidFoundOnPath(t *testing.T) {
	old := project.AgentOnPath
	project.AgentOnPath = func(bin string) bool { return bin == "droid" }
	t.Cleanup(func() { project.AgentOnPath = old })
	out := initWithCLIs(t, "claude")
	want := "  2. Connect droid (found on your PATH): cerne hook install --provider droid && cerne skill install"
	if !strings.Contains(out, want) {
		t.Fatalf("missing %q:\n%s", want, out)
	}
}
