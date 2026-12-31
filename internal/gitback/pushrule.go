package gitback

import (
	"errors"
	"fmt"
	"strings"
)

// ErrPushRuleViolation: the backend host refused a push by one of its
// repository rules — signed commits, protected or allowed branches, the
// committer's email (F-0558). The error carries a hint to the guide.
var ErrPushRuleViolation = errors.New("push refused by a repository rule of the backend host")

// pushRuleHint points whoever reads the refusal (a person or an agent) at the
// guide and the two [git] settings, without repeating the guide.
const pushRuleHint = "hint: the backend host refused this push by a repository rule (signed commits, protected or allowed branches, committer email).\n" +
	`hint: see cerne guide "signed commits" — settings git.commit_as and git.backend_branch.`

// pushRuleMarkers are the phrases, lower-cased, with which each host states
// such a refusal. A host that rewords one stops getting the hint and nothing
// else changes; update the phrase from the source named beside it.
var pushRuleMarkers = []string{
	// GitHub: rulesets (GH013) and classic branch protection (GH006).
	"gh013", "gh006", "repository rule violations", "commits must have verified signatures",
	// GitLab: lib/gitlab/checks/branch_check.rb (R-0182).
	"you are not allowed to push code to protected branches",
	"you are not allowed to create protected branches",
	"you are not allowed to force push code to a protected branch",
	"the default branch is protected",
	// GitLab push rules: ee/lib/ee/gitlab/checks/push_rules/commit_check.rb (R-0182).
	"commit must be signed",
	"committer email",
	"you can only push commits if the committer email",
	// Gitea and Forgejo: routers/private/hook_pre_receive.go (R-0181).
	"not allowed to push to protected branch",
	"not allowed to force-push to protected branch",
	"is protected from force push",
	"is protected from unverified commit",
}

// remoteText is what the host itself said in out: the lines git prints as
// "remote: …". Such a line starts the output line, or follows ": " on the
// first one, where the error glues git's stderr to the command. A refspec
// holds no space, so a branch named like a marker, or ending in "remote",
// never counts.
func remoteText(out string) string {
	var b strings.Builder
	for _, line := range strings.Split(out, "\n") {
		rest, ok := strings.CutPrefix(line, "remote:")
		if !ok {
			_, rest, ok = strings.Cut(line, ": remote:")
		}
		if ok {
			b.WriteString(rest)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// asRemoteLines writes what the host said on go-git's progress channel the
// way the git binary prints it, one "remote: " line each, so a refusal reads
// the same on both push paths. A progress update ends in '\r'; each counts.
func asRemoteLines(side string) string {
	lines := strings.FieldsFunc(side, func(r rune) bool { return r == '\n' || r == '\r' })
	for i, l := range lines {
		lines[i] = "remote: " + l
	}
	return strings.Join(lines, "\n")
}

// withPushRuleHint wraps err with ErrPushRuleViolation and the hint when the
// host's text carries a repository-rule marker; any other error comes back as
// it was. errors.Is still finds the original error.
func withPushRuleHint(err error, remote string) error {
	if err == nil {
		return nil
	}
	text := strings.ToLower(remote)
	for _, m := range pushRuleMarkers {
		if strings.Contains(text, m) {
			return fmt.Errorf("%w: %w\n%s", ErrPushRuleViolation, err, pushRuleHint)
		}
	}
	return err
}

// IsPushDeclined reports that the server received the push and one of its hooks
// or rules said no: the same commit would be refused every time. It reads the
// status the server gave the ref ("pre-receive hook declined", "push declined
// due to repository rule violations"), on the line each push path puts it,
// never what a hook printed: git and asRemoteLines start that with "remote:".
func IsPushDeclined(err error) bool {
	if err == nil {
		return false
	}
	for _, line := range strings.Split(err.Error(), "\n") {
		_, status, ok := strings.Cut(line, "[remote rejected] (")
		if ok = ok && strings.HasPrefix(line, "!"); !ok { // go-git
			var before string
			before, status, ok = strings.Cut(line, "command error on refs/")
			ok = ok && !strings.Contains(before, "remote:")
		}
		if ok && strings.Contains(status, "declined") {
			return true
		}
	}
	return false
}
