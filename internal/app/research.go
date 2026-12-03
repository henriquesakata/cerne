package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// ErrResearchBody is the sentinel for a research body that is empty, only the
// template, or lacks one of the three sections.
var ErrResearchBody = errors.New("research body incomplete")

// ResearchInput is what CreateResearch records.
type ResearchInput struct {
	Title string // the question
	Body  string // markdown with the three sections
}

// ResearchDocPath is where a research's markdown lives in the backend.
func ResearchDocPath(repoDir, id string) string {
	return filepath.Join(repoDir, "content", "research", id+".md")
}

// researchModel is the three-section template shown when a body is refused,
// headings in the documents' language.
func researchModel(l doclang.Lang) string {
	s := doclang.Sections(doclang.Research, l)
	return "## " + s[0] + "\n<how it was searched: queries, sources, order>\n\n" +
		"## " + s[1] + "\n<what it found, with the sources>\n\n" +
		"## " + s[2] + "\n<what was searched and not found; \"none\" is valid>"
}

// checkResearchBody refuses a body that is empty, only the template, or
// without one of the three sections. It runs before any write.
func checkResearchBody(repoDir, body string) error {
	l := store.DocsLanguage(repoDir)
	missing := doccheck.MissingSections([]byte(body), doclang.Research, l)
	if strings.TrimSpace(body) == "" || !doccheck.HasRealContent([]byte(body)) || len(missing) > 0 {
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
	var r store.Research
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		id, err := store.NextID(repoDir, "Q")
		if err != nil {
			return "", err
		}
		r = store.Research{ID: id, Title: title, CreatedAt: time.Now().UTC(), CreatedBy: EventActor()}
		if err := store.SaveResearch(repoDir, r); err != nil {
			return "", err
		}
		path := ResearchDocPath(repoDir, id)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		doc := "---\ncerne_id: " + id + "\n---\n\n" + strings.TrimSpace(in.Body) + "\n"
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
			return "", err
		}
		ev := domain.NewEvent(id, "research.created", map[string]string{"title": title}, EventActor())
		if err := store.AppendEvent(repoDir, ev); err != nil {
			return "", err
		}
		return fmt.Sprintf("cerne: create %s (%s)", id, title), nil
	})
	if err != nil {
		return store.Research{}, nil, err
	}
	return r, nil, nil
}
