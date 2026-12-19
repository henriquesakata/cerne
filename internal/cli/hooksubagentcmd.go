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

func newHookSubagentContextCmd() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:    "subagent-context",
		Short:  "subagentStart plumbing: the cerne rules, the live work list and the pending channel messages for a subagent (F-0625)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if format == "copilot" {
				runHookSubagentContext(cmd)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "copilot", "context envelope: copilot")
	return cmd
}

// runHookSubagentContext is what assets/cerne-subagent-context.sh does for
// Claude Code, in one process: the rules, the active work and the session's
// pending channel messages, peeked so the parent still gets them (F-0325).
// Fail-open: any failure, or a directory that is no project, is silence.
func runHookSubagentContext(cmd *cobra.Command) {
	in, err := decodeHookInput(cmd.InOrStdin())
	if err != nil {
		return
	}
	if copilotPluginYields(in.CWD) { // F-0626
		return
	}
	_, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	if layerGateAt(in.CWD, in, "copilot") { // marks the layer live (F-0625)
		return
	}
	var list bytes.Buffer
	sub := &cobra.Command{}
	sub.SetOut(&list)
	if runWorkList(sub, projDir, false, false) != nil {
		return
	}
	var channel bytes.Buffer
	writeHookChannel(&channel, in, "subagent")
	ctx := hooks.SubagentRules() + "\n" + strings.TrimSuffix(list.String(), "\n")
	if c := strings.TrimSuffix(channel.String(), "\n"); c != "" {
		ctx += "\n\n" + c
	}
	if json.NewEncoder(cmd.OutOrStdout()).Encode(subagentContext{AdditionalContext: ctx}) == nil {
		recordHook(in.CWD, in, "copilot", app.HookRecord{Hook: app.HookSubagent, Event: "SubagentStart", Bytes: len(ctx)})
	}
}
