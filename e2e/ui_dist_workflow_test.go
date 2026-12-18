package e2e_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func workflowText(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("../.github/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func wantAll(t *testing.T, file, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("%s lacks %q", file, w)
		}
	}
}

func wantNone(t *testing.T, file, text string, nots ...string) {
	t.Helper()
	for _, w := range nots {
		if strings.Contains(text, w) {
			t.Errorf("%s must not contain %q", file, w)
		}
	}
}

// F-0652 crit. 1: a push to main touching ui/** rebuilds in node:24 and pushes
// the dist with a retry; the dist commit must not retrigger the workflow.
func TestUIDistBuildWorkflowRunsOnMain(t *testing.T) {
	f := "workflows/ui-dist-build.yml"
	y := workflowText(t, f)
	wantAll(t, f, y,
		"branches: [main]", "'ui/**'", "'!ui/dist/**'",
		"container: node:24", "environment: dist",
		"secrets.CERNE_DIST_PUSH_KEY", "ssh-key:", "ref: main",
		"cancel-in-progress: false", "safe.directory",
		"sh .github/scripts/ui-dist-push.sh", "exit 0")
	// F-0652 crit. 1: the exclusion must come after the include (GitHub applies patterns in order).
	if inc, exc := strings.Index(y, "'ui/**'"), strings.Index(y, "'!ui/dist/**'"); inc < 0 || exc < inc {
		t.Error("ui-dist-build.yml: '!ui/dist/**' must come after 'ui/**' in on.push.paths")
	}
	wantAll(t, f, y, "workflow_dispatch:")
	s := workflowText(t, "scripts/ui-dist-push.sh")
	wantAll(t, "ui-dist-push.sh", s, "reset --hard origin/main", "UI_DIST_ATTEMPTS", "fetch first|non-fast-forward")
}

// F-0652 crit. 2, 3: the PR guard fails any PR touching ui/dist and compares
// nothing for a PR that changes only ui/src.
func TestUIDistDriftIsAPRGuardOnly(t *testing.T) {
	f := "workflows/ui-dist-drift.yml"
	y := workflowText(t, f)
	wantAll(t, f, y, "pull_request:", "paths: ['ui/dist/**']", "maintained only by the main-branch writer", "exit 1")
	wantNone(t, f, y, "push:", "npm ci", "npm run build", "ui/**")
}

// F-0652 crit. 4: a tag whose ui/dist is stale cannot be released.
func TestReleaseRefusesStaleUIDist(t *testing.T) {
	f := "workflows/release.yml"
	y := workflowText(t, f)
	i := strings.Index(y, "\n  ui-dist:\n")
	if i < 0 {
		t.Fatal("release.yml has no `ui-dist` job")
	}
	job := y[i+1:]
	if j := strings.Index(job[len("  ui-dist:\n"):], "\n  release:\n"); j >= 0 {
		job = job[:len("  ui-dist:\n")+j]
	}
	wantAll(t, f, job, "container: node:24", "npm ci", "npm run build", "git diff --cached --exit-code -- ui/dist", "wait for ui-dist-build on main")
	rel := y[strings.Index(y, "\n  release:\n")+1:]
	if m := regexp.MustCompile(`\n  [\w-]+:\n`).FindStringIndex(rel[len("  release:\n"):]); m != nil {
		rel = rel[:len("  release:\n")+m[0]]
	}
	wantAll(t, f, rel, "needs: ui-dist")
}

// F-0652 crit. 5: the dist commit is identifiable and has no [skip ci].
func TestUIDistCommitIsIdentifiableAndRunsCI(t *testing.T) {
	s := workflowText(t, "scripts/ui-dist-push.sh")
	wantAll(t, "ui-dist-push.sh", s, "user.name \"cerne-ci\"", "chore(ui): rebuild ui/dist")
	wantNone(t, "ui-dist-push.sh", s, "[skip ci]")
	wantNone(t, "ui-dist-build.yml", workflowText(t, "workflows/ui-dist-build.yml"), "[skip ci]", "GITHUB_TOKEN")
}
