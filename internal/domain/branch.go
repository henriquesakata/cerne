package domain

import (
	"regexp"
	"slices"
	"strings"
)

// branchIDRe matches a feature-family id in a branch name, where the dash is
// often dropped (fix/b0012-prompt, feature/f0432-help-groups): the id sits
// between separators, so a word that merely holds letters and digits is not one.
var branchIDRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(` + FeatureIDPrefix() + `)-?(\d{4,})\b`)

// BranchIDs returns the feature-family ids a branch name cites, canonical and
// deduplicated in first-seen order: the rule of the commit guard (F-0225) and
// of the branch reader of cerne next (F-0600).
func BranchIDs(branch string) []string {
	var ids []string
	for _, m := range branchIDRe.FindAllStringSubmatch(branch, -1) {
		if id := strings.ToUpper(m[1] + "-" + m[2]); !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}
