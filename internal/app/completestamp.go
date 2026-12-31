package app

import (
	"os"

	"github.com/henriquesakata/cerne/internal/store"
)

// CostStamp is the cost a complete writes in the result, in the commit of its
// transition (F-0805). The caller read it before the lock.
type CostStamp struct {
	// Apply returns the result with the cost in it.
	Apply  func(result string) (string, error)
	Reason string // of the edit, on its event
	// Changed and Err are what the write of the last run did: Err is why the
	// stamp was left out, the transition standing alone.
	Changed bool
	Err     error
	by      DocAuthor
}

// NewCostStamp reads who is writing before any lock is taken.
func NewCostStamp(projDir, reason string, apply func(string) (string, error)) *CostStamp {
	return &CostStamp{Apply: apply, Reason: reason, by: docAuthor(projDir)}
}

// after is mutate followed by the stamp, in the same critical section; a nil s
// leaves mutate as it is.
func (s *CostStamp) after(repoDir, projDir, id string, mutate func() (string, error)) func() (string, error) {
	if s == nil {
		return mutate
	}
	return func() (string, error) {
		s.Changed, s.Err = false, nil
		msg, err := mutate()
		if err != nil || msg == "" {
			return msg, err
		}
		return msg, s.write(repoDir, projDir, id)
	}
}

// write stamps the result of id in the clone. What stops the stamp goes to
// s.Err with the result as it was; only the event of a written one can fail the
// transition.
func (s *CostStamp) write(repoDir, projDir, id string) error {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return err
	}
	path := FeatureDocPath(repoDir, id, "result.md")
	stored, err := os.ReadFile(path)
	if err != nil {
		s.Err = err
		return nil
	}
	content, err := s.stamped(id, string(stored))
	if err != nil {
		s.Err = err
		return nil
	}
	if content == string(stored) {
		return nil
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	if err := CheckResultRecord(repoDir, f, projectGates(projDir)); err != nil {
		s.Err = err
		return os.WriteFile(path, stored, 0o644)
	}
	s.Changed = true
	return s.by.recordDocEdited(repoDir, id, "result", f.State, map[string]string{"reason": s.Reason})
}

func (s *CostStamp) stamped(id, stored string) (string, error) {
	body, err := s.Apply(stored)
	if err != nil {
		return "", err
	}
	return stampedDoc(id, "result", body, false)
}
