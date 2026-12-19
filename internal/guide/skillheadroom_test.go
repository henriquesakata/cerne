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
		"is the facet infra code data process or auth, and is an unknown facet rejected"},
	{"## Feature loop", "lifecycle.md", "Editing a spec after it was approved: stale approval and plan-older-than-spec",
		"plan-older-than-spec warning after I edited an approved spec, and the stale approval"},
	{"## Feature loop", "lifecycle.md", "The cost stamp at the complete",
		"what is the cost not stamped warning when the work ran on another machine"},
	{"### Human gates", "lifecycle.md", "Waiting for a human gate: be woken in the background, or read the card notice",
		"run in the background to be woken when the human acts, or read the card notice at the next turn"},
	{"### Human gates", "lifecycle.md", "What the project queue lists after the complete",
		"what is still missing for the delivery after the complete and who does it"},
	{"### Human gates", "lifecycle.md", "Looking for an existing note before recording a learning: complement or supersede it",
		"the new learning contradicts an existing note, do I errata it or supersede it"},
	{"### Human gates", "lifecycle.md", "A feature stuck on Ready: the stale-ready window",
		"what does the stale-ready rule flag on a feature stuck on implemented"},
	{"## Validate locally", "lifecycle.md", "Syncing when the backend may have advanced (parallel agents)",
		"how do I sync when another agent advanced the backend and the same document conflicts"},
	{"## Criteria and tests", "templates.md", "Criteria and tests: what lint reports and which entities are charged",
		"which entities are charged by the criterion without test rule and how do I turn it off"},
	{"## Errata", "errata.md", "Editing an implemented result and retagging a concluded entity",
		"retag a concluded entity in any state with facet and component, closed ones included"},
	{"## Knowledge routing", "notes-and-knowledge.md", "Why a personal or machine-specific memory stays local",
		"why must a machine-specific memory never be pushed to the notes"},
	{"## Hard rules", "validate-and-settings.md", "Why a push leaves the pin untouched off the pin branch, and what .gitattributes wires",
		"why did the pin not change after a push on a branch that is not the pin branch and what does gitattributes wire"},
	{"## Hard rules", "external-sources.md", "What lint flags in an unregistered source",
		"which sources does lint flag as unregistered and which hosts are skipped"},
	{"## Hard rules", "drift.md", "Why pending drift updates need a review",
		"why must someone review the pending automatic updates"},
	{"## Hard rules", "housekeeping.md", "Bulk-importing an existing doc tree",
		"how does the import of an existing doc tree work with and without the agent flag"},
	{"## The Gauntlet", "gauntlet.md", "Verdict, dispositions and pass cap",
		"the judge ends with VERDICT A B TIE and each critic finding gets a disposition corrected refuted or accepted as a documented limit"},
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
