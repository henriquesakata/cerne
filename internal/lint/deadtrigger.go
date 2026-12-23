package lint

import (
	"fmt"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// RuleDeadTrigger: an edit: trigger of an active note or caveat that matches no
// file of the project's repository (F-0727). Advisory: the file may be in
// another repository of the project, or on a branch not merged yet.
const RuleDeadTrigger = "dead-trigger"

// DeadTriggerFindings is one finding per dead edit: trigger. files are the
// repository's paths as the edit hook sees them, one ending in "/" being a
// folder whose content is unknown; this package never asks git, and with no
// files it accuses nothing.
func DeadTriggerFindings(notes []store.Note, caveats []store.Caveat, files []string) []Finding {
	if len(files) == 0 {
		return nil
	}
	// The match is the edit hook's own, so the rule and the hook never disagree.
	alive := func(trig string) bool {
		g, edit := strings.CutPrefix(trig, "edit:")
		base := strings.TrimSuffix(g, "/**") + "/"
		return !edit || slices.ContainsFunc(files, func(f string) bool {
			return domain.PathTriggerScore(trig, f) > 0 || strings.HasSuffix(f, "/") && strings.HasPrefix(base, f)
		})
	}
	var out []Finding
	add := func(id, trig, fix, how string) {
		out = append(out, Finding{Rule: RuleDeadTrigger, Entity: id, Fix: fix, Detail: fmt.Sprintf(
			"%s: trigger '%s' matches no file in this repository; it may belong to another repository or an unmerged branch of the project — %s", id, trig, how)})
	}
	for _, n := range notes {
		if n.State != domain.NoteActive {
			continue
		}
		var keep []string
		for _, t := range n.When {
			if alive(t) {
				keep = append(keep, shellQuote(t))
			}
		}
		fix := strings.Join(append(append([]string{"cerne note when", n.ID}, keep...), "'edit:<path>'"), " ")
		for _, t := range n.When {
			if !alive(t) {
				add(n.ID, t, fix, "if it is stale, replace it, with the real path in place of <path>: "+fix)
			}
		}
	}
	for _, c := range caveats {
		if c.State != domain.CaveatActive {
			continue
		}
		fix := "cerne caveat drop " + c.ID + ` --reason "dead edit: trigger, registered again"`
		for _, t := range c.When {
			if !alive(t) {
				add(c.ID, t, fix, "if it is stale: no command changes a caveat's trigger, so copy it from 'cerne caveat show "+c.ID+
					"', run "+fix+" and register it again with 'cerne caveat new' and a trigger that matches")
			}
		}
	}
	return out
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
