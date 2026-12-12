package cli

import (
	"errors"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// classifyCall is the class of a failed command (F-0591) and, for an unknown
// command or flag, the word cerne did not recognize and the suggestion it gave.
// It reads the error cobra or cerne returned, never its text.
func classifyCall(cmd *cobra.Command, err error) (class, word, suggestion string) {
	var unknownCmd *unknownCommandError
	var unknownFlag *pflag.NotExistError
	var badValue *pflag.InvalidValueError
	var noValue *pflag.ValueRequiredError
	var badSyntax *pflag.InvalidSyntaxError
	var badArgs *argsError
	switch {
	case errors.Is(err, app.ErrHumanGate), errors.Is(err, verbs.ErrLifecycleDenied):
		return app.CallHumanGate, "", ""
	case errors.Is(err, domain.ErrGateSpecRequired), errors.Is(err, domain.ErrGatePlanRequired), errors.Is(err, domain.ErrGateResultRequired):
		return app.CallGateDocument, "", ""
	case errors.As(err, &unknownCmd):
		return app.CallUnknownCommand, unknownCmd.word, unknownCmd.suggestion
	case errors.As(err, &unknownFlag):
		// The name only: the shorthand group or an =value may carry a secret.
		if unknownFlag.GetSpecifiedShortnames() != "" {
			return app.CallUnknownFlag, "-" + unknownFlag.GetSpecifiedName(), ""
		}
		return app.CallUnknownFlag, "--" + unknownFlag.GetSpecifiedName(), ""
	case errors.As(err, &badValue), errors.As(err, &noValue), errors.As(err, &badSyntax), errors.As(err, &badArgs):
		return app.CallBadArgs, "", ""
	}
	// A required flag or a flag group cobra refused: its checks print nothing,
	// so they are asked again.
	// ponytail: a pre-run refusal (no project at --dir) that also lacks a
	// required flag reads as bad-args; type cobra's errors if that ever misleads.
	if cmd != nil && (cmd.ValidateRequiredFlags() != nil || cmd.ValidateFlagGroups() != nil) {
		return app.CallBadArgs, "", ""
	}
	return app.CallOther, "", ""
}
