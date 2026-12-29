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
	r.body, r.unreadable = body, err != nil
	r.refuse(err)
	title, err := newTitle(args, r.body)
	r.title = title
	if !r.unreadable {
		r.refuse(err)
	}
	return r
}

// checkText is the context gate (F-0120): the text comes from --file/stdin or
// from --context, one of the two. doc names the document in the refusal.
func (r *newRequest) checkText(context, doc string) {
	hasBody, hasContext := strings.TrimSpace(r.body) != "", strings.TrimSpace(context) != ""
	switch {
	case r.unreadable:
	case hasBody && hasContext:
		r.refuse(fmt.Errorf("--file/stdin and --context are mutually exclusive: the full %s already carries the context", doc))
	case !hasBody && !hasContext:
		r.refuse(errFeatureContextRequired)
	}
}

// checkBugReport refuses --steps/--expected beside a full report and charges
// the level a bug is born with (F-0611); it returns the level to write.
func (r *newRequest) checkBugReport(steps, expected, level string) string {
	hasBody := strings.TrimSpace(r.body) != ""
	if hasBody && (strings.TrimSpace(steps) != "" || strings.TrimSpace(expected) != "") {
		r.refuse(fmt.Errorf("--file/stdin and --steps/--expected are mutually exclusive: the full report already carries them"))
	}
	if level = strings.TrimSpace(level); level != "" {
		l, ok := doccheck.NormalizeLevel(level)
		if !ok {
			r.refuse(fmt.Errorf("%w: got %q", errBugLevelInvalid, level))
			return ""
		}
		level = l
	}
	_, bodyHasLevel := doccheck.SpecLevel([]byte(r.body))
	switch {
	case r.unreadable:
	case hasBody && level != "" && bodyHasLevel:
		r.refuse(errBugLevelTwice)
	case level == "" && !bodyHasLevel:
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
