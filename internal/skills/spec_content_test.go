package skills

import (
	"strings"
	"testing"
)

// F-0796 crit. 10: the skill teaches what the spec template asks for.
func TestSkillSpecStructureTeachesTheTemplateRule(t *testing.T) {
	refs := references(t)
	_, spec, _ := strings.Cut(refs["templates.md"], "## Spec structure")
	spec, _, _ = strings.Cut(spec, "## Plan structure")
	for file, tc := range map[string]struct {
		text  string
		wants []string
	}{
		"templates.md": {spec, []string{
			"would the agent find this by reading the code? Would it go looking for it?",
			"When both answers are yes, leave it out.",
			"the pain **today**", "for whom and why now", "not a map of the code",
			"**Where else it shows** (pt-BR: Onde mais aparece)", "Do not list the files to edit.",
			"only what is hard to prove or manual", "No list of one test per criterion",
			"**Recommended execution (agent)**", "only when it matters",
		}},
		"language.md":  {refs["language.md"], []string{"Where else it shows", "Onde mais aparece"}},
		"lifecycle.md": {refs["lifecycle.md"], []string{"only what an agent would not find in the code or would not look for"}},
	} {
		for _, want := range tc.wants {
			if !strings.Contains(tc.text, want) {
				t.Errorf("%s lacks %q", file, want)
			}
		}
	}
	for _, gone := range []string{"the test plan (TDD), 1:1", "by module/package"} {
		if strings.Contains(spec, gone) {
			t.Errorf("templates.md still says %q", gone)
		}
	}
}
