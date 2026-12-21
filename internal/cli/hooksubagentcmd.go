package cli

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// subagentContext is Copilot's subagentStart answer: the additionalContext at
// the top level, the only place it reads it (F-0625).
type subagentContext struct {
	AdditionalContext string `json:"additionalContext"`
}

// subagentCodexRoster stands where the work list goes for Codex: a subagent
// learns its own session's task, never who else is active (F-0661, N-0228).
const subagentCodexRoster = "(other sessions' work is not listed here: run cerne work list before starting anything new)"

func newHookSubagentContextCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "subagent-context",
		Short:  "subagentStart plumbing: the cerne rules, the live work list and the pending channel messages for a subagent (F-0625)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if format == "copilot" || format == "codex" {
				runHookSubagentContext(cmd, format)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "copilot", "context envelope: copilot|codex")
	return cmd
}

// runHookSubagentContext is what assets/cerne-subagent-context.sh does for
// Claude Code, in one process: the rules, the active work and the session's
// pending channel messages, peeked so the parent still gets them (F-0325).
// Fail-open: any failure, or a directory that is no project, is silence.
func runHookSubagentContext(cmd *cobra.Command, format string) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil {
		return
	}
	copilot := format == "copilot"
	if copilot && copilotPluginYields(in.CWD) { // F-0626
		return
	}
	_, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	if copilot && layerGateAt(in.CWD, in, "copilot") { // marks the layer live (F-0625)
		return
	}
	roster := subagentCodexRoster
	if copilot {
		var list bytes.Buffer
		sub := &cobra.Command{}
		sub.SetOut(&list)
		if runWorkList(sub, projDir, false, false) != nil {
			return
		}
		roster = strings.TrimSuffix(list.String(), "\n")
	}
	var channel bytes.Buffer
	writeHookChannel(&channel, in, "subagent")
	ctx := hooks.SubagentRules() + "\n" + roster
	if c := strings.TrimSuffix(channel.String(), "\n"); c != "" {
		ctx += "\n\n" + c
	}
	var env any = subagentContext{AdditionalContext: ctx}
	if !copilot {
		var c sessionContext
		c.HookSpecificOutput.HookEventName, c.HookSpecificOutput.AdditionalContext = "SubagentStart", ctx
		env = c
	}
	if json.NewEncoder(cmd.OutOrStdout()).Encode(env) == nil {
		recordHook(in.CWD, in, format, app.HookRecord{Hook: app.HookSubagent, Event: "SubagentStart", Bytes: len(ctx)})
	}
}
