package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/project"
)

// F-0580 crit. 1: init on a new backend asks for the interview before the
// first feature (code project) or the first note (knowledge project).
func TestInitNewBackendAsksForTheInterviewFirst(t *testing.T) {
	for _, tc := range []struct {
		name  string
		args  []string
		after string
	}{
		{"code", nil, guide.FirstFeatureAsk},
		{"knowledge", []string{"--knowledge"}, guide.FirstNoteAsk},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gitignoreEnv(t)
			localBackendEnv(t)
			args := append([]string{"--name", "iv", "--dir", gitRepoDir(t)}, tc.args...)
			out, err := execInit(t, args...)
			if err != nil {
				t.Fatalf("init: %v\n%s", err, out)
			}
			step := `  2. Ask your agent: "` + guide.InterviewAsk + `"`
			si, ai := strings.Index(out, step), strings.Index(out, tc.after)
			if si < 0 || ai < 0 || si > ai {
				t.Fatalf("interview step missing or after %q:\n%s", tc.after, out)
			}
		})
	}
}

// F-0580 crit. 2: init that joins an existing backend does not ask for the
// interview; cerne next shows it there while nothing was recorded.
func TestInitJoiningBackendSkipsTheInterview(t *testing.T) {
	localBackendEnv(t)
	oldCLIs, oldOnPath := project.FoundSubscriptionCLIs, project.AgentOnPath
	project.FoundSubscriptionCLIs = func() []string { return nil }
	project.AgentOnPath = func(string) bool { return false }
	t.Cleanup(func() { project.FoundSubscriptionCLIs, project.AgentOnPath = oldCLIs, oldOnPath })
	first, second := t.TempDir(), t.TempDir()
	if out, err := execInit(t, "--name", "solo", "--dir", first); err != nil {
		t.Fatalf("first init: %v\n%s", err, out)
	}
	out, err := execInit(t, "--name", "solo", "--dir", second)
	if err != nil {
		t.Fatalf("second init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Joined existing backend") {
		t.Fatalf("second init did not join:\n%s", out)
	}
	if strings.Contains(out, guide.InterviewAsk) {
		t.Fatalf("joining init asks for the interview:\n%s", out)
	}
	// Without the interview the feature request keeps step 2.
	for _, want := range []string{
		`  2. Ask your agent: "` + guide.FirstFeatureAsk + `"`,
		"  3. Approve the spec on the dashboard, if a critic agent has not approved it yet.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}
