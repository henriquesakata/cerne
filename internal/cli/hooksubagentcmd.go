package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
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
		Short:  "subagentStart plumbing: the cerne rules, the live work list and the session task for a subagent (F-0625)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if format == "claude" || format == "copilot" || format == "codex" {
				runHookSubagentContext(cmd, format)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&format, "format", "copilot", "context envelope: claude|copilot|codex")
	return cmd
}

// runHookSubagentContext is the whole subagent start in one process that asks
// no remote (F-0805): the rules, the active work and the session's task
// (F-0661), from the clone as it is. A clone due a refresh gets it from a
// detached process.
// Fail-open: any failure, a directory that is no project, or no clone of its
// backend is silence.
func runHookSubagentContext(cmd *cobra.Command, format string) {
	in, decodeErr := decodeHookInput(cmd.InOrStdin())
	if decodeErr != nil {
		if format != "claude" {
			return
		}
		in = hookInput{} // Claude's hook hands the rules and the list over all the same
	}
	copilot := format == "copilot"
	if copilot && copilotPluginYields(in.CWD) { // F-0626
		return
	}
	cfg, projDir, err := project.LoadConfig(in.CWD)
	if err != nil {
		return
	}
	if copilot && layerGateAt(in.CWD, in, "copilot") { // marks the layer live (F-0625)
		return
	}
	repoDir, ok := localClone(cfg, projDir)
	if !ok {
		return
	}
	ctx := subagentBlock(in, repoDir, format, decodeErr == nil)
	if ctx == "" {
		return
	}
	if decodeErr == nil && judging(cfg.ProjectID, in.SessionID, in.AgentID) { // B-0176
		ctx = withoutWorkList(ctx)
	}
	var env any = subagentContext{AdditionalContext: ctx}
	if !copilot {
		var c sessionContext
		c.HookSpecificOutput.HookEventName, c.HookSpecificOutput.AdditionalContext = "SubagentStart", ctx
		env = c
	}
	if json.NewEncoder(cmd.OutOrStdout()).Encode(env) == nil && decodeErr == nil {
		recordHook(in.CWD, in, format, app.HookRecord{Hook: app.HookSubagent, Event: "SubagentStart", Bytes: len(ctx)})
	}
	if gitback.RefreshDue(repoDir) {
		fireSessionRefresh(cfg.ProjectID, projDir) // last: it may reset what was read
	}
}

// localClone is the project's clone, when there is one and it is of its
// backend; nothing is cloned for a hook.
func localClone(cfg project.Config, projDir string) (repoDir string, ok bool) {
	cacheDir, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return "", false
	}
	repoDir = filepath.Join(cacheDir, "repo")
	if _, err := os.Stat(filepath.Join(repoDir, ".git")); err != nil {
		return "", false
	}
	return repoDir, cloneIsOurs(cfg, projDir)
}

// subagentBlock is the text before the judge's cut; "" when the list cannot be
// read.
func subagentBlock(in hookInput, repoDir, format string, payload bool) string {
	rules := hooks.SubagentRulesCodex() // no work list: a subagent learns its own session's task only (F-0661, N-0228)
	if format != "codex" {
		var list bytes.Buffer
		if writeWorkList(&list, repoDir, false, false) != nil {
			return ""
		}
		rules = hooks.SubagentRules() + "\n" + strings.TrimRight(list.String(), "\n")
	}
	var start bytes.Buffer
	if payload {
		writeHookChannel(&start, in, "subagent", format)
	}
	if c := strings.TrimRight(start.String(), "\n"); c != "" {
		rules += "\n\n" + c
	}
	return rules
}
