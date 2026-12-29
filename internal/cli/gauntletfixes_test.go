package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// The bundle lists the fixes of the recorded passes, with or without notes of
// a pass, over a branch read by --ref or the card's commits.
func TestGauntletArtifactFixes(t *testing.T) { // F-0788 crit. 5
	projDir, repoDir := gauntletFixture(t)
	if b, _, err := artifactOut(t, projDir); err != nil || strings.Contains(b, "CONSERTOS") {
		t.Fatalf("no pass: err=%v\n%s", err, b)
	}
	// An old pass: its fix has no proof, so only a raw event can hold it.
	old := domain.NewEvent("F-0001", "gauntlet.critic_pass",
		map[string]string{"pass": "1", "majors": "1", "fixed": `["conserto antigo"]`, "refuted": "[]", "limits": "[]"}, "agent")
	if err := store.AppendEvent(repoDir, old); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed old pass"); err != nil {
		t.Fatal(err)
	}
	minors := 2
	p := gauntlet.CriticPass{N: 2, Majors: 1, Limits: []string{"teto aceito"}, Minors: &minors,
		MinorFixed: []string{provedFix}, MinorRefuted: []string{"refutado.go:1"}}
	if _, err := app.RecordCriticPass(repoDir, projDir, "F-0001", p); err != nil {
		t.Fatal(err)
	}
	check := func(name string, extra ...string) {
		t.Helper()
		b, stderr, err := artifactOut(t, projDir, extra...)
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, stderr)
		}
		from := strings.Index(b, "=== CONSERTOS A CONFERIR (início) ===")
		to := strings.Index(b, "=== CONSERTOS A CONFERIR (fim) ===")
		if from < 0 || to < from {
			t.Fatalf("%s: no fence:\n%s", name, b)
		}
		fence := b[from:to]
		for _, want := range []string{"- Passada 1, grave: conserto antigo — sem prova\n", "- Passada 2, menor: " + provedFix + "\n"} {
			if !strings.Contains(fence, want) {
				t.Errorf("%s: fence lacks %q:\n%s", name, want, fence)
			}
		}
		if strings.Contains(fence, "teto aceito") || strings.Contains(fence, "refutado.go") {
			t.Errorf("%s: fence lists what was not fixed:\n%s", name, fence)
		}
	}
	check("no pass notes")
	recordPass(t, projDir, "notas\n")
	check("with pass notes")
	check("--ref", "--ref", "feature/x")
	gitIn(t, projDir, "checkout", "-q", "main")
	os.WriteFile(filepath.Join(projDir, "a.go"), []byte("package x\n"), 0o644)
	gitIn(t, projDir, "add", "a.go")
	gitIn(t, projDir, "commit", "-q", "-m", "feat: a (F-0001)")
	check("--commits", "--commits")
}

// An unreadable record of the passes refuses the bundle and says which one.
func TestGauntletArtifactUnreadablePass(t *testing.T) { // F-0788 crit. 5
	projDir, repoDir := gauntletFixture(t)
	bad := domain.NewEvent("F-0001", "gauntlet.critic_pass", map[string]string{"pass": "1", "majors": "0", "fixed": "not json", "refuted": "[]", "limits": "[]"}, "agent")
	if err := store.AppendEvent(repoDir, bad); err != nil {
		t.Fatal(err)
	}
	b, _, err := artifactOut(t, projDir)
	if err == nil || !strings.Contains(err.Error(), "gauntlet.critic_pass event "+bad.ID+" of F-0001") || b != "" {
		t.Errorf("err=%v bundle=%q", err, b)
	}
}
