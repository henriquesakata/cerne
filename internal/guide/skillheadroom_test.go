package guide_test

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
	"github.com/henriquesakata/cerne/internal/skills"
)

// movedFromSkill is one passage F-0675 moved out of SKILL.md: the heading it
// left (a "## " or "### " heading of SKILL.md), the reference file and section
// it went to, and the question an agent asks about it, without the feature's
// name.
var movedFromSkill = []struct{ from, file, title, question string }{
	{"## Overview", "lifecycle.md", "Reading state: what context, brief and show print",
		"what do context, brief and show print and how do I read the real state of a feature"},
	{"## Feature loop", "lifecycle.md", "Facets and components at card birth",
		"which facets are allowed and what happens when a component name is close to an existing one"},
	{"## Feature loop", "lifecycle.md", "Editing a spec after it was approved",
		"I changed the spec after it was approved, what happens to the approval and to the plan"},
	{"### Human gates", "lifecycle.md", "Waiting for a human gate and the card notice",
		"how do I get woken when the human approves or accepts the card"},
	{"### Human gates", "lifecycle.md", "What the project queue lists after the complete",
		"what is still missing for the delivery after the complete and who does it"},
	{"## Validate locally", "validate-and-settings.md", "Syncing when another agent advanced the backend",
		"how do I sync when another agent advanced the backend and the same document conflicts"},
	{"## Hard rules", "validate-and-settings.md", "docs.lock, .gitattributes and pin_branch",
		"why did docs.lock not change after a push on a branch that is not the pin branch"},
}

// skillSection returns the text of the SKILL.md section whose heading starts
// with from, up to the next heading of the same or a higher level.
func skillSection(t *testing.T, from string) string {
	t.Helper()
	level := strings.Index(from, " ")
	var out []string
	in := false
	for _, l := range strings.Split(skills.All()[0].Content, "\n") {
		if strings.HasPrefix(l, from) {
			in = true
		} else if in && strings.HasPrefix(l, "#") && strings.Index(l, " ") <= level {
			break
		}
		if in {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		t.Fatalf("SKILL.md has no section %q", from)
	}
	return strings.Join(out, "\n")
}

// F-0675 crit. 4: each SKILL.md section that lost text points to the reference
// file it went to.
func TestSkillSectionsPointToWhereTheirDetailWent(t *testing.T) {
	for _, m := range movedFromSkill {
		if !strings.Contains(skillSection(t, m.from), "reference/"+m.file) {
			t.Errorf("SKILL.md %q does not point to reference/%s", m.from, m.file)
		}
	}
}

// F-0675 crit. 4: every reference file stays listed under "## Reference files".
func TestEveryReferenceFileIsListed(t *testing.T) {
	listed := skillSection(t, "## Reference files")
	for _, r := range skills.All()[0].References {
		name := r.RelPath[strings.LastIndex(r.RelPath, "/")+1:]
		if !strings.Contains(listed, "`"+name+"`") {
			t.Errorf("reference/%s is not listed in ## Reference files", name)
		}
	}
}

// F-0675 crit. 5: asked about a moved passage without the feature's name, the
// guide answers with the section it moved to, in reference/, at rank 1.
func TestGuideAnswersAMovedPassageFromItsReferenceSection(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, m := range movedFromSkill {
		got := guide.Search(corpus, m.question, 1)
		if len(got) != 1 || got[0].Title != m.title || got[0].Source != "reference: "+m.file {
			t.Errorf("%q: rank 1 is %+v, want %q in reference: %s", m.question, got, m.title, m.file)
		}
	}
}
