package domain_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// idExpression is an expression that looks for an id: a prefix, a dash and
// digits (N-\d, [A-Z]+-\d, FeatureIDPrefix()+`-\d), or one built from an id.
// anchoredHead is what keeps it from reading running text: ^ or [[.
var (
	idExpression = regexp.MustCompile(`(?:[A-Za-z)]|[A-Za-z]\](?:\+|\{[0-9,]+\})?)-\??\(?(?:\\d|\[0-9\])|entityIDPattern|QuoteMeta\((?:[^)]*ID|id)\)`)
	// featurePrefixExpr is the same after the prefix is joined as a variable.
	featurePrefixExpr = regexp.MustCompile("FeatureIDPrefix\\(\\) \\+ `\\)?-")
	anchoredHead      = regexp.MustCompile("[`\"/](?:\\^|\\(\\?[a-z]+\\)\\^|\\\\\\[\\\\\\[)")
)

// idExpressionExceptions are the unanchored id expressions outside the reader
// (basecite.go, baseid.go), each with why a base id cannot be read as this
// project's there. A new one reads free text through WithoutBaseIDs, or says
// here why its text is not prose.
var idExpressionExceptions = []struct{ file, fragment, why string }{
	{"internal/domain/branch.go", "branchIDRe =", "a branch name: git allows no colon"},
	{"internal/compile/rewrite.go", "entityIDRx =", "runs through ReplaceLocalIDs"},
	{"internal/lint/lint.go", "ackRx =", "the marker: takes a base name with the id"},
	{"internal/lint/staledecision.go", "decisionMentionRx =", "runs on WithoutBaseIDs"},
	{"internal/lint/facts.go", "noteIDRe =", "runs on WithoutBaseIDs"},
	{"internal/lint/hookrules.go", "hookNote = ", "HookCitations runs on WithoutBaseIDs"},
	{"internal/lint/criteriontest.go", "critMarkRe =", "runs on WithoutBaseIDs"},
	{"internal/lint/criteriontest.go", "bugMarkRe  =", "runs on WithoutBaseIDs"},
	{"internal/app/worklink.go", "cardIDRe =", "every caller runs it on WithoutBaseIDs"},
	{"internal/app/rulecheck.go", "checkNoteRe =", "runs on WithoutBaseIDs"},
	{"internal/app/similar.go", "similarIDRe   =", "drops the ids of every base from a card's words"},
	{"internal/app/similar.go", "servedNoteRe  =", "runs on WithoutBaseIDs"},
	{"internal/app/dreamnotes.go", "noteIDInText =", "runs on WithoutBaseIDs"},
	{"internal/app/dreamnotes.go", "quoted[i] = regexp.QuoteMeta(id)", "a git grep pattern, a superset: citedIDs filters its lines"},
	{"internal/app/dreamdecide.go", "cardIDInText =", "reads cerne's own error message"},
	{"internal/app/dreamdecide.go", "citedNoteID =", "runs through ReplaceLocalIDs"},
	{"internal/app/paidpending.go", "QuoteMeta(p.ID)", "runs on WithoutBaseIDs"},
	{"internal/app/prstate.go", "QuoteMeta(c.ID)", "a branch name: git allows no colon"},
	{"internal/index/citing.go", "QuoteMeta(id)", "runs on WithoutBaseIDs"},
	{"internal/cost/classify.go", "idRe         =", "runs on WithoutBaseIDs"},
	{"internal/cost/activity.go", "docPathRe =", "a file path"},
	{"internal/dupmatch/dupmatch.go", "idToken =", "runs on WithoutBaseIDs, base ids kept whole"},
	{"internal/gauntlet/diff.go", "featureIDRe =", "runs on WithoutBaseIDs"},
	{"internal/cli/nextdoses.go", "supersedeOk =", "reads the Fix line cerne itself wrote"},
	{"internal/cli/guardcmd.go", "guardIDRe =", "runs on WithoutBaseIDs"},
	{"internal/cli/hookgatecmd.go", "workCreatedRe =", "reads cerne's own output"},
	{"internal/cli/hookgatecmd.go", "workAdoptedRe =", "reads cerne's own output"},
	{"internal/cli/hookgatecmd.go", "workIDRe      =", "reads cerne's own output"},
	{"internal/cli/hookgatecmd.go", "startedIDRe =", "the argument of a feature start command, which refuses a base id"},
	{"internal/cli/hookgatecmd.go", "cardCreatedRe =", "reads cerne's own output"},
	{"internal/cli/hookgatecmd.go", "dreamCarriesRe =", "reads cerne's own output"},
	{"internal/cli/hookprovenancecmd.go", "completeCardRe =", "the argument of a feature complete command, which refuses a base id"},
	{"internal/guide/hints.go", "feature\\s+accept", "a command line, not prose"},
	{"internal/hooks/cmd/copilotprobe/codex.go", "(W-\\d+) created", "a probe reading cerne's own output"},
	{"ui/src/Dreaming.tsx", "children.split(", "a base id is kept out by the lookbehind"},
	{"ui/src/Dreaming.tsx", "text.replace(", "a base id is kept out by the lookbehind"},
	{"ui/src/Lessons.tsx", "children.replace(", "a base id is kept out by the lookbehind"},
}

func isProseIDExpression(line string) bool {
	line = strings.TrimSpace(line)
	if strings.HasPrefix(line, "//") {
		return false
	}
	loc := idExpression.FindStringIndex(line)
	if loc == nil {
		loc = featurePrefixExpr.FindStringIndex(line)
	}
	return loc != nil && !anchoredHead.MatchString(line[:loc[1]])
}

// F-0766 crit. 1 — a new expression that looks for an id in free text goes
// through the reader, or says why it need not.
func TestNoUnlistedIDExpression(t *testing.T) {
	// The detector itself: what it must and must not catch.
	for line, want := range map[string]bool{
		"x := regexp.MustCompile(`\\bN-[0-9]+\\b`)":                       true,
		"x := regexp.MustCompile(`[A-Z]{1,2}-\\d+`)":                      true,
		"x := regexp.MustCompile(domain.FeatureIDPrefix() + `-\\d{4}`)":   true,
		"const WIKI = /F-\\d+/g":                                          true,
		"x := regexp.MustCompile(`\\b` + regexp.QuoteMeta(p.ID) + `\\b`)": true,
		"x := regexp.MustCompile(`^N-[0-9]+$`)":                           false,
		"x := regexp.MustCompile(`\\[\\[([A-Za-z]+-\\d+)\\]\\]`)":         false,
		"var at = regexp.MustCompile(`(\\d{4}-\\d{2}-\\d{2})`)":           false,
		"// reads N-\\d in prose":                                         false,
	} {
		if got := isProseIDExpression(line); got != want {
			t.Errorf("detector(%q) = %v, want %v", line, got, want)
		}
	}
	used := make([]bool, len(idExpressionExceptions))
	for _, root := range []string{"../../internal", "../../ui/src"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel := strings.TrimPrefix(filepath.ToSlash(path), "../../")
			code := strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go") ||
				(strings.HasSuffix(rel, ".ts") || strings.HasSuffix(rel, ".tsx")) && !strings.Contains(rel, ".test.")
			if !code || rel == "internal/domain/baseid.go" || rel == "internal/domain/basecite.go" || rel == "ui/src/i18n.tsx" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
		lines:
			for n, line := range strings.Split(string(data), "\n") {
				if !isProseIDExpression(line) {
					continue
				}
				for i, e := range idExpressionExceptions {
					if e.file == rel && strings.Contains(line, e.fragment) {
						used[i] = true
						continue lines
					}
				}
				t.Errorf("%s:%d: an id expression that reads free text: run it on domain.WithoutBaseIDs (ui: keep base ids out) and list it in idExpressionExceptions with the reason, or anchor it:\n\t%s", rel, n+1, strings.TrimSpace(line))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, e := range idExpressionExceptions {
		if !used[i] {
			t.Errorf("exception %s %q matches no expression: remove it", e.file, e.fragment)
		}
	}
}
