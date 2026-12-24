package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const researchBodyPT = "## Método\n\nBusquei \"spec-driven development\" em cinco fontes.\n\n## Achados\n\nA deriva da spec é a dor principal.\n\n## Lacunas\n\nNenhuma.\n"
const researchBodyEN = "## Method\n\nSearched five sources.\n\n## Findings\n\nSpec drift hurts most.\n\n## Gaps\n\nNone.\n"

func researchIn(title, body string) ResearchInput {
	return ResearchInput{Title: title, Body: body}
}

// F-0548 crit. 1: one commit holds the entity, the document and the event.
func TestCreateResearchWritesEntityDocAndEvent(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	before := originCommits(t, origin)
	r, _, err := CreateResearch(repoDir, projDir, researchIn("  O que dói no SDD?  ", researchBodyPT))
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "Q-0001" || r.Title != "O que dói no SDD?" || r.CreatedAt.IsZero() || r.CreatedBy == "" {
		t.Fatalf("research = %+v", r)
	}
	got, err := store.LoadResearch(repoDir, r.ID)
	if err != nil || got.Title != r.Title {
		t.Fatalf("LoadResearch = %+v, %v", got, err)
	}
	doc, err := os.ReadFile(filepath.Join(repoDir, "content", "research", "Q-0001.md"))
	if err != nil || !strings.Contains(string(doc), "cerne_id: Q-0001") || !strings.Contains(string(doc), "## Lacunas") {
		t.Fatalf("doc = %q, %v", doc, err)
	}
	if p := createdPayload(t, repoDir, r.ID, "research.created"); p["title"] != r.Title {
		t.Fatalf("research.created payload = %v", p)
	}
	if n := originCommits(t, origin) - before; n != 1 {
		t.Fatalf("commits pushed = %d, want 1", n)
	}
}

// F-0548 crit. 2: an empty, template-only or incomplete body is refused with
// nothing written and no id spent; the error shows the three sections.
func TestCreateResearchRefusesBadBody(t *testing.T) {
	for name, tc := range map[string]struct {
		lang, body string
		want       []string
	}{
		"empty-pt":      {"", "", []string{"## Método", "## Achados", "## Lacunas"}},
		"template-pt":   {"", "## Método\n\n## Achados\n\n## Lacunas\n", []string{"## Método"}},
		"missing-pt":    {"", "## Método\n\nx\n\n## Achados\n\ny\n", []string{"## Lacunas"}},
		"empty-en":      {"en", "  \n", []string{"## Method", "## Findings", "## Gaps"}},
		"missing-en":    {"en", "## Method\n\nx\n\n## Gaps\n\ny\n", []string{"## Findings"}},
		"template-en":   {"en", "<!-- fill -->\n## Method\n## Findings\n## Gaps\n", []string{"## Gaps"}},
		// Only the headings of the backend's language count, and each section
		// needs a line of text under it.
		"wrong-lang-en": {"en", researchBodyPT, []string{"## Method", "## Findings", "## Gaps"}},
		"wrong-lang-pt": {"", researchBodyEN, []string{"## Método", "## Achados", "## Lacunas"}},
		"empty-gaps-pt": {"", "## Método\n\nx\n\n## Achados\n\ny\n\n## Lacunas\n\n", []string{"## Lacunas"}},
		"comment-only":  {"en", "## Method\n\nx\n\n## Findings\n\n<!-- fill -->\n\n## Gaps\n\nnone\n", []string{"## Findings"}},
		"none-is-text":  {"en", "## Method\nx\n## Findings\ny\n## Gaps\nnone\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, origin := newFeatureBackend(t)
			if tc.lang != "" {
				if err := store.SaveProject(repoDir, store.Project{Name: "Demo", DocsLanguage: tc.lang}); err != nil {
					t.Fatal(err)
				}
			}
			before := originCommits(t, origin)
			_, _, err := CreateResearch(repoDir, projDir, researchIn("Why?", tc.body))
			if tc.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, ErrResearchBody) {
				t.Fatalf("err = %v, want ErrResearchBody", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error lacks %q: %v", w, err)
				}
			}
			if originCommits(t, origin) != before {
				t.Error("a refused research committed")
			}
			if id, _ := store.NextID(repoDir, "Q"); id != "Q-0001" {
				t.Errorf("NextID = %s, a refusal spent an id", id)
			}
		})
	}
}

func TestCreateResearchRefusesEmptyTitle(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	if _, _, err := CreateResearch(repoDir, projDir, researchIn("  ", researchBodyPT)); err == nil {
		t.Fatal("empty question accepted")
	}
}

func mkRef(t *testing.T, repoDir, projDir, url string) store.Reference {
	t.Helper()
	r, err := CreateExternalReference(repoDir, projDir, "Fonte "+url, url, "c", nil, nil, nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// F-0548 crit. 3: sources are linked in the same commit; a missing or retired
// source refuses the whole creation.
func TestCreateResearchSources(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	a, b := mkRef(t, repoDir, projDir, "http://a"), mkRef(t, repoDir, projDir, "http://b")
	before := originCommits(t, origin)
	in := researchIn("Q?", researchBodyPT)
	in.Sources = []string{a.ID, b.ID, strings.ToLower(a.ID)}
	r, _, err := CreateResearch(repoDir, projDir, in)
	if err != nil {
		t.Fatal(err)
	}
	if n := originCommits(t, origin) - before; n != 1 {
		t.Fatalf("commits = %d, want 1", n)
	}
	for _, id := range []string{a.ID, b.ID} {
		got, _ := store.LoadReference(repoDir, id)
		if !slices.Equal(got.Informs, []string{r.ID}) {
			t.Errorf("%s informs = %v", id, got.Informs)
		}
		if p := createdPayload(t, repoDir, id, "reference.linked"); p["informs"] != r.ID {
			t.Errorf("%s reference.linked payload = %v", id, p)
		}
	}
	if srcs, _ := ReferencesInforming(repoDir, r.ID); len(srcs) != 2 {
		t.Errorf("ReferencesInforming = %d, want 2", len(srcs))
	}

	if _, err := RetireReference(repoDir, projDir, b.ID, "old"); err != nil {
		t.Fatal(err)
	}
	for name, srcs := range map[string][]string{"missing": {a.ID, "R-9999"}, "retired": {a.ID, b.ID}, "not-a-ref": {"F-0001"}} {
		before := originCommits(t, origin)
		in := researchIn("Another?", researchBodyPT)
		in.Sources = srcs
		if _, _, err := CreateResearch(repoDir, projDir, in); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if originCommits(t, origin) != before {
			t.Errorf("%s: committed", name)
		}
		if id, _ := store.NextID(repoDir, "Q"); id != "Q-0002" {
			t.Errorf("%s: NextID = %s, an id was spent", name, id)
		}
	}
}

// F-0548 crit. 4: --follows records the link on the new research and leaves
// the earlier one byte for byte; a missing target or a bad relation refuses.
func TestCreateResearchFollows(t *testing.T) {
	repoDir, projDir, origin := newFeatureBackend(t)
	first, _, err := CreateResearch(repoDir, projDir, researchIn("Primeira?", researchBodyPT))
	if err != nil {
		t.Fatal(err)
	}
	entity := filepath.Join(repoDir, "entities", "research", first.ID+".json")
	doc := ResearchDocPath(repoDir, first.ID)
	e0, _ := os.ReadFile(entity)
	d0, _ := os.ReadFile(doc)

	follows, err := ParseResearchFollows([]string{"q-0001:contradicts"})
	if err != nil {
		t.Fatal(err)
	}
	in := researchIn("Segunda?", researchBodyPT)
	in.Follows = follows
	second, _, err := CreateResearch(repoDir, projDir, in)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := store.LoadResearch(repoDir, second.ID)
	if len(got.Follows) != 1 || got.Follows[0] != (store.ResearchLink{ID: "Q-0001", Relation: "contradicts"}) {
		t.Fatalf("follows = %+v", got.Follows)
	}
	e1, _ := os.ReadFile(entity)
	d1, _ := os.ReadFile(doc)
	if string(e0) != string(e1) || string(d0) != string(d1) {
		t.Error("the earlier research changed")
	}

	for _, bad := range []string{"Q-0001", "Q-0001:agrees", ":confirms", "F-0001:confirms", "Q-0001:confirms:x"} {
		if _, err := ParseResearchFollows([]string{bad}); !errors.Is(err, ErrResearchFollow) {
			t.Errorf("ParseResearchFollows(%q) = %v, want ErrResearchFollow", bad, err)
		}
	}
	before := originCommits(t, origin)
	in = researchIn("Terceira?", researchBodyPT)
	in.Follows = []store.ResearchLink{{ID: "Q-0099", Relation: "confirms"}}
	if _, _, err := CreateResearch(repoDir, projDir, in); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing target err = %v, want ErrNotFound", err)
	}
	if originCommits(t, origin) != before {
		t.Error("a refused follow committed")
	}
	if id, _ := store.NextID(repoDir, "Q"); id != "Q-0003" {
		t.Errorf("NextID = %s, an id was spent", id)
	}
}

// F-0548 crit. 5: informs takes the note's targets (not Q-), tags follow the
// note's rules.
func TestCreateResearchInformsAndTags(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	f, _ := CreateFeature(repoDir, projDir, "Uma feature", "", "", nil, nil)
	in := researchIn("Q?", researchBodyPT)
	in.Informs = []string{f.ID, "f-0001"}
	in.Facets = []string{"process"}
	in.Components = []string{"Research"}
	r, _, err := CreateResearch(repoDir, projDir, in)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Informs, []string{f.ID}) || !slices.Equal(r.Facets, []string{"process"}) || !slices.Equal(r.Components, []string{"research"}) {
		t.Fatalf("research = %+v", r)
	}
	for _, tc := range []struct {
		name string
		mod  func(*ResearchInput)
	}{
		{"missing feature", func(i *ResearchInput) { i.Informs = []string{"F-0999"} }},
		{"research target", func(i *ResearchInput) { i.Informs = []string{r.ID} }},
		{"unknown prefix", func(i *ResearchInput) { i.Informs = []string{"ZZ-0001"} }},
		{"unknown facet", func(i *ResearchInput) { i.Facets = []string{"nope"} }},
	} {
		in := researchIn("Outra?", researchBodyPT)
		tc.mod(&in)
		if _, _, err := CreateResearch(repoDir, projDir, in); err == nil {
			t.Errorf("%s: accepted", tc.name)
		}
		if id, _ := store.NextID(repoDir, "Q"); id != "Q-0002" {
			t.Errorf("%s: NextID = %s, an id was spent", tc.name, id)
		}
	}
}

// F-0548 crit. 3, 4: a malformed id never reaches a store path, whichever door
// it comes through (--follows, --sources, a reference's informs).
func TestResearchRefusesMalformedIDs(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	for _, bad := range []string{"Q-../x:confirms", "Q-0001/../../x:confirms", "Q-:confirms"} {
		if _, err := ParseResearchFollows([]string{bad}); !errors.Is(err, ErrResearchFollow) {
			t.Errorf("ParseResearchFollows(%q) = %v", bad, err)
		}
	}
	in := researchIn("Q?", researchBodyPT)
	in.Sources = []string{"R-../x"}
	if _, _, err := CreateResearch(repoDir, projDir, in); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("--sources R-../x: %v, want a malformed-id refusal", err)
	}
	if _, err := CreateExternalReference(repoDir, projDir, "F", "http://a", "c", []string{"Q-../x"}, nil, nil, false, false); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Errorf("informs Q-../x: %v, want a malformed-id refusal", err)
	}
	if id, _ := store.NextID(repoDir, "Q"); id != "Q-0001" {
		t.Errorf("NextID = %s", id)
	}
}

// A component first used by a research is part of the vocabulary (F-0548).
func TestComponentUsageCountsResearch(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	in := researchIn("Q?", researchBodyPT)
	in.Components = []string{"sdd"}
	if _, _, err := CreateResearch(repoDir, projDir, in); err != nil {
		t.Fatal(err)
	}
	use, err := ComponentUsage(repoDir)
	if err != nil || use["sdd"]["research"] != 1 {
		t.Fatalf("usage = %v, %v", use, err)
	}
}

// F-0548 crit. 8: a similar earlier question is reported, never refused; a
// research that follows it is not warned about it.
func TestCreateResearchWarnsOnSimilarQuestion(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	first, _, err := CreateResearch(repoDir, projDir, researchIn("Quais as dores de quem usa spec-driven development?", researchBodyPT))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := CreateResearch(repoDir, projDir, researchIn("Redis cluster failover timing", researchBodyPT)); err != nil {
		t.Fatal(err)
	}
	second, similar, err := CreateResearch(repoDir, projDir, researchIn("Quais são as dores de quem usa spec-driven development", researchBodyPT))
	if err != nil || second.ID != "Q-0003" {
		t.Fatalf("a similar question must still record: %+v, %v", second, err)
	}
	if len(similar) != 1 || similar[0].ID != first.ID || similar[0].Title != first.Title {
		t.Fatalf("similar = %+v, want only %s", similar, first.ID)
	}
	in := researchIn("Quais as dores de quem usa spec-driven development hoje?", researchBodyPT)
	in.Follows = []store.ResearchLink{{ID: first.ID, Relation: "complements"}}
	_, similar, err = CreateResearch(repoDir, projDir, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range similar {
		if m.ID == first.ID {
			t.Errorf("warned about %s, which the new research follows", first.ID)
		}
	}
}

// F-0635 crit. 3: a research may inform an existing work — the investigation
// it concludes —; a missing one is refused by its id, and no other kind
// (note, reference) accepts a work.
func TestCreateResearchInformsAWork(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	w, err := StartWork(repoDir, projDir, "Investigar falta de memória", nil, "", false, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	in := researchIn("Por que falta memória?", researchBodyPT)
	in.Informs = []string{strings.ToLower(w.ID)}
	r, _, err := CreateResearch(repoDir, projDir, in)
	if err != nil {
		t.Fatalf("research --informs %s: %v", w.ID, err)
	}
	if !slices.Equal(r.Informs, []string{w.ID}) {
		t.Fatalf("informs = %v, want [%s]", r.Informs, w.ID)
	}
	got, err := ResearchInforming(repoDir, w.ID)
	if err != nil || len(got) != 1 || got[0].ID != r.ID {
		t.Fatalf("ResearchInforming(%s) = %+v, %v", w.ID, got, err)
	}

	in = researchIn("Outra pergunta?", researchBodyPT)
	in.Informs = []string{"W-0099"}
	if _, _, err := CreateResearch(repoDir, projDir, in); err == nil || !strings.Contains(err.Error(), "W-0099") || !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing work: err = %v, want a not-found naming W-0099", err)
	}
	// Refused for the prefix itself, not for some other reason.
	const prefixRefusal = "must be a feature (F-/E-/T-/B-), decision (D-), runbook (RB-), note (N-) or idea (I-)"
	if _, err := CreateNote(repoDir, projDir, "Nota sobre a investigação", "corpo", []string{w.ID}, nil, nil, nil, "", nil, false, false); err == nil || !strings.Contains(err.Error(), prefixRefusal) {
		t.Errorf("note --informs W-: err = %v, want the prefix refusal", err)
	}
	if _, err := CreateExternalReference(repoDir, projDir, "Fonte", "https://example.com/a", "", []string{w.ID}, nil, nil, false, true); err == nil || !strings.Contains(err.Error(), prefixRefusal) {
		t.Errorf("reference --informs W-: err = %v, want the prefix refusal", err)
	}
}

// F-0670 crit. 1, 9: a research made by an agent in a Claude Code session
// stamps provider, model, effort, source and session on research.created, and
// none of it reaches the body.
func TestCreateResearchStampsAuthor(t *testing.T) {
	root := authorEnv(t)
	t.Setenv("CERNE_ACTOR", "agent")
	t.Setenv("CERNE_SESSION", "s1")
	writeClaudeTranscriptEffort(t, root, "s1", "claude-opus-5-5", "high")
	os.Args = []string{"cerne", "push"}
	repoDir, projDir, _ := newFeatureBackend(t)
	r, _, err := CreateResearch(repoDir, projDir, researchIn("Quem fez?", researchBodyPT))
	if err != nil {
		t.Fatal(err)
	}
	p := newestEvent(t, repoDir).Payload
	want := map[string]string{"provider": "anthropic", "model": "claude-opus-5-5", "effort": "high", "source": "transcript", "session": "s1"}
	for k, v := range want {
		if p[k] != v {
			t.Errorf("research.created %s = %q, want %q (payload %v)", k, p[k], v, p)
		}
	}
	doc, _ := os.ReadFile(filepath.Join(repoDir, "content", "research", r.ID+".md"))
	if strings.Contains(string(doc), "s1") || strings.Contains(string(doc), "high") || strings.Contains(string(doc), "claude-opus") {
		t.Fatalf("body carries author data: %q", doc)
	}
	if ws, err := EntityWrites(repoDir, r.ID); err != nil || len(ws) != 1 || ws[0].Who() != "anthropic/claude-opus-5-5 (effort high)" {
		t.Fatalf("writes = %+v (%v)", ws, err)
	}
}

// F-0670 crit. 5: a research whose created event has no source (made before
// the stamp) has no writes: no author is invented.
func TestResearchBeforeTheStampHasNoWrites(t *testing.T) {
	authorEnv(t)
	repoDir, _, _ := newFeatureBackend(t)
	if err := store.AppendEvent(repoDir, domain.NewEvent("Q-0099", "research.created", map[string]string{"title": "x"}, "agent:m")); err != nil {
		t.Fatal(err)
	}
	if ws, err := EntityWrites(repoDir, "Q-0099"); err != nil || ws == nil || len(ws) != 0 {
		t.Fatalf("writes = %#v (%v), want empty non-nil", ws, err)
	}
}

// F-0670 crit. 8: retag swaps the tags with RetagNote's rule — a component
// close to an existing one is refused without force — records
// research.retagged, and changes nothing else.
func TestRetagResearch(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	f, _ := CreateFeature(repoDir, projDir, "Uma feature", "", "", nil, nil)
	in := researchIn("Base?", researchBodyPT)
	in.Informs, in.Components = []string{f.ID}, []string{"research"}
	base, _, err := CreateResearch(repoDir, projDir, in)
	if err != nil {
		t.Fatal(err)
	}
	in = researchIn("Depois?", researchBodyPT)
	in.Follows = []store.ResearchLink{{ID: base.ID, Relation: "confirms"}}
	in.Informs = []string{f.ID}
	q, _, err := CreateResearch(repoDir, projDir, in)
	if err != nil {
		t.Fatal(err)
	}
	docBefore, _ := os.ReadFile(ResearchDocPath(repoDir, q.ID))

	got, err := RetagResearch(repoDir, projDir, q.ID, []string{"process"}, []string{"sdd"}, true, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Facets, []string{"process"}) || !slices.Equal(got.Components, []string{"sdd"}) {
		t.Fatalf("tags = %v / %v", got.Facets, got.Components)
	}
	ev := newestEvent(t, repoDir)
	if ev.Type != "research.retagged" || ev.EntityID != q.ID || ev.Payload["components"] != "sdd" || ev.Payload["facets"] != "process" {
		t.Fatalf("event = %s %v", ev.Type, ev.Payload)
	}
	again, _ := store.LoadResearch(repoDir, q.ID)
	if again.Title != q.Title || !slices.Equal(again.Follows, q.Follows) || !slices.Equal(again.Informs, q.Informs) || !again.CreatedAt.Equal(q.CreatedAt) {
		t.Fatalf("retag changed more than the tags: %+v vs %+v", again, q)
	}
	if docAfter, _ := os.ReadFile(ResearchDocPath(repoDir, q.ID)); string(docAfter) != string(docBefore) {
		t.Fatal("the body changed")
	}
	// The document carries only cerne_id as frontmatter, so there are no tags
	// in it to keep in sync (unlike a note's, which RetagNote leaves alone too).
	if strings.Contains(string(docBefore), "components") || strings.Contains(string(docBefore), "facets") {
		t.Fatalf("a research body carries tags: %q", docBefore)
	}
	// A facet only: the components stay.
	if got, err = RetagResearch(repoDir, projDir, q.ID, []string{"code"}, nil, true, false, false); err != nil || !slices.Equal(got.Components, []string{"sdd"}) {
		t.Fatalf("facet-only retag = %+v (%v)", got, err)
	}
	// Near an existing component: refused, then forced.
	var near *NearComponentError
	if _, err := RetagResearch(repoDir, projDir, q.ID, nil, []string{"sdds"}, false, true, false); !errors.As(err, &near) {
		t.Fatalf("near component err = %v, want *NearComponentError", err)
	}
	if got, err = RetagResearch(repoDir, projDir, q.ID, nil, []string{"sdds"}, false, true, true); err != nil || !slices.Equal(got.Components, []string{"sdds"}) {
		t.Fatalf("forced retag = %+v (%v)", got, err)
	}
	if _, err := RetagResearch(repoDir, projDir, "Q-0999", nil, nil, true, true, false); err == nil {
		t.Fatal("a missing research was retagged")
	}
}
