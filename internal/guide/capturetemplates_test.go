package guide_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/guide"
)

var templateFence = regexp.MustCompile("(?s)```markdown\n(.*?)\n```")

// F-0809 crit. 14: the guide answers with a whole runbook template for a post
// and for a video, each with every section lint asks for and a way out when
// its tool is missing.
func TestGuideGivesCaptureRunbookTemplates(t *testing.T) {
	for _, c := range []struct{ q, title, missingTool string }{
		{"runbook template to save a social media post", "social network post", "paste"},
		{"modelo de runbook para guardar um post do LinkedIn", "social network post", "paste"},
		{"runbook template to save a video", "a video", "without it"},
		{"modelo de runbook para guardar um vídeo do YouTube", "a video", "without it"},
	} {
		got := guide.Search(guide.Corpus(cli.Root()), c.q, 1)
		if len(got) != 1 || !strings.Contains(got[0].Title, c.title) {
			t.Errorf("%q: rank 1 = %+v, want the template of %s", c.q, got, c.title)
			continue
		}
		m := templateFence.FindStringSubmatch(got[0].Text)
		if m == nil {
			t.Errorf("%q: the template is cut or absent:\n%s", c.q, got[0].Text)
			continue
		}
		if missing := doccheck.MissingSections([]byte(m[1]), doclang.Runbook, doclang.EN); len(missing) > 0 {
			t.Errorf("%q: sections missing: %v", c.q, missing)
		}
		for _, h := range doclang.Sections(doclang.Runbook, doclang.PT) {
			if !strings.Contains(got[0].Text, h) {
				t.Errorf("%q: the pt-BR heading %q is not named", c.q, h)
			}
		}
		if !strings.Contains(m[1], c.missingTool) || !strings.Contains(got[0].Text, "cerne runbook new") {
			t.Errorf("%q: no way out without the tool, or no command:\n%s", c.q, got[0].Text)
		}
		// The work gate of a knowledge project refuses a file written in it.
		if strings.Contains(got[0].Text, "--file") || strings.Count(got[0].Text, "standard input") != 2 {
			t.Errorf("%q: the body must go through the standard input:\n%s", c.q, got[0].Text)
		}
	}
}

// F-0809 crit. 12, 15: the guide says how to publish the docs.lock commit, what
// a knowledge project's session asks for, and where the ideas are.
func TestGuideExplainsKnowledgeRules(t *testing.T) {
	for q, want := range map[string][]string{
		"how do I push the docs.lock commit automatically":                {"push_pin true", "push_pin false"},
		"como publicar sozinho o commit do docs.lock":                     {"push_pin true"},
		"what rules does a knowledge project get at session start":        {"consult", "yes", "ideas"},
		"why did the agent ask before saving a note in my knowledge base": {"yes"},
		"where are my ideas in a knowledge project":                       {"Ideas", "cerne idea list"},
		"onde ficam as ideias num projeto de conhecimento":                {"Ideas", "cerne idea list"},
	} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 {
			t.Errorf("%q: no answer", q)
			continue
		}
		for _, w := range want {
			if !strings.Contains(got[0].Text, w) {
				t.Errorf("%q: rank 1 %q lacks %q:\n%s", q, got[0].Title, w, got[0].Text)
			}
		}
	}
}
