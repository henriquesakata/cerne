package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/henriquesakata/cerne/internal/importer"
)

const superpowersPrefix = "docs/superpowers/"

// isSuperpowersFeature reports whether c came from docs/superpowers/.
func isSuperpowersFeature(c importer.Candidate) bool {
	return c.Kind == "feature" && strings.HasPrefix(c.Source, superpowersPrefix)
}

// printSuperpowersReport lists every Superpowers topic with its state and
// origin files, what the import leaves out, and how to move the features it
// could only mark approved. It prints nothing for a tree without
// docs/superpowers/.
func printSuperpowersReport(w io.Writer, cands []importer.Candidate, left importer.LeftOut, fresh []importer.NewFiles) {
	var topics, approved []string
	for _, c := range cands {
		if !isSuperpowersFeature(c) {
			continue
		}
		topics = append(topics, fmt.Sprintf("  F? %s [%s] %s", c.Title, c.State, strings.Join(c.Alt, " + ")))
		if c.State == "approved" {
			approved = append(approved, c.Title)
		}
	}
	if len(topics) > 0 {
		fmt.Fprintln(w, "Superpowers topics (state from the spec's status line, else from the plans' checkboxes):")
		for _, l := range topics {
			fmt.Fprintln(w, l)
		}
	}
	if len(left.Older) > 0 || left.Other > 0 {
		fmt.Fprintf(w, "Superpowers left out: %d older version(s) not imported, %d other file(s) (reports and the like).\n", len(left.Older), left.Other)
		for _, p := range left.Older {
			fmt.Fprintf(w, "  not imported: %s\n", p)
		}
	}
	for _, n := range fresh {
		fmt.Fprintf(w, "Superpowers: topic %s already imported; new file(s) not imported: %s (the import does not update a topic).\n", n.Title, strings.Join(n.Files, ", "))
	}
	if len(approved) > 0 {
		fmt.Fprintf(w, "Imported as approved (%d): %s. The state was inferred from the documents, not given by a human.\n", len(approved), strings.Join(approved, "; "))
		fmt.Fprintln(w, "  A plan with no checked step does not prove the work is pending or done. Per feature: cerne feature start <id> if it is in progress, or cerne feature start <id> then cerne feature complete with a result if it shipped.")
	}
}
