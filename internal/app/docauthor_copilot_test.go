package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
)

// cpMainCall is the tool.execution_start of the main thread's shell command.
func cpMainCall(cmd, model string) string {
	return `{"type":"tool.execution_start","data":{"toolCallId":"m1","toolName":"bash","arguments":{"command":"` + cmd + `"},"model":"` + model + `"}}`
}

func cpMessage(model string) string {
	return `{"type":"assistant.message","data":{"model":"` + model + `"}}`
}

// copilotProject is a Copilot agent shell running `cerne push` in a project
// with a live F-0001: authorEnv, the Copilot home with events, an agent actor.
func copilotProject(t *testing.T, shellID string, events ...string) (projDir, cacheDir, repoDir string) {
	t.Helper()
	authorEnv(t)
	projDir, cacheDir, repoDir = cursorProject(t)
	copilotEnv(t, cpFolder, shellID, events...)
	t.Setenv("CERNE_ACTOR", "agent")
	return projDir, cacheDir, repoDir
}

// F-0628 crit. 4, 6, 9
func TestDocAuthorCopilot(t *testing.T) {
	copilot := func(model, source string) DocAuthor {
		return DocAuthor{Provider: "copilot", Model: model, Source: source}
	}
	cases := []struct {
		name    string
		shellID string
		events  []string
		env     map[string]string
		want    DocAuthor
	}{
		{"the main thread's pending call", cpFolder, []string{cpMainCall("cerne push", "model-main")}, nil, copilot("model-main", "transcript")},
		{"a subagent's pending call", cpNative, []string{cpMessage("model-main"), cpSubCall("cerne push", "model-sub")}, nil, copilot("model-sub", "transcript")},
		{"the main thread beside a subagent in another model", cpFolder, []string{cpMainCall("cerne push", "model-main"), cpSubCall("cerne push", "model-sub")}, nil, copilot("model-main", "transcript")},
		{"no model in the log: the declaration", cpFolder, []string{`{"type":"session.info","data":{}}`}, map[string]string{"CERNE_PROVIDER": "github", "CERNE_MODEL": "gpt-x"}, DocAuthor{Provider: "github", Model: "gpt-x", Source: "declared"}},
		{"no model, no declaration: copilot alone", cpFolder, []string{`{"type":"session.info","data":{}}`}, nil, copilot("", "env")},
		{"a folder the home does not list", "55555555-5555-4555-8555-555555555555", nil, nil, copilot("", "env")},
		{"no COPILOT_AGENT_SESSION_ID", "", []string{cpMainCall("cerne push", "model-main")}, nil, copilot("", "env")},
		// Spec criterion 8 gives "" for two models; the plan's answered question
		// puts the declaration first, then copilot with no model.
		{"two pending models, declared", cpFolder, []string{cpMainCall("cerne push", "model-a"), strings.Replace(cpMainCall("cerne push", "model-b"), `"m1"`, `"m2"`, 1)}, map[string]string{"CERNE_PROVIDER": "github", "CERNE_MODEL": "gpt-x"}, DocAuthor{Provider: "github", Model: "gpt-x", Source: "declared"}},
		{"two pending models, nothing declared", cpFolder, []string{cpMainCall("cerne push", "model-a"), strings.Replace(cpMainCall("cerne push", "model-b"), `"m1"`, `"m2"`, 1)}, nil, copilot("", "env")},
		{"the Cursor shell comes first", cpFolder, []string{cpMainCall("cerne push", "model-main")}, map[string]string{"CURSOR_AGENT": "1"}, DocAuthor{Provider: "cursor", Source: "hook"}},
		{"a Claude Code session comes first", cpFolder, []string{cpMainCall("cerne push", "model-main")}, map[string]string{"CERNE_SESSION": "s1"}, DocAuthor{Provider: "anthropic", Model: "claude-opus-5-5", Source: "transcript"}},
		{"no Copilot shell", cpFolder, []string{cpMainCall("cerne push", "model-main")}, map[string]string{"COPILOT_CLI": ""}, DocAuthor{Source: "unknown"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _, _ := copilotProject(t, tc.shellID, tc.events...)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			if tc.env["CERNE_SESSION"] != "" {
				writeClaudeTranscript(t, os.Getenv("CLAUDE_CONFIG_DIR"), "s1", "claude-opus-5-5")
			}
			if got := docAuthor(projDir); got != tc.want {
				t.Fatalf("docAuthor = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// F-0628 crit. 6, 9: every write of a note, runbook, decision and feature
// document from a Copilot shell records provider, model, source and session.
func TestCopilotNoteWriteRecordsAuthor(t *testing.T) {
	check := func(t *testing.T, op string, ev domain.Event) {
		t.Helper()
		p := ev.Payload
		if p["provider"] != "copilot" || p["model"] != "model-main" || p["source"] != "transcript" || p["session"] != cpFolder {
			t.Errorf("%s: %s payload = %v, want copilot/model-main transcript in %s", op, ev.Type, p, cpFolder)
		}
	}
	t.Run("note, runbook and decision", func(t *testing.T) {
		authorEnv(t)
		copilotEnv(t, cpFolder, cpFolder, cpMessage("model-main"))
		t.Setenv("CERNE_ACTOR", "agent")
		repoDir, projDir, _ := newFeatureBackend(t)
		if _, err := CreateNote(repoDir, projDir, "Primeira nota", "corpo", nil, nil, nil, nil, "", nil, false, false); err != nil {
			t.Fatal(err)
		}
		check(t, "note new", newestEvent(t, repoDir))
		if _, err := CreateRunbook(repoDir, projDir, "Runbook um", "corpo", nil, nil, false); err != nil {
			t.Fatal(err)
		}
		check(t, "runbook new", newestEvent(t, repoDir))
		if _, err := CreateDecision(repoDir, projDir, "Decisão um", "corpo", nil, nil, nil, false); err != nil {
			t.Fatal(err)
		}
		check(t, "decision new", newestEvent(t, repoDir))
	})
	t.Run("spec, plan and result", func(t *testing.T) {
		projDir, _, repoDir := copilotProject(t, cpFolder, cpMessage("model-main"))
		for _, doc := range []string{"spec", "plan", "result"} {
			if err := RecordDocWrite(repoDir, "F-0001", doc, docAuthor(projDir)); err != nil {
				t.Fatal(err)
			}
			check(t, doc, newestEvent(t, repoDir))
		}
	})
	t.Run("the write completes without an events.jsonl", func(t *testing.T) {
		projDir, _, repoDir := copilotProject(t, "55555555-5555-4555-8555-555555555555")
		if err := RecordDocWrite(repoDir, "F-0001", "spec", docAuthor(projDir)); err != nil {
			t.Fatal(err)
		}
		if p := newestEvent(t, repoDir).Payload; p["provider"] != "copilot" || p["model"] != "" || p["source"] != "env" {
			t.Fatalf("payload = %v", p)
		}
	})
}

// F-0628 crit. 11
func TestCleanModel(t *testing.T) {
	dirty := "gpt\n-x‮" + strings.Repeat("a", 200)
	got := cleanModel(dirty)
	if strings.ContainsAny(got, "\n‮") || len(got) > 128 || !strings.HasPrefix(got, "gpt-xaaa") {
		t.Fatalf("cleanModel = %q (%d bytes)", got, len(got))
	}
	raw, _ := json.Marshal(dirty)
	projDir, _, _ := copilotProject(t, cpFolder, `{"type":"assistant.message","data":{"model":`+string(raw)+`}}`)
	if a := docAuthor(projDir); a.Model != got || a.Source != "transcript" {
		t.Fatalf("docAuthor = %+v, want the cleaned model %q", a, got)
	}
}

// F-0628 crit. 13
func TestRecordDocEditedCopilotMark(t *testing.T) {
	for _, tc := range []struct {
		name, shellID, agent string
		events               []string
	}{
		{"the main thread marks (folder, none)", cpFolder, "", []string{cpMessage("model-main")}},
		{"a subagent marks (folder, agentId)", cpNative, cpAgent, []string{cpSubCall("cerne push", "model-sub")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, cacheDir, repoDir := copilotProject(t, tc.shellID, tc.events...)
			if err := RecordDocWrite(repoDir, "F-0001", "spec", docAuthor(projDir)); err != nil {
				t.Fatal(err)
			}
			marks, err := cost.ReadMarks(cacheDir)
			if err != nil {
				t.Fatal(err)
			}
			if len(marks) != 1 || marks[0].Session != cpFolder || marks[0].Agent != tc.agent || marks[0].Entity != "F-0001" || marks[0].Role != "spec" {
				t.Fatalf("marks = %+v, want one spec mark of F-0001 by (%s, %q)", marks, cpFolder, tc.agent)
			}
		})
	}
}
