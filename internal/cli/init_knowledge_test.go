package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/guide"
)

// TestInitKnowledgeClosing: init --knowledge marks the project and closes with
// the knowledge steps, never the feature ones.
// E-0007 crit. 1
// F-0529 crit. 1
func TestInitKnowledgeClosing(t *testing.T) {
	gitignoreEnv(t)
	localBackendEnv(t)
	dir := gitRepoDir(t)
	out, err := execInit(t, "--name", "know", "--knowledge", "--dir", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	rc, err := os.ReadFile(filepath.Join(dir, ".cernerc"))
	if err != nil || !strings.Contains(string(rc), "[project]") || !strings.Contains(string(rc), "knowledge = true") {
		t.Fatalf(".cernerc lacks the mark (%v):\n%s", err, rc)
	}
	for _, want := range []string{
		"1. Open the dashboard: cerne ui  (http://localhost:7717)",
		`2. Ask your agent: "` + guide.InterviewAsk + `"`, // F-0580
		`3. Ask your agent: "` + guide.FirstNoteAsk + `"`,
		`4. Register an external source: cerne reference new "<title>" --url <url>`,
		`5. ` + guide.KnowledgeAskLine,
		"First week: " + guide.FirstWeekURL,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	for _, bad := range []string{"Approve the spec", "register the feature", guide.FirstFeatureAsk} {
		if strings.Contains(out, bad) {
			t.Errorf("knowledge closing carries %q:\n%s", bad, out)
		}
	}
}

// TestInitWithoutKnowledgeClosesAsToday: no flag, no mark, the feature closing.
// F-0529 crit. 4
func TestInitWithoutKnowledgeClosesAsToday(t *testing.T) {
	gitignoreEnv(t)
	localBackendEnv(t)
	dir := gitRepoDir(t)
	out, err := execInit(t, "--name", "code", "--dir", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	rc, _ := os.ReadFile(filepath.Join(dir, ".cernerc"))
	if strings.Contains(string(rc), "knowledge") {
		t.Errorf(".cernerc carries the mark without the flag:\n%s", rc)
	}
	// Step 4 since F-0580: the interview comes before the feature request.
	if !strings.Contains(out, "4. Approve the spec on the dashboard.") || strings.Contains(out, "cerne reference new") {
		t.Errorf("feature closing changed:\n%s", out)
	}
}
