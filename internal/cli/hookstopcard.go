package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// cardCloseout is the closeout of a card in development (F-0771): silent when
// its result is in order, else it names what is missing, once per session and
// card. A read that fails leaves the generic reminder (N-0021).
func cardCloseout(cacheDir, repoDir, projDir, id string, in hookInput) (string, func()) {
	// A subagent running in the background owns the card for now: stay
	// silent without a marker, so the reminder comes the turn it finishes.
	// A transcript that cannot be read does not silence it (F-0651, N-0021).
	if in.TranscriptPath != "" {
		if pending, err := cost.BackgroundAgentsPending(in.TranscriptPath); err == nil && pending {
			return "", nil
		}
	}
	_, missing, err := cardMissing(repoDir, projDir, id, in.SessionID)
	if err != nil {
		return rationed(cacheDir, in.SessionID, id, id, genericCardReminder(id))
	}
	if len(missing) == 0 {
		return "", nil
	}
	return rationed(cacheDir, in.SessionID, id, id, cardReminder(id, missing))
}

// cardKind names the card in the reminder; a bug has no plan.md (F-0651).
func cardKind(id string) string {
	if strings.HasPrefix(id, "B-") {
		return "bug"
	}
	return "feature"
}

// genericCardReminder is the reminder when what is missing cannot be read.
func genericCardReminder(id string) string {
	todo := "reflect finished tasks in plan.md, accumulate evidence in result.md,"
	if cardKind(id) == "bug" {
		todo = "accumulate the regression test's evidence in result.md"
	}
	return fmt.Sprintf("cerne: %s %s is in development as this turn ends. Before stopping, %s and `cerne sync` — the board should show real progress, not the last session's snapshot.", cardKind(id), id, todo)
}

func cardReminder(id string, missing []string) string {
	return fmt.Sprintf("cerne: %s %s is in development as this turn ends. Before stopping, this is still pending:\n- %s\nThe board should show real progress, not the last session's snapshot.", cardKind(id), id, strings.Join(missing, "\n- "))
}

// cardMissing is when session sess last sent card id's result and what the
// card still misses, from local files only: the send, the document checks and
// the edits not sent.
func cardMissing(repoDir, projDir, id, sess string) (sent time.Time, missing []string, err error) {
	sent, problems, err := app.ResultStatus(repoDir, projDir, id, sess)
	if err != nil {
		return sent, nil, err
	}
	if sent.IsZero() {
		todo := "reflect finished tasks in plan.md, accumulate the evidence in it"
		if cardKind(id) == "bug" {
			todo = "accumulate the regression test's evidence in it"
		}
		missing = append(missing, "result.md was not sent by this session: "+todo+" and run `cerne sync`")
	}
	missing = append(missing, problems...)
	unsent, err := unsentCardDocs(projDir, id)
	for _, p := range unsent {
		missing = append(missing, p+" is edited and not sent: run `cerne sync`")
	}
	return sent, missing, err
}

// unsentCardDocs lists the documents of card id's .docs/ folder that differ
// from what the manifest holds.
func unsentCardDocs(projDir, id string) ([]string, error) {
	manifest, err := project.LoadManifest(projDir)
	if err != nil {
		return nil, err
	}
	docsDir := filepath.Join(projDir, ".docs")
	blocks, err := store.LoadErrataBlocks(docsDir)
	if err != nil {
		return nil, err
	}
	const features = "current/features"
	dirs, err := os.ReadDir(filepath.Join(docsDir, features))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var unsent []string
	for _, d := range dirs {
		if d.Name() != id && !strings.HasPrefix(d.Name(), id+"-") {
			continue
		}
		files, err := os.ReadDir(filepath.Join(docsDir, features, d.Name()))
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			// B-0042: a hidden entry is an editor's, never a document.
			if f.IsDir() || strings.HasPrefix(f.Name(), ".") || !strings.HasSuffix(f.Name(), ".md") {
				continue
			}
			body, err := os.ReadFile(filepath.Join(docsDir, features, d.Name(), f.Name()))
			if err != nil {
				return nil, err
			}
			rel := features + "/" + d.Name() + "/" + f.Name()
			if _, _, _, unchanged := sentForm(blocks, manifest, rel, body); !unchanged {
				unsent = append(unsent, ".docs/"+rel)
			}
		}
	}
	return unsent, nil
}
