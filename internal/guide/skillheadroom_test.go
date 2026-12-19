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
	{"## Overview", "lifecycle.md", "Reading state: context, brief and show",
		"what do context, brief and show print and how do I read the real state of a feature"},
	{"## Feature loop", "lifecycle.md", "Facets and components at card birth",
		"is the facet infra code data process or auth, and is an unknown facet rejected"},
	{"## Feature loop", "lifecycle.md", "Editing an approved spec",
		"plan-older-than-spec warning after I edited an approved spec, and the stale approval"},
	{"## Feature loop", "lifecycle.md", "The cost stamp",
		"what is the cost not stamped warning when the work ran on another machine"},
	{"### Human gates", "lifecycle.md", "Waiting for a human gate",
		"run in the background to be woken when the human acts, or read the card notice at the next turn"},
	{"### Human gates", "lifecycle.md", "What the queue lists after the complete",
		"what is still missing for the delivery after the complete and who does it"},
	{"### Human gates", "lifecycle.md", "The note a learning complements",
		"a learning passes the bar, what note does it complement or supersede, errata or supersede by"},
	{"### Human gates", "lifecycle.md", "A feature stuck on Ready",
		"what does the stale-ready rule flag on a feature stuck on implemented"},
	{"## Validate locally", "lifecycle.md", "Syncing when the backend may have advanced (parallel agents)",
		"how do I sync when another agent advanced the backend and the same document conflicts"},
	{"## Criteria and tests", "templates.md", "What lint reports on criteria and tests",
		"which entities are charged by the criterion without test rule and how do I turn it off"},
	{"## Errata", "errata.md", "Editing an implemented result, retagging",
		"I edited the result of an implemented feature in docs, how do I send it with push reason, and which tags are open"},
	{"## Knowledge routing", "notes-and-knowledge.md", "Why machine-specific memory stays local",
		"why must a machine-specific memory never be pushed to the notes"},
	{"## Hard rules", "validate-and-settings.md", "The code-docs pin: .gitattributes and pin_branch",
		"why did the pin not change after a push on a branch that is not the pin branch and what does gitattributes wire"},
	{"## Hard rules", "external-sources.md", "What lint flags",
		"what does lint flag as unregistered source or stale candidate"},
	{"## Hard rules", "drift.md", "Why drift needs a review",
		"why must someone review the pending automatic updates"},
	{"## Hard rules", "housekeeping.md", "Bulk-importing a doc tree",
		"how does the import of an existing doc tree work with and without the agent flag"},
	{"## Overview", "lifecycle.md", "Reading state: context, brief and show",
		"which commands cover the rest of the state and reach the history of superseded and rejected entities"},
	{"## The Gauntlet", "gauntlet.md", "Phases, verdict, dispositions and pass cap",
		"phases: the spec names the bar, the implementation runs the loop, the result proves it ran"},
	{"## Hard rules", "external-sources.md", "What lint flags",
		"how long can a candidate stay without a real spec before lint flags it as stale"},
	{"### Human gates", "lifecycle.md", "The note a learning complements",
		"when a learning passes the bar how do I record it as a note and when is it a golden-path"},
	{"## Feature loop", "lifecycle.md", "Facets and components at card birth",
		"which flag marks a new card as the correction of a defect in a delivered feature"},
}

// movedAnsweredByFAQ are moved passages the FAQ already carried: the guide
// answers them from that entry, which stays at rank 1.
var movedAnsweredByFAQ = []struct{ question, faqTitle string }{
	{"is a result Acceptance line that cites only a verificação manual criterion still charged", "`cerne feature complete` or `cerne lint` complains a criterion has no test"},
}

// skillSection returns the text of the SKILL.md section whose heading starts
// with from, up to the next heading of any level.
func skillSection(t *testing.T, from string) string {
	t.Helper()
	var out []string
	in := false
	for _, l := range strings.Split(skills.All()[0].Content, "\n") {
		if strings.HasPrefix(l, from) {
			in = true
		} else if in && strings.HasPrefix(l, "#") {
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
// file and the exact section it went to.
func TestSkillSectionsPointToWhereTheirDetailWent(t *testing.T) {
	for _, m := range movedFromSkill {
		sec := skillSection(t, m.from)
		if !strings.Contains(sec, "reference/"+m.file) || !strings.Contains(sec, m.title) {
			t.Errorf("SKILL.md %q does not point to reference/%s, %q", m.from, m.file, m.title)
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

// F-0675 crit. 5: a moved passage that an FAQ entry already carried is still
// answered, from that entry.
func TestGuideAnswersAMovedPassageTheFAQCarries(t *testing.T) {
	corpus := guide.Corpus(cli.Root())
	for _, m := range movedAnsweredByFAQ {
		got := guide.Search(corpus, m.question, 1)
		if len(got) != 1 || got[0].Source != "faq" || !strings.HasPrefix(got[0].Title, m.faqTitle) {
			t.Errorf("%q: rank 1 is %+v, want the FAQ entry %q", m.question, got, m.faqTitle)
		}
	}
}
