package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/project"
)

// F-0532 crit. 4: with ask.semantic on and no model, ask answers by keyword
// and says why in one line; with it off it says nothing.
func TestAskSemanticOnWithoutModelFallsBack(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := newFeature(t, projDir, "Parcelamento", 1)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Dividir compras em parcelas mensais sem juros."))
	if _, err := gitback.CommitAndPush(repoDir, "spec"); err != nil {
		t.Fatal(err)
	}
	const line = "cerne ask: semantic search unavailable (ask.embed_model is not set); keyword only"
	out, err := execCerne(t, "ask", "parcelas", "--dir", projDir)
	if err != nil || strings.Contains(out, "semantic search unavailable") {
		t.Fatalf("off: err=%v out=%s", err, out)
	}
	rc, _ := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err := os.WriteFile(filepath.Join(projDir, ".cernerc"), append(rc, []byte("\n[ask]\nsemantic = true\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = execCerne(t, "ask", "parcelas", "--dir", projDir)
	if err != nil || strings.Count(out, line) != 1 || !strings.Contains(out, "Question: parcelas") {
		t.Fatalf("on: err=%v out=%s", err, out)
	}
}

// F-0532 crit. 7: an agent cannot set or unset the semantic ask keys: the URL
// decides where the text of the sources goes.
func TestSettingsAskSemanticRefusesAgent(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	rc := filepath.Join(projDir, ".cernerc")
	before, _ := os.ReadFile(rc)

	t.Setenv("CERNE_ACTOR", "agent")
	for _, kv := range [][2]string{{"ask.semantic", "true"}, {"ask.embed_url", "http://example.test"}, {"ask.embed_model", "bge-m3"}} {
		for _, scope := range []string{"project", "host"} {
			if out, err := execCerne(t, "settings", "set", kv[0], kv[1], "--scope", scope, "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
				t.Errorf("agent set %s --scope %s: err = %v (%s), want ErrHumanGate", kv[0], scope, err, out)
			}
		}
		if out, err := execCerne(t, "settings", "unset", kv[0], "--scope", "project", "--dir", projDir); !errors.Is(err, app.ErrHumanGate) {
			t.Errorf("agent unset %s: err = %v (%s), want ErrHumanGate", kv[0], err, out)
		}
	}
	if after, _ := os.ReadFile(rc); string(after) != string(before) {
		t.Errorf("a refused write changed .cernerc:\n%s", after)
	}
}

// F-0532 crit. 7 (review round 2): ask.embed_url is machine-only.
func TestSettingsAskEmbedURLRefusesProjectScope(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	out, err := execCerne(t, "settings", "set", "ask.embed_url", "http://example.test", "--scope", "project", "--dir", projDir)
	if !errors.Is(err, project.ErrSettingScope) {
		t.Fatalf("err = %v (%s), want ErrSettingScope", err, out)
	}
}

// F-0532 crit. 7: the three keys show in the ai group of settings list.
func TestSettingsListShowsAskKeysInAiGroup(t *testing.T) {
	projDir, _ := settingsProject(t, "")
	got := settingsJSON(t, projDir)
	for _, id := range []string{"ask.semantic", "ask.embed_url", "ask.embed_model"} {
		if s, ok := got[id]; !ok || s.Group != "ai" {
			t.Errorf("%s = %+v (present %v), want group ai", id, s.Group, ok)
		}
	}
}
