package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/dupmatch"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrResearchBody is the sentinel for a research body that is empty, only the
// template, or lacks one of the three sections.
var ErrResearchBody = errors.New("research body incomplete")

// ResearchInput is what CreateResearch records.
type ResearchInput struct {
	Title string // the question
	Body  string // markdown with the three sections

	Sources    []string             // R- ids whose informs gain this research
	Follows    []store.ResearchLink // earlier research this one complements, confirms or contradicts
	Informs    []string             // what the research informs, as a note's --informs
	Facets     []string
	Components []string
}

// ErrResearchFollow is the sentinel for a malformed --follows value.
var ErrResearchFollow = errors.New("invalid --follows")

// entityIDRe is the shape of a research or reference id; anything else never
// reaches a store path.
var entityIDRe = regexp.MustCompile(`^[A-Z]+-\d{4,}$`)

var researchRelations = []string{"complements", "confirms", "contradicts"}

// ParseResearchFollows parses "Q-NNNN:<relation>" values (relation one of
// complements, confirms, contradicts); a target given twice is refused.
func ParseResearchFollows(specs []string) ([]store.ResearchLink, error) {
	var out []store.ResearchLink
	for _, spec := range specs {
		id, rel, ok := strings.Cut(spec, ":")
		id, rel = domain.CanonicalID(id), strings.ToLower(strings.TrimSpace(rel))
		if !ok || !strings.HasPrefix(id, "Q-") || !entityIDRe.MatchString(id) || !slices.Contains(researchRelations, rel) {
			return nil, fmt.Errorf("%w: %q must be Q-NNNN:<%s>", ErrResearchFollow, spec, strings.Join(researchRelations, "|"))
		}
		if slices.ContainsFunc(out, func(l store.ResearchLink) bool { return l.ID == id }) {
			return nil, fmt.Errorf("%w: %s given twice", ErrResearchFollow, id)
		}
		out = append(out, store.ResearchLink{ID: id, Relation: rel})
	}
	return out, nil
}

// researchSources loads the current references named by ids, canonical and
// deduped; a missing or retired one refuses.
func researchSources(repoDir string, ids []string) ([]store.Reference, error) {
	var out []store.Reference
	seen := map[string]bool{}
	for _, raw := range ids {
		id := domain.CanonicalID(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if !strings.HasPrefix(id, "R-") || !entityIDRe.MatchString(id) {
			return nil, fmt.Errorf("--sources: %q is not a reference id (R-NNNN)", id)
		}
		r, err := store.LoadReference(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("--sources: reference %s not found in backend: %w", id, store.ErrNotFound)
		} else if err != nil {
			return nil, err
		}
		if r.State != domain.ReferenceCurrent {
			return nil, fmt.Errorf("--sources: reference %s is not current (it is %s)", id, r.State)
		}
		out = append(out, r)
	}
	return out, nil
}

// validateResearchInforms is validateInforms for a research, which may also
// point at an existing work (W-): the investigation it concludes (F-0635). No
// other kind accepts a work.
func validateResearchInforms(repoDir string, informs []string) ([]string, error) {
	var out []string
	for _, raw := range informs {
		ids := []string{domain.CanonicalID(raw)}
		if id := ids[0]; !strings.HasPrefix(id, "W-") {
			var err error
			if ids, err = validateInforms(repoDir, []string{raw}); err != nil {
				return nil, err
			}
		} else if !entityIDRe.MatchString(id) {
			return nil, fmt.Errorf("--informs: %q is not a work id (W-NNNN)", id)
		} else if _, err := store.LoadWork(repoDir, id); errors.Is(err, store.ErrNotFound) {
			return nil, fmt.Errorf("--informs: work %s not found in backend: %w", id, store.ErrNotFound)
		} else if err != nil {
			return nil, err
		}
		for _, id := range ids {
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
	}
	return out, nil
}

// ResearchInforming returns the research whose informs name entityID, in id
// order: the conclusions recorded for a work (F-0635).
func ResearchInforming(repoDir, entityID string) ([]store.Research, error) {
	all, err := store.LoadAllResearch(repoDir)
	if err != nil {
		return nil, err
	}
	var out []store.Research
	for _, r := range all {
		if slices.Contains(r.Informs, entityID) {
			out = append(out, r)
		}
	}
	return out, nil
}

// NewestInforming picks from all the research that informs entityID, newest
// first (F-0718): the caller loads once and asks for as many ids as it needs.
func NewestInforming(all []store.Research, entityID string) []store.Research {
	var out []store.Research
	for _, r := range all {
		if slices.Contains(r.Informs, entityID) {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b store.Research) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return out
}

// ResearchDocPath is where a research's markdown lives in the backend.
func ResearchDocPath(repoDir, id string) string {
	return filepath.Join(repoDir, "content", "research", id+".md")
}

// researchModel is the three-section template shown when a body is refused,
// headings in the documents' language.
func researchModel(l doclang.Lang) string {
	s := doclang.Sections(doclang.Research, l)
	return "## " + s[0] + "\n<how it was searched: queries, sources, order; if it tested something, the strategy you tested>\n\n" +
		"## " + s[1] + "\n<what it found, with the sources>\n\n" +
		"## " + s[2] + "\n<what was searched and not found, and the strategies you did not test that could change the result; \"none\" is valid>"
}

// hasSectionsWithText reports whether every one of names is a level-2 heading
// of body (in the backend's language only, case and edge spaces aside) with at
// least one line of text under it: a comment or a code fence marker is not
// text, a "none" line is.
func hasSectionsWithText(body string, names []string) bool {
	text := map[string]bool{}
	cur := ""
	fenced := false
	for _, line := range strings.Split(string(doccheck.StripHTMLComments([]byte(body))), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			if cur != "" {
				text[cur] = true
			}
			continue
		}
		if h, ok := strings.CutPrefix(t, "## "); ok && !fenced {
			cur = strings.ToLower(strings.TrimSpace(h))
			continue
		}
		if cur != "" && t != "" {
			text[cur] = true
		}
	}
	for _, n := range names {
		if !text[strings.ToLower(n)] {
			return false
		}
	}
	return true
}

// checkResearchBody refuses a body that is empty, only the template, or
// without one of the three sections. It runs before any write.
func checkResearchBody(repoDir, body string) error {
	l := store.DocsLanguage(repoDir)
	if !hasSectionsWithText(body, doclang.Sections(doclang.Research, l)) {
		return fmt.Errorf("%w: a research needs real content under its three sections; use:\n\n%s", ErrResearchBody, researchModel(l))
	}
	return nil
}

// CreateResearch records a research in the backend clone at repoDir: the
// entity, the document and the research.created event in one commit. The body
// is checked before the id mint, so a refusal spends no id (F-0548).
func CreateResearch(repoDir, projDir string, in ResearchInput) (store.Research, []SimilarMatch, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return store.Research{}, nil, fmt.Errorf("the research question cannot be empty")
	}
	if err := checkResearchBody(repoDir, in.Body); err != nil {
		return store.Research{}, nil, err
	}
	normFacets, err := domain.NormalizeFacets(in.Facets)
	if err != nil {
		return store.Research{}, nil, err
	}
	normComponents := domain.NormalizeComponents(in.Components)
	by := docAuthor(projDir) // outside the backend lock (F-0621, F-0670)
	var r store.Research
	var similar []SimilarMatch
	err = MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		similar = nil // the mutation may run again
		// Everything that can refuse runs before the id mint and any write.
		cleaned, err := validateResearchInforms(repoDir, in.Informs)
		if err != nil {
			return "", err
		}
		sources, err := researchSources(repoDir, in.Sources)
		if err != nil {
			return "", err
		}
		for _, l := range in.Follows {
			if _, err := store.LoadResearch(repoDir, l.ID); errors.Is(err, store.ErrNotFound) {
				return "", fmt.Errorf("--follows: research %s not found in backend: %w", l.ID, store.ErrNotFound)
			} else if err != nil {
				return "", err
			}
		}
		if err := checkComponents(repoDir, normComponents, false); err != nil {
			return "", err
		}
		// Re-doing a research is legitimate, so a similar question only warns
		// (and not about the ones this research follows).
		earlier, err := store.LoadAllResearch(repoDir)
		if err != nil {
			return "", err
		}
		for _, e := range earlier {
			followed := slices.ContainsFunc(in.Follows, func(l store.ResearchLink) bool { return l.ID == e.ID })
			if !followed && dupmatch.SimilarTitles(title, e.Title) {
				similar = append(similar, SimilarMatch{ID: e.ID, Title: e.Title})
			}
		}
		id, err := store.NextID(repoDir, "Q")
		if err != nil {
			return "", err
		}
		r = store.Research{
			ID: id, Title: title, Follows: in.Follows, Informs: cleaned,
			Facets: normFacets, Components: normComponents,
			CreatedAt: time.Now().UTC(), CreatedBy: EventActor(),
		}
		if err := store.SaveResearch(repoDir, r); err != nil {
			return "", err
		}
		for _, src := range sources {
			src.Informs = append(src.Informs, id)
			src.UpdatedAt = r.CreatedAt
			if err := store.SaveReference(repoDir, src); err != nil {
				return "", err
			}
			if err := appendLinkEvents(repoDir, "reference", src.ID, []string{id}, nil, ""); err != nil {
				return "", err
			}
		}
		path := ResearchDocPath(repoDir, id)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		doc := "---\ncerne_id: " + id + "\n---\n\n" + strings.TrimSpace(in.Body) + "\n"
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "research.created", withAuthor(map[string]string{"title": title}, by), EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: create %s (%s)", id, title), nil
	})
	if err != nil {
		return store.Research{}, nil, err
	}
	return r, similar, nil
}

// RetagResearch replaces the facets and/or components of research id (F-0670),
// with RetagNote's rule: an unknown facet or a component close to an existing
// one is refused (unless force) before any write. It changes nothing else and
// appends research.retagged.
func RetagResearch(repoDir, projDir, id string, facets, components []string, setFacets, setComponents, force bool) (store.Research, error) {
	var r store.Research
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		var err error
		r, err = store.LoadResearch(repoDir, id)
		if errors.Is(err, store.ErrNotFound) {
			return "", fmt.Errorf("research %s not found in backend", id)
		}
		if err != nil {
			return "", err
		}
		if setFacets {
			if r.Facets, err = domain.NormalizeFacets(facets); err != nil {
				return "", err
			}
		}
		if setComponents {
			r.Components = domain.NormalizeComponents(components)
			if err := checkComponents(repoDir, r.Components, force); err != nil {
				return "", err
			}
		}
		if err := store.SaveResearch(repoDir, r); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "research.retagged", map[string]string{
			"facets":     strings.Join(r.Facets, ","),
			"components": strings.Join(r.Components, ","),
		}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: retag %s", id), nil
	})
	if err != nil {
		return store.Research{}, err
	}
	return r, nil
}
