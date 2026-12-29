package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doccheck"
)

// newRequest is what the four `new` commands read on their own, with what they
// found wrong kept instead of returned: the creation lists it with what the
// backend refuses (F-0775).
type newRequest struct {
	title, body, onBehalf, links string
	unreadable                   bool // --file/stdin failed: what it may hold is not charged
	fromFile                     bool // --file was passed, readable or not
	refused                      []error
}

func (r *newRequest) refuse(err error) {
	if err != nil {
		r.refused = append(r.refused, err)
	}
}

// readNewRequest reads the origin, --link, the body and the title.
func readNewRequest(cmd *cobra.Command, args []string, file, onBehalf string) *newRequest {
	r := &newRequest{}
	// An explicit blank --on-behalf must not read as "flag not passed" (T-0005).
	if cmd.Flags().Changed("on-behalf") && strings.TrimSpace(onBehalf) == "" {
		r.refuse(app.ErrOnBehalfEmpty)
	} else {
		quote, err := checkOriginChoice(cmd, onBehalf)
		r.onBehalf = quote
		r.refuse(err)
	}
	if err := checkChatLink(cmd); err != nil {
		r.refuse(err)
	} else {
		r.links, _ = cmd.Flags().GetString("link")
	}
	body, err := readOptionalBody(cmd, file)
	r.body, r.unreadable, r.fromFile = body, err != nil, file != ""
	r.refuse(err)
	title, err := newTitle(args, r.body)
	r.title = title
	// Only a title not given as an argument can come from the file.
	if !r.unreadable || len(args) > 0 {
		r.refuse(err)
	}
	return r
}

// fullDoc reports that the whole document comes from --file or stdin: a body,
// or a --file that could not be read, which the other text flags conflict with
// whatever it holds.
func (r *newRequest) fullDoc() bool {
	return strings.TrimSpace(r.body) != "" || (r.unreadable && r.fromFile)
}

// checkText is the context gate (F-0120): the text comes from --file/stdin or
// from --context, one of the two. doc names the document in the refusal.
func (r *newRequest) checkText(context, doc string) {
	full, hasContext := r.fullDoc(), strings.TrimSpace(context) != ""
	switch {
	case full && hasContext:
		r.refuse(fmt.Errorf("--file/stdin and --context are mutually exclusive: the full %s already carries the context", doc))
	case !full && !hasContext && !r.unreadable:
		r.refuse(errFeatureContextRequired)
	}
}

// checkBugReport refuses --steps/--expected beside a full report and charges
// the level a bug is born with (F-0611); it returns the level to write.
func (r *newRequest) checkBugReport(steps, expected, level string) string {
	if r.fullDoc() && (strings.TrimSpace(steps) != "" || strings.TrimSpace(expected) != "") {
		r.refuse(fmt.Errorf("--file/stdin and --steps/--expected are mutually exclusive: the full report already carries them"))
	}
	level = strings.TrimSpace(level)
	_, bodyHasLevel := doccheck.SpecLevel([]byte(r.body))
	// The report has its level: any --level is one too many, and saying it is
	// invalid would ask for a fix the next run refuses.
	if level != "" && bodyHasLevel {
		r.refuse(errBugLevelTwice)
		return ""
	}
	if level != "" {
		l, ok := doccheck.NormalizeLevel(level)
		if !ok {
			r.refuse(fmt.Errorf("%w: got %q", errBugLevelInvalid, level))
			return ""
		}
		level = l
	}
	if level == "" && !bodyHasLevel && !r.unreadable {
		r.refuse(errBugLevelRequired)
	}
	return level
}

// project resolves the project. When it cannot, what is already refused comes
// out instead, as it did before the backend was asked.
func (r *newRequest) project(dir string) (projCtx, error) {
	ctx, err := resolveProject(dir)
	if err != nil && len(r.refused) > 0 {
		return ctx, app.Refused(r.refused)
	}
	return ctx, err
}
