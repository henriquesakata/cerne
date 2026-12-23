package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// usedOnCard logs on this machine that session sess, bound to card, opened note.
func usedOnCard(t *testing.T, repoDir, sess, card, note string) {
	t.Helper()
	cache := filepath.Dir(repoDir)
	if err := cost.AppendBind(cache, cost.Bind{Session: sess, Entity: card, Harness: cost.HarnessClaudeCode, TS: time.Now()}); err != nil {
		t.Fatal(err)
	}
	app.RecordRead(cache, time.Now(), note, "cli", "agent", sess)
}

func cardRecords(t *testing.T, repoDir, id string) []app.CardUsage {
	t.Helper()
	events, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []app.CardUsage
	for _, ev := range events {
		if ev.Type != "feature.usage" || ev.EntityID != id {
			continue
		}
		var u app.CardUsage
		if err := json.Unmarshal([]byte(ev.Payload["record"]), &u); err != nil {
			t.Fatalf("record of %s: %v", id, err)
		}
		out = append(out, u)
	}
	return out
}

// seedToClose is a card of any kind in development with a result ready to close.
func seedToClose(t *testing.T, repoDir, id string, state domain.FeatureState, parent string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: id, State: state, Parent: parent, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema real."))
	writeDoc(t, repoDir, id, "result.md", realDoc(id, "Entregue."))
	commitBackend(t, repoDir)
}

// F-0721 crit. 1: completing a feature, a bug or a task with use on this
// machine writes one record in the completion's own commit; an epic writes
// none, and neither does a card with no use.
func TestCompleteWritesTheCardRecordInOneCommit(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	seedToClose(t, repoDir, "E-0001", domain.StateInDevelopment, "")
	seedToClose(t, repoDir, "F-0009", domain.StateDone, "E-0001")
	for _, c := range []struct {
		id        string
		use, want bool
	}{{"F-0001", true, true}, {"B-0001", true, true}, {"T-0001", true, true}, {"F-0002", false, false}, {"E-0001", true, false}} {
		if c.id != "E-0001" {
			seedToClose(t, repoDir, c.id, domain.StateInDevelopment, "")
		}
		if c.use {
			usedOnCard(t, repoDir, "s-"+c.id, c.id, "N-0001")
		}
		mustCerne(t, "feature", "complete", c.id, "--dir", projDir)
		got := cardRecords(t, repoDir, c.id)
		if (len(got) == 1) != c.want {
			t.Errorf("%s: records = %+v, want one: %v", c.id, got, c.want)
		}
		if c.want { // the completion's own commit holds both events
			diff, err := exec.Command("git", "-C", repoDir, "log", "-p", "--grep", "^cerne: complete "+c.id+"$").Output()
			if err != nil || !strings.Contains(string(diff), `"feature.completed"`) || !strings.Contains(string(diff), `"feature.usage"`) {
				t.Errorf("%s: the record is not in the completion's commit: %v\n%s", c.id, err, diff)
			}
		}
	}
}

// F-0721 crit. 6: a record that cannot be built never holds the card; one line
// says why.
func TestCompleteSurvivesAnUnreadableLog(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	seedToClose(t, repoDir, "F-0001", domain.StateInDevelopment, "")
	usedOnCard(t, repoDir, "s1", "F-0001", "N-0001")
	if err := os.Mkdir(filepath.Join(filepath.Dir(repoDir), "notecut.ndjson"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, errOut, err := execCerneSplit(t, "feature", "complete", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if n := strings.Count(errOut, "usage record not written: "); n != 1 {
		t.Fatalf("stderr says it %d times:\n%s", n, errOut)
	}
	if f, _ := store.LoadFeature(repoDir, "F-0001"); f.State != domain.StateImplemented {
		t.Fatalf("state = %s", f.State)
	}
	if got := cardRecords(t, repoDir, "F-0001"); len(got) != 0 {
		t.Fatalf("records = %+v", got)
	}
}

// F-0721 crit. 7: a card sent back and completed again has a newer record with
// the use up to then.
func TestCompleteAgainWritesANewerRecord(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	seedToClose(t, repoDir, "F-0001", domain.StateInDevelopment, "")
	usedOnCard(t, repoDir, "s1", "F-0001", "N-0001")
	mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	mustCerne(t, "feature", "revert", "F-0001", "--reason", "o botão sumiu", "--dir", projDir)
	mustCerne(t, "pull", "--dir", projDir)
	results, err := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001*", "result.md"))
	if err != nil || len(results) != 1 {
		t.Fatalf("materialized result: %v %v", results, err)
	}
	if err := os.WriteFile(results[0], []byte(realDoc("F-0001", "Entregue de novo.")), 0o644); err != nil {
		t.Fatal(err)
	}
	mustCerne(t, "push", "--dir", projDir)
	usedOnCard(t, repoDir, "s2", "F-0001", "N-0002")
	mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	got := cardRecords(t, repoDir, "F-0001")
	if len(got) != 2 || strings.Join(got[1].Opened, ",") != "N-0001,N-0002" {
		t.Fatalf("records = %+v", got)
	}
}

// F-0721 crit. 11: usage.card_record off writes nothing new and keeps the
// records there; an agent cannot change it.
func TestCardRecordSettingOff(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	seedToClose(t, repoDir, "F-0001", domain.StateInDevelopment, "")
	usedOnCard(t, repoDir, "s1", "F-0001", "N-0001")
	mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	t.Setenv("CERNE_ACTOR", "agent")
	if _, err := execCerne(t, "settings", "set", "usage.card_record", "false", "--dir", projDir); err == nil {
		t.Fatal("an agent changed usage.card_record")
	}
	if err := project.SetSetting(projDir, "usage.card_record", project.ScopeProject, "false"); err != nil {
		t.Fatal(err)
	}
	seedToClose(t, repoDir, "F-0002", domain.StateInDevelopment, "")
	usedOnCard(t, repoDir, "s2", "F-0002", "N-0002")
	mustCerne(t, "feature", "complete", "F-0002", "--dir", projDir)
	if got := cardRecords(t, repoDir, "F-0002"); len(got) != 0 {
		t.Fatalf("written while off: %+v", got)
	}
	if got := cardRecords(t, repoDir, "F-0001"); len(got) != 1 {
		t.Fatalf("the earlier record = %+v", got)
	}
}

// F-0721 crit. 12: the record stays out of cerne show.
func TestShowLeavesTheRecordOut(t *testing.T) {
	noSession(t)
	projDir, _, repoDir := setupProject(t)
	seedToClose(t, repoDir, "F-0001", domain.StateInDevelopment, "")
	usedOnCard(t, repoDir, "s1", "F-0001", "N-0001")
	mustCerne(t, "feature", "complete", "F-0001", "--dir", projDir)
	for _, args := range [][]string{{"--all"}, {"--json"}} {
		out := mustCerne(t, append([]string{"show", "F-0001", "--dir", projDir}, args...)...)
		if strings.Contains(out, "feature.usage") || strings.Contains(out, "suggest_max") {
			t.Errorf("show %v:\n%s", args, out)
		}
	}
}

// F-0721 crit. 11: a value written by hand that is not a boolean turns the
// record off, and complete says so in one line.
func TestCardRecordSettingMalformedIsOff(t *testing.T) {
	for _, value := range []string{`"false"`, `0`, `"true"`} {
		noSession(t)
		projDir, _, repoDir := setupProject(t)
		rc := filepath.Join(projDir, ".cernerc")
		raw, err := os.ReadFile(rc)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(rc, append(raw, []byte("\n[usage]\ncard_record = "+value+"\n")...), 0o644); err != nil {
			t.Fatal(err)
		}
		seedToClose(t, repoDir, "F-0001", domain.StateInDevelopment, "")
		usedOnCard(t, repoDir, "s1", "F-0001", "N-0001")
		_, errOut, err := execCerneSplit(t, "feature", "complete", "F-0001", "--dir", projDir)
		if err != nil {
			t.Fatalf("%s: %v", value, err)
		}
		if got := cardRecords(t, repoDir, "F-0001"); len(got) != 0 {
			t.Errorf("%s: recorded %+v", value, got)
		}
		if strings.Count(errOut, "usage record not written: usage.card_record") != 1 {
			t.Errorf("%s: stderr:\n%s", value, errOut)
		}
	}
}
