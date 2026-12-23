package store

import "time"

// ResearchLink is the relation a research declares to an earlier one.
type ResearchLink struct {
	ID       string `json:"id"`
	Relation string `json:"relation"` // complements | confirms | contradicts
}

// Research is the persisted form of a research record (F-0548): a dated
// account of a question, its method, findings and gaps. It has no lifecycle:
// a wrong one is answered by a later research that contradicts it. Its
// sources are the references whose informs contain its id.
type Research struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"` // the question
	Follows    []ResearchLink `json:"follows,omitempty"`
	Informs    []string       `json:"informs,omitempty"`
	Facets     []string       `json:"facets,omitempty"`
	Components []string       `json:"components,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	CreatedBy  string         `json:"created_by,omitempty"`
}

const researchSubdir = "entities/research"

// SaveResearch writes the research to entities/research/<ID>.json.
func SaveResearch(backendDir string, r Research) error {
	return saveEntity(backendDir, researchSubdir, r.ID, r)
}

// LoadResearch reads one research by id; ErrNotFound when the file is missing.
func LoadResearch(backendDir, id string) (Research, error) {
	return loadEntity[Research](backendDir, researchSubdir, id)
}

// LoadAllResearch returns all research sorted by ID ascending.
func LoadAllResearch(backendDir string) ([]Research, error) {
	return loadAllEntities[Research](backendDir, researchSubdir)
}

// LoadReadableResearch is LoadAllResearch without the files that do not read
// (F-0718): one bad record must not hide the rest.
func LoadReadableResearch(backendDir string) ([]Research, error) {
	return loadEntities[Research](backendDir, researchSubdir, true)
}
