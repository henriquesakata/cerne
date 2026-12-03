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

// remoteText is what the host itself said in out: on each line, the text after
// the first "remote:". The command's own arguments come before it, and a ref
// cannot contain ':', so a branch named like a marker never counts.
func remoteText(out string) string {
	var b strings.Builder
	for _, line := range strings.Split(out, "\n") {
		if i := strings.Index(line, "remote:"); i >= 0 {
			b.WriteString(line[i+len("remote:"):])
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
