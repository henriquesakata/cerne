package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// wantCardLine is the one line of out about card id.
func wantCardLine(t *testing.T, out, id string, wants ...string) {
	t.Helper()
	var lines []string
	sent := false
	for _, l := range strings.Split(out, "\n") {
		sent = sent || strings.HasPrefix(l, "Sent:")
		if strings.HasPrefix(l, id+": ") {
			if !sent {
				t.Errorf("the card's line comes before Sent:\n%s", out)
			}
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("want one line about %s, got %d:\n%s", id, len(lines), out)
	}
	wantParts(t, lines[0], wants...)
}

// F-0771 crit. 3
func TestPushSaysWhetherTheCardIsUpToDate(t *testing.T) {
	c := newDevCard(t)
	c.edit(t, "plan.md", "Passo 2.")
	if out := c.push(t); strings.Contains(out, c.id+": ") {
		t.Errorf("no result sent, no line:\n%s", out)
	}
	c.edit(t, "result.md", "Entregue. Critério 1 provado.")
	wantCardLine(t, c.push(t), c.id, c.id+": still missing — ", "the complete would refuse", "criterion(s) 2 (")
	c.edit(t, "result.md", wholeResult)
	// The marked tests are read too: a project test marks none, though the
	// hook asks no more.
	mustWrite(t, filepath.Join(c.projDir, "other_test.go"), "package demo\n")
	wantCardLine(t, c.push(t), c.id, c.id+": still missing — ", "criteri")
	mustWrite(t, filepath.Join(c.projDir, "card_test.go"), "package demo\n\n// "+c.id+" crit. 1, 2\n")
	c.edit(t, "result.md", wholeResult+" Testes marcados.")
	wantCardLine(t, c.push(t), c.id, c.id+": result up to date — next: complete the feature (run: cerne feature complete "+c.id+")")
}

// F-0771 crit. 3: several cards, and 'cerne sync', which ends in the push.
func TestSyncSaysWhetherEachCardIsUpToDate(t *testing.T) {
	c := newDevCard(t)
	t.Setenv("CERNE_ACTOR", "") // the second card is the human's
	other := startOtherFeature(t, c.projDir, c.repoDir)
	c.session(t, c.sess)
	if out, err := execCerne(t, "pull", "--dir", c.projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	c.edit(t, "result.md", "Entregue. Critério 1 provado.")
	mustWrite(t, filepath.Join(c.projDir, ".docs", "current", "features", other+"-feature-b", "result.md"), realDoc(other, "Entregue."))
	out, err := execCerne(t, "sync", "--dir", c.projDir)
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	wantCardLine(t, out, c.id, "still missing")
	wantCardLine(t, out, other, "result up to date", "(run: cerne feature complete "+other+")")
}

// startOtherFeature is startFeature under another title.
func startOtherFeature(t *testing.T, projDir, repoDir string) string {
	t.Helper()
	id := newFeature(t, projDir, "Feature B", 2)
	writeDoc(t, repoDir, id, "spec.md", realDoc(id, "Problema real."))
	writeDoc(t, repoDir, id, "plan.md", realDoc(id, "Passo 1."))
	commitBackend(t, repoDir)
	for _, action := range []string{"approve", "start"} {
		if out, err := execCerne(t, "feature", action, id, "--dir", projDir); err != nil {
			t.Fatalf("%s: %v\n%s", action, err, out)
		}
	}
	return id
}
