package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
)

// errBadDraftBase refuses a --base flag or a cerne_base line that is no
// version (F-0714).
var errBadDraftBase = errors.New("not a version of a document")

const baseHelp = "the version the draft started from (default: its cerne_base line, or the .docs/ copy's); naming the current one replaces its text on purpose"

// draftBase is the version a draft names: the --base flag, else its
// cerne_base line. It is checked before the project is opened.
func draftBase(cmd *cobra.Command, flag, body string) (*app.DraftBase, error) {
	value, from, declared := flag, "--base", cmd.Flags().Changed("base")
	if !declared {
		var named bool
		if value, named = app.DraftBaseLine(body); !named {
			return &app.DraftBase{}, nil
		}
		from = "the cerne_base line of the draft"
	}
	value = strings.ToLower(value)
	if len(value) < 12 || strings.Trim(value, "0123456789abcdef") != "" {
		return nil, fmt.Errorf("%w: %s is %q, which needs at least 12 hexadecimal characters", errBadDraftBase, from, value)
	}
	return &app.DraftBase{Hash: value, Declared: declared}, nil
}

// fromDocs gives a draft that names no version the hash .docs/ received, when
// file is a document there. Under OKF that copy never hashes like the backend
// file, as for 'cerne push'.
func fromDocs(from *app.DraftBase, projDir, file string) {
	if from.Hash != "" || file == "" {
		return
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return
	}
	rel, err := filepath.Rel(filepath.Join(projDir, ".docs"), abs)
	if err != nil {
		return
	}
	manifest, err := project.LoadManifest(projDir)
	if _, okf := manifest["index.md"]; err == nil && !okf {
		from.Hash = manifest[filepath.ToSlash(rel)]
	}
}

// printDraftWarning prints the line a write that could not tell whose text it
// replaced leaves.
func printDraftWarning(w io.Writer, from *app.DraftBase) {
	if from.Warning != "" {
		fmt.Fprintln(w, from.Warning)
	}
}
