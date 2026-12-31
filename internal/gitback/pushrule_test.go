package gitback

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// gitPushErr is a push error as finishGitCmd shapes it: the command, then
// stderr glued to it on the first line, then stdout's porcelain lines.
func gitPushErr(spec, stderr, stdout string) error {
	return errors.New("git push --porcelain origin " + spec + ": " + stderr + "\n" + stdout + " (exit status 1)")
}

// pushRuleRefusals are the refusals of the three hosts, as their clients see
// them: GitHub's taken from a real push (F-0557 Gauntlet), GitLab's and
// Gitea's built from the messages in their sources (R-0182, R-0181).
var pushRuleRefusals = map[string]string{
	"github-gh013": "remote: error: GH013: Repository rule violations found for refs/heads/main.        \n" +
		"remote: Review all repository rules at https://github.com/o/r/rules?ref=refs%2Fheads%2Fmain        \n" +
		"remote: - Cannot create ref due to creations being restricted.        \n" +
		"remote: - Commits must have verified signatures.        \n" +
		"remote:   Found 1 violation:        ",
	"github-gh006":           "remote: error: GH006: Protected branch update failed for refs/heads/main.\nremote: error: Commits must have verified signatures.",
	"gitlab-protected":       "remote: GitLab: You are not allowed to push code to protected branches on this project.",
	"gitlab-create":          "remote: GitLab: You are not allowed to create protected branches on this project.",
	"gitlab-force":           "remote: GitLab: You are not allowed to force push code to a protected branch on this project.",
	"gitlab-initial":         "remote: GitLab: You cannot push the initial commit because the default branch is protected and your role does not allow it.",
	"gitlab-unsigned":        "remote: GitLab: Commit 1a2b3c4: Commit must be signed",
	"gitlab-committer":       "remote: GitLab: Committer email 'cerne@local' is not verified.",
	"gitlab-committer-other": "remote: GitLab: You cannot push commits for 'cerne@local'. You can only push commits if the committer email is one of your own verified emails.",
	"gitea-protected":        "remote: \nremote: Not allowed to push to protected branch main\nremote: ",
	"gitea-force":            "remote: Not allowed to force-push to protected branch main",
	"gitea-force-rule":       "remote: Branch main is protected from force push",
	"gitea-unverified":       "remote: \nremote: Branch main is protected from unverified commit 1a2b3c4d\nremote: ",
}

// TestPushRuleHintPerHost: a refusal by a repository rule of GitHub, GitLab
// or Gitea keeps git's whole error and gains the hint, matched by
// ErrPushRuleViolation and by the original error alike.
// F-0558 crit. 1, 2, 3, 6, 8
// F-0559 crit. 4
func TestPushRuleHintPerHost(t *testing.T) {
	for name, stderr := range pushRuleRefusals {
		t.Run(name, func(t *testing.T) {
			orig := gitPushErr("refs/heads/main:refs/heads/main", stderr,
				"!\trefs/heads/main:refs/heads/main\t[remote rejected] (pre-receive hook declined)\nDone")
			err := withPushRuleHint(orig, remoteText(orig.Error()))
			if !errors.Is(err, ErrPushRuleViolation) {
				t.Fatalf("err = %v, want ErrPushRuleViolation", err)
			}
			if !errors.Is(err, orig) {
				t.Error("the original error left the chain")
			}
			msg := err.Error()
			if !strings.Contains(msg, orig.Error()) {
				t.Errorf("git's error is not whole in:\n%s", msg)
			}
			for _, want := range []string{`cerne guide "signed commits"`, "git.commit_as", "git.backend_branch"} {
				if !strings.Contains(msg, want) {
					t.Errorf("hint lacks %s:\n%s", want, msg)
				}
			}
			if lines := strings.Count(pushRuleHint, "\n") + 1; lines > 2 {
				t.Errorf("hint is %d lines, want at most 2", lines)
			}
		})
	}
}

// TestPushRuleHintOnlyForRules: a stale base, a bare "pre-receive hook
// declined", a marker in the command's own arguments and an unrelated error
// stay as they were.
// F-0558 crit. 5, 7
func TestPushRuleHintOnlyForRules(t *testing.T) {
	cases := map[string]error{
		"non-fast-forward": gitPushErr("refs/heads/main:refs/heads/main",
			"To /tmp/origin.git", "!\trefs/heads/main:refs/heads/main\t[rejected] (non-fast-forward)\nDone"),
		"bare hook decline": gitPushErr("refs/heads/main:refs/heads/main",
			"remote: custom policy says no", "!\trefs/heads/main:refs/heads/main\t[remote rejected] (pre-receive hook declined)\nDone"),
		"marker in the branch name": gitPushErr("refs/heads/gh013-commit-must-be-signed:refs/heads/gh013-commit-must-be-signed",
			"fatal: unable to access the remote", ""),
		// A branch ending in "remote" puts "remote:" inside the refspec itself.
		"branch named like a remote line": gitPushErr("refs/heads/gh013-remote:refs/heads/gh013-remote",
			"fatal: unable to access the remote", ""),
		"unrelated": errors.New("dial tcp: connection refused"),
	}
	for name, orig := range cases {
		t.Run(name, func(t *testing.T) {
			err := withPushRuleHint(orig, remoteText(orig.Error()))
			if err != orig {
				t.Errorf("err = %v, want the original untouched", err)
			}
		})
	}
	if withPushRuleHint(nil, "remote text with GH013") != nil {
		t.Error("a nil error gained a hint")
	}
}

// TestRemoteTextIgnoresCase: markers match whatever the case on the remote
// line, and only the text after "remote:" counts.
// F-0558 crit. 7
func TestRemoteTextIgnoresCase(t *testing.T) {
	orig := gitPushErr("refs/heads/main:refs/heads/main", "remote: BRANCH MAIN IS PROTECTED FROM UNVERIFIED COMMIT abc", "")
	if err := withPushRuleHint(orig, remoteText(orig.Error())); !errors.Is(err, ErrPushRuleViolation) {
		t.Errorf("upper-case Gitea refusal: err = %v, want ErrPushRuleViolation", err)
	}
	if got := remoteText("git push x refs/heads/gh013: plain stderr\nno prefix here"); got != "" {
		t.Errorf("remoteText of lines without remote: = %q, want empty", got)
	}
}

// refusingOrigin is a fixture whose origin's pre-receive hook prints refusal
// on stderr and declines every push, as a host enforcing a rule does.
func refusingOrigin(t *testing.T, refusal string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("no /bin/sh for the hook")
	}
	origin, clone, _ := fixture(t)
	hook := "#!/bin/sh\ncat >/dev/null\ncat >&2 <<'EOF'\n" + refusal + "\nEOF\nexit 1\n"
	if err := os.MkdirAll(filepath.Join(origin, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(origin, "hooks", "pre-receive"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, clone, "next.txt", "n")
	if _, err := CommitAll(clone, "next"); err != nil {
		t.Fatalf("CommitAll: %v", err)
	}
	return clone
}

// TestPushRuleHintFromHost: a host's refusal reaches Push's error with the
// hint on both push paths; on go-git the hook's lines come from the progress
// channel. A hook that declines with no rule marker gets no hint.
// F-0558 crit. 4, 5
func TestPushRuleHintFromHost(t *testing.T) {
	paths := map[string]func(*testing.T){
		"git binary": requireGitBin,
		"go-git":     withoutGitBin,
	}
	for name, setPath := range paths {
		t.Run(name, func(t *testing.T) {
			setPath(t)
			clone := refusingOrigin(t, "error: GH013: Repository rule violations found for refs/heads/main.\n- Commits must have verified signatures.")
			err := Push(clone)
			if !errors.Is(err, ErrPushRuleViolation) {
				t.Fatalf("Push err = %v, want ErrPushRuleViolation", err)
			}
			if !strings.Contains(err.Error(), "Commits must have verified signatures") || !strings.Contains(err.Error(), pushRuleHint) {
				t.Errorf("Push err lacks the host's text or the hint:\n%v", err)
			}

			plain := refusingOrigin(t, "custom policy says no")
			err = Push(plain)
			if err == nil || errors.Is(err, ErrPushRuleViolation) || strings.Contains(err.Error(), "hint:") {
				t.Errorf("hook decline without a marker: err = %v, want a refusal with no hint", err)
			}
		})
	}
}

// F-0806 crit. 10: a server's no is told from its other refusals by the status
// of the ref, on both push paths, whatever a hook prints.
func TestIsPushDeclined(t *testing.T) {
	const spec = "refs/heads/main:refs/heads/main"
	status := func(s string) string { return "!\t" + spec + "\t" + s + "\nDone" }
	for name, c := range map[string]struct {
		err  error
		want bool
	}{
		"nil":            {nil, false},
		"hook":           {gitPushErr(spec, "remote: no secrets", status("[remote rejected] (pre-receive hook declined)")), true},
		"host rule":      {gitPushErr(spec, "remote: error: GH013", status("[remote rejected] (push declined due to repository rule violations)")), true},
		"with the hint":  {withPushRuleHint(gitPushErr(spec, "remote: error: GH013", status("[remote rejected] (pre-receive hook declined)")), "gh013"), true},
		"go-git":         {errors.New("command error on refs/heads/main: pre-receive hook declined\nremote: no secrets"), true},
		"lost race":      {gitPushErr(spec, "remote: error: cannot lock ref", status("[remote rejected] (failed to update ref)")), false},
		"stale":          {gitPushErr(spec, "hint", status("[rejected] (fetch first)")), false},
		"server down":    {gitPushErr(spec, "remote: Internal Server Error", status("[remote rejected] (Internal Server Error)")), false},
		"go-git, race":   {errors.New("command error on refs/heads/main: failed to update ref\nremote: declined"), false},
		"hook text only": {gitPushErr(spec, "remote: command error on refs/heads/main: declined\nremote: ! [remote rejected] (declined)", status("[remote rejected] (failed to update ref)")), false},
		"no network":     {errors.New("network timeout exceeded: push after 1m0s: context deadline exceeded"), false},
	} {
		if got := IsPushDeclined(c.err); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
