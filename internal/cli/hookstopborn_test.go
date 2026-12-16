package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// bornCard is a real `cerne feature new`. A seed card (context only) is born
// incomplete; a complete one carries a full spec, a facet and a component.
func bornCard(t *testing.T, projDir, title string, complete bool) string {
	t.Helper()
	args := []string{"feature", "new", title, "--force", "--dir", projDir}
	if complete {
		args = append(args, "--file", writeSpecFile(t, strings.TrimPrefix(realDoc("F-0000", "Problema real descrito aqui."), "---\ncerne_id: F-0000\n---\n\n")), "--facet", "code", "--component", "test")
	} else {
		args = append(args, "--context", "ctx")
	}
	out, err := execCerne(t, args...)
	if err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	return bindEffectIDRe.FindString(out)
}

// markOpened records the card as opened by the session (agent "" = the main thread).
func markOpened(t *testing.T, cacheDir, sess, agent, id string) {
	t.Helper()
	if err := app.RecordMark(cacheDir, sess, agent, "claude-code", id, app.RoleOpened); err != nil {
		t.Fatal(err)
	}
}

// bornLine is the reminder entry for id as ApproveReadiness reports it, never
// written by hand: "F-0001 (code, code)".
func bornLine(t *testing.T, repoDir, projDir, id string) string {
	t.Helper()
	ims, err := app.ApproveReadiness(repoDir, projDir, id)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, im := range ims {
		if im.Code != app.ImpedimentOpenClarification {
			codes = append(codes, im.Code)
		}
	}
	if len(codes) == 0 {
		t.Fatalf("%s has no impediment besides clarifications", id)
	}
	return id + " (" + strings.Join(codes, ", ") + ")"
}

func stopCheck(t *testing.T, projDir, sess string) string {
	t.Helper()
	out, err := execCerneStdin(t, stopPayload(t, sess, projDir), "hook", "stop-check")
	if err != nil {
		t.Fatalf("stop-check: %v\n%s", err, out)
	}
	return out
}

// F-0634 crit. 2, 3: the end-of-turn reminder names the session's cards that
// still have an impediment besides an open clarification, with the codes.
func TestStopBornIncomplete(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, projDir, repoDir, cacheDir string) // marks the session's cards
		want  []string                                              // nil: silence; ids to name otherwise
	}{
		{"seed card", func(t *testing.T, projDir, _, cacheDir string) {
			markOpened(t, cacheDir, "sess-b", "", bornCard(t, projDir, "Semente", false))
		}, []string{"F-0001"}},
		{"seed card opened by a subagent", func(t *testing.T, projDir, _, cacheDir string) {
			markOpened(t, cacheDir, "sess-b", "sub-1", bornCard(t, projDir, "Semente", false))
		}, []string{"F-0001"}},
		{"complete card", func(t *testing.T, projDir, _, cacheDir string) {
			markOpened(t, cacheDir, "sess-b", "", bornCard(t, projDir, "Completo", true))
		}, nil},
		{"only an open clarification", func(t *testing.T, projDir, repoDir, cacheDir string) {
			id := bornCard(t, projDir, "Pergunta", true)
			writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema real.\n\n[ESCLARECER: qual banco usar?]"))
			commitBackend(t, repoDir)
			markOpened(t, cacheDir, "sess-b", "", id)
		}, nil},
		{"already approved", func(t *testing.T, projDir, repoDir, cacheDir string) {
			id := bornCard(t, projDir, "Aprovado", false)
			f, err := store.LoadFeature(repoDir, id)
			if err != nil {
				t.Fatal(err)
			}
			f.State = domain.StateApproved
			if err := store.SaveFeature(repoDir, f); err != nil {
				t.Fatal(err)
			}
			commitBackend(t, repoDir)
			markOpened(t, cacheDir, "sess-b", "", id)
		}, nil},
		{"mark of another session", func(t *testing.T, projDir, _, cacheDir string) {
			markOpened(t, cacheDir, "sess-other", "", bornCard(t, projDir, "Alheio", false))
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			cacheDir := filepath.Dir(repoDir)
			tc.setup(t, projDir, repoDir, cacheDir)
			out := stopCheck(t, projDir, "sess-b")
			if tc.want == nil {
				if strings.TrimSpace(out) != "" {
					t.Fatalf("want silence, got:\n%s", out)
				}
				return
			}
			var env stopContext
			if err := json.Unmarshal([]byte(out), &env); err != nil {
				t.Fatalf("not one Stop envelope: %v\n%s", err, out)
			}
			msg := env.HookSpecificOutput.AdditionalContext
			wants := []string{"this session created 1 card(s) that are not complete", "cerne feature spec", "cerne feature retag", "cerne feature capability", "approve <id> --check"}
			for _, id := range tc.want {
				wants = append(wants, bornLine(t, repoDir, projDir, id))
			}
			for _, w := range wants {
				if !strings.Contains(msg, w) {
					t.Fatalf("reminder missing %q:\n%s", w, msg)
				}
			}
		})
	}
}

// F-0634 crit. 5: the reminder leaves in the one envelope of each harness,
// together with the closeout of the bound work.
func TestStopBornIncompleteEnvelopes(t *testing.T) {
	both := func(t *testing.T, text string) {
		t.Helper()
		for _, w := range []string{"W-0001", "not complete", "F-0001"} {
			if !strings.Contains(text, w) {
				t.Fatalf("envelope missing %q:\n%s", w, text)
			}
		}
	}
	setup := func(t *testing.T, sess string) (projDir string) {
		projDir, _, repoDir := setupProject(t)
		cacheDir := filepath.Dir(repoDir)
		bindNewWork(t, projDir, cacheDir, sess)
		markOpened(t, cacheDir, sess, "", bornCard(t, projDir, "Semente", false))
		return projDir
	}
	t.Run("claude", func(t *testing.T) {
		projDir := setup(t, "sess-env")
		var env stopContext
		out := stopCheck(t, projDir, "sess-env")
		if err := json.Unmarshal([]byte(out), &env); err != nil || env.HookSpecificOutput.HookEventName != "Stop" {
			t.Fatalf("not a Stop envelope: %v\n%s", err, out)
		}
		both(t, env.HookSpecificOutput.AdditionalContext)
	})
	t.Run("cursor", func(t *testing.T) {
		projDir := setup(t, cursorSess)
		p := cursorFixture(t, "stop.json", projDir)
		out, err := execCerneStdin(t, payloadString(t, p), "hook", "stop-check")
		if err != nil {
			t.Fatal(err)
		}
		assertCursorContext(t, out, "followup_message", "not complete")
		both(t, out)
	})
	t.Run("copilot", func(t *testing.T) {
		projDir := setup(t, "sess-cp-env")
		out, err := execCerneStdin(t, copilotStopIn(t, "sess-cp-env", projDir, nil), "hook", "stop-check", "--format", "copilot")
		if err != nil {
			t.Fatal(err)
		}
		var env copilotStop
		if err := json.Unmarshal([]byte(out), &env); err != nil || env.Decision != "block" {
			t.Fatalf("not a block: %v\n%s", err, out)
		}
		both(t, env.Reason)
	})
}

// F-0634 crit. 11: a read that fails leaves the reminder silent and the exit 0.
func TestStopBornIncompleteFailOpen(t *testing.T) {
	for name, sabotage := range map[string]func(t *testing.T, repoDir, cacheDir, id string){
		"garbage ledger": func(t *testing.T, _, cacheDir, _ string) {
			if err := os.WriteFile(filepath.Join(cacheDir, "sessionmarks.ndjson"), []byte("{not json\n\x00\x01"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"ledger is a directory": func(t *testing.T, _, cacheDir, _ string) {
			p := filepath.Join(cacheDir, "sessionmarks.ndjson")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"clone absent": func(t *testing.T, repoDir, _, _ string) {
			if err := os.RemoveAll(repoDir); err != nil {
				t.Fatal(err)
			}
		},
		"readiness fails": func(t *testing.T, repoDir, _, id string) {
			p := app.FeatureDocPath(repoDir, id, "spec.md")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, repoDir := setupProject(t)
			cacheDir := filepath.Dir(repoDir)
			id := bornCard(t, projDir, "Semente", false)
			markOpened(t, cacheDir, "sess-fo", "", id)
			if out := stopCheck(t, projDir, "sess-fo"); !strings.Contains(out, "not complete") {
				t.Fatalf("baseline must remind:\n%s", out)
			}
			// The baseline rationed the set; clear the marker so only the sabotage silences.
			_ = os.RemoveAll(filepath.Join(cacheDir, "stop-born"))
			sabotage(t, repoDir, cacheDir, id)
			if out := stopCheck(t, projDir, "sess-fo"); strings.TrimSpace(out) != "" {
				t.Fatalf("want silence, got:\n%s", out)
			}
		})
	}
}

// F-0634 crit. 4: one reminder per set of cards; a changed set reminds once
// more; a continuation of our own stop never does.
func TestStopBornIncompleteRationed(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	const sess = "sess-ration"
	a := bornCard(t, projDir, "Primeiro", false)
	b := bornCard(t, projDir, "Segundo", false)
	markOpened(t, cacheDir, sess, "", a)
	markOpened(t, cacheDir, sess, "", b)

	if out := stopCheck(t, projDir, sess); !strings.Contains(out, a) || !strings.Contains(out, b) {
		t.Fatalf("first stop must name both cards:\n%s", out)
	}
	if out := stopCheck(t, projDir, sess); strings.TrimSpace(out) != "" {
		t.Fatalf("same set: want silence, got:\n%s", out)
	}

	// Completing one card shrinks the set: one more reminder, naming what is left.
	if out, err := execCerne(t, "feature", "spec", a, "--file", writeSpecFile(t, strings.TrimPrefix(realDoc(a, "Problema real descrito aqui."), "---\ncerne_id: "+a+"\n---\n\n")), "--dir", projDir); err != nil {
		t.Fatalf("feature spec: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "retag", a, "--facet", "code", "--component", "test", "--dir", projDir); err != nil {
		t.Fatalf("retag: %v\n%s", err, out)
	}
	out := stopCheck(t, projDir, sess)
	if strings.Contains(out, a+" (") || !strings.Contains(out, b+" (") {
		t.Fatalf("shrunk set must name only %s:\n%s", b, out)
	}
	if out := stopCheck(t, projDir, sess); strings.TrimSpace(out) != "" {
		t.Fatalf("shrunk set repeated: want silence, got:\n%s", out)
	}

	// A new card changes the set again — but not inside our own continuation.
	c := bornCard(t, projDir, "Terceiro", false)
	markOpened(t, cacheDir, sess, "", c)
	active, _ := json.Marshal(map[string]any{"session_id": sess, "cwd": projDir, "stop_hook_active": true})
	if out, err := execCerneStdin(t, string(active), "hook", "stop-check"); err != nil || strings.TrimSpace(out) != "" {
		t.Fatalf("stop_hook_active: want silence, got %q, %v", out, err)
	}
	if out := stopCheck(t, projDir, sess); !strings.Contains(out, c+" (") {
		t.Fatalf("a new card must remind once more:\n%s", out)
	}

	// The marker is written by mark(), after delivery, with the sorted ids.
	marker := filepath.Join(cacheDir, "stop-born", "sess-direct")
	markOpened(t, cacheDir, "sess-direct", "", c)
	markOpened(t, cacheDir, "sess-direct", "", b)
	msg, mark := stopBornIncomplete(cacheDir, repoDir, projDir, hookInput{SessionID: "sess-direct"})
	if msg == "" {
		t.Fatal("want a reminder")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("marker exists before the reminder was delivered")
	}
	mark()
	got, err := os.ReadFile(marker)
	if err != nil || strings.TrimSpace(string(got)) != b+" "+c {
		t.Fatalf("marker = %q, %v; want %q", got, err, b+" "+c)
	}
}

// F-0634 crit. 7: hooks.card_birth_reminder = false silences both warnings —
// the one at birth and the one at the end of the turn — but not the opener
// mark, which criterion 1 records whatever the key says.
func TestCardBirthReminderSetting(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	cacheDir := filepath.Dir(repoDir)
	run := func(sess, title string) (bind, stop string, marked []string) {
		out, err := execCerne(t, "feature", "new", title, "--context", "ctx", "--dir", projDir)
		if err != nil {
			t.Fatal(err)
		}
		bind = runBindWork(t, sess, projDir, `cerne feature new "`+title+`" --context ctx`, out)
		return bind, stopCheck(t, projDir, sess), ledgerOf(t, cacheDir, sess, true)
	}

	bind, stop, _ := run("sess-on", "Ligado")
	if !strings.Contains(bind, "was born incomplete") || !strings.Contains(stop, "not complete") {
		t.Fatalf("key absent: both must warn:\nbind: %s\nstop: %s", bind, stop)
	}

	cfg, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(cfg, []byte("\n[hooks]\ncard_birth_reminder = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	bind, stop, marked := run("sess-off", "Desligado")
	if strings.TrimSpace(bind) != "" || strings.TrimSpace(stop) != "" {
		t.Fatalf("key off: want silence:\nbind: %s\nstop: %s", bind, stop)
	}
	if len(marked) != 1 {
		t.Fatalf("key off: the opener mark is kept, got %v", marked)
	}
}
