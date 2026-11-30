package app

import (
	"errors"
	"io/fs"
	"os"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// ApproveWarnings lists what `feature approve --check` shows about feature
// id's spec without blocking the approve: the advisory spec-cli-literal-pt
// findings, as "rule: detail" lines, only when the project at projDir declares
// lint.cli_output_language = "en" (F-0353), and an epic's criteria that cite no
// child (F-0534). They are findings, not impediments — ApproveReadiness stays the list of what stops the approve.
func ApproveWarnings(repoDir, projDir, id string) ([]string, error) {
	spec, err := os.ReadFile(FeatureDocPath(repoDir, id, "spec.md"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return nil, err
	}
	var out []string
	if project.CLIOutputLanguage(projDir) == "en" {
		for _, f := range lint.SpecCLILiteralPT(id, f.State == domain.StateApproved, spec) {
			out = append(out, f.Rule+": "+f.Detail)
		}
	}
	return append(out, epicCriterionWarnings(repoDir, f, spec)...), nil
}
