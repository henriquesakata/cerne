package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// bornElsewhereSubdir holds one file per session with a line per card it
// created in another project (B-0198): "<project id>\t<folder>\t<card>". Its
// own file: nothing of it reaches the session project's ledgers (F-0566).
const bornElsewhereSubdir = "born-elsewhere"

// bornCards is the cards a card verb's output names that repoDir holds created
// within this call.
func bornCards(repoDir string, resp []byte) []string {
	return createdAllInCall(cardCreatedRe, resp, func(id string) (time.Time, error) {
		f, err := store.LoadFeature(repoDir, id)
		return f.CreatedAt, err
	})
}

// bornHere marks the session as the opener of the cards the call created
// (F-0486) and returns what to tell it about them.
func bornHere(cmd *cobra.Command, in hookInput, harness, cacheDir, repoDir, projDir string) []string {
	born := bornCards(repoDir, in.ToolResponse)
	for _, c := range born {
		if err := app.RecordMark(cacheDir, in.SessionID, in.AgentID, harness, c, app.RoleOpened); err != nil {
			fmt.Fprintf(cmd.ErrOrStderr(), "warning: card opener not recorded: %v\n", err)
		}
	}
	return bornNotes(repoDir, projDir, "", born)
}

// bornElsewhere keeps, for the end of the turn, the cards the call created in
// the project at dir, and returns what to tell the session about them now
// (B-0198), when the reminder is on there and in the session's project at
// sessionDir. Any failure is silence (N-0021).
func bornElsewhere(cacheDir string, in hookInput, sessionDir, dir string) []string {
	cfg, projDir, err := project.LoadConfig(dir)
	if err != nil || copilotSessionName(in.SessionID) == "" {
		return nil
	}
	repoDir, ok := otherRepo(cfg, projDir)
	if !ok {
		return nil
	}
	born := bornCards(repoDir, in.ToolResponse)
	if len(born) == 0 {
		return nil
	}
	path := filepath.Join(cacheDir, bornElsewhereSubdir, in.SessionID)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			for _, id := range born {
				fmt.Fprintf(f, "%s\t%s\t%s\n", cfg.ProjectID, projDir, id)
			}
			_ = f.Close()
		}
	}
	if !project.CardBirthReminder(sessionDir) {
		return nil
	}
	return bornNotes(repoDir, projDir, ofProject(cfg.ProjectID, projDir), born)
}

// otherRepo is the local clone of another project; false when it cannot be
// trusted.
func otherRepo(cfg project.Config, projDir string) (string, bool) {
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return "", false
	}
	repoDir, err := guardedRepoDir(cacheDir, cfg, projDir)
	return repoDir, err == nil
}

// ofProject names where the commands about another project's card run.
func ofProject(id, dir string) string {
	return fmt.Sprintf(" in project %s (run its commands from %s)", id, dir)
}

// bornNotes (F-0634) tells a session, at once, which of the cards it just
// created were born incomplete; where names another project, "" the session's.
// A read error is silence.
func bornNotes(repoDir, projDir, where string, born []string) []string {
	if !project.CardBirthReminder(projDir) {
		return nil
	}
	lines, err := incompleteCards(repoDir, projDir, born)
	if err != nil {
		return nil
	}
	var notes []string
	for _, l := range lines {
		id, codes, _ := strings.Cut(l, " ")
		notes = append(notes, fmt.Sprintf("cerne: %s%s was born incomplete %s. A card is registered complete in the same act: write its spec now (cerne feature spec %s --file spec.md), tag it, link its capability, and run 'cerne feature approve %s --check' until only open clarifications remain — in this turn, before the next card.", id, where, codes, id, id))
	}
	return notes
}

// owedElsewhere is bornOwed for the cards the session created in other
// projects. A project that is gone, moved, unreadable or with the reminder off
// is skipped (N-0021).
func owedElsewhere(cacheDir, sess string) (parts, keys []string) {
	data, err := os.ReadFile(filepath.Join(cacheDir, bornElsewhereSubdir, sess))
	if err != nil {
		return nil, nil
	}
	type other struct{ id, dir string }
	var order []other
	cards := map[other][]string{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			continue
		}
		o := other{f[0], f[1]}
		if cards[o] == nil {
			order = append(order, o)
		}
		if !slices.Contains(cards[o], f[2]) {
			cards[o] = append(cards[o], f[2])
		}
	}
	for _, o := range order {
		// The same project at the same folder: a folder that is gone would
		// otherwise resolve to the project above it.
		cfg, dir, err := project.LoadConfig(o.dir)
		if err != nil || cfg.ProjectID != o.id || dir != o.dir || !project.CardBirthReminder(dir) {
			continue
		}
		repoDir, ok := otherRepo(cfg, dir)
		if !ok {
			continue
		}
		slices.Sort(cards[o])
		p, k, err := bornOwed(repoDir, dir, ofProject(o.id, dir), cards[o])
		if err != nil {
			continue
		}
		parts = append(parts, p...)
		for _, key := range k {
			keys = append(keys, o.id+"/"+key)
		}
	}
	return parts, keys
}
