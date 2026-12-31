package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bugElsewhere is a session project, another project next to it and the output of
// an agent's `cerne bug new` run there, which lacks tags.
func bugElsewhere(t *testing.T) (projDir, cacheDir, otherDir, id, out string) {
	t.Helper()
	projDir, _, repoDir := checkProject(t)
	otherDir = t.TempDir()
	if o, err := execInit(t, "--docs-language", "pt-BR", "--name", "outro", "--backend", newOrigin(t), "--dir", otherDir); err != nil {
		t.Fatalf("init other: %v\n%s", err, o)
	}
	out, err := execCerne(t, "bug", "new", "Save crashes", "--context", "breaks at save", "--steps", "1. save",
		"--expected", "saves × crashes", "--level", "standard", "--origin", "agent", "--dir", otherDir)
	if err != nil {
		t.Fatalf("bug new: %v\n%s", err, out)
	}
	return projDir, filepath.Dir(repoDir), otherDir, bindEffectIDRe.FindString(out), out
}

// B-0198: a card created in another project is told at once and reminded at the
// end of the turn, naming the project and the folder; the session project's
// ledgers stay empty (F-0566).
func TestCardBornElsewhereIsReminded(t *testing.T) {
	for name, command := range map[string]func(dir string) string{
		"cd":  func(dir string) string { return "cd " + dir + ` && cerne bug new "Save crashes" --origin agent` },
		"dir": func(dir string) string { return `cerne bug new "Save crashes" --origin agent --dir ` + dir },
	} {
		t.Run(name, func(t *testing.T) {
			projDir, cacheDir, otherDir, id, out := bugElsewhere(t)
			note := runBindWork(t, "sess-far", projDir, command(otherDir), out)
			wantAll(t, "note", note, id+" in project outro", otherDir, "born incomplete", "untagged")
			if got := append(ledgerOf(t, cacheDir, "sess-far", true), ledgerOf(t, cacheDir, "sess-far", false)...); len(got) != 0 {
				t.Fatalf("recorded %v in the session project for a card of another", got)
			}
			stop := stopCheck(t, projDir, "sess-far")
			wantAll(t, "stop", stop, "in project outro", otherDir, id+" (untagged)", "wait for the independent check", "cerne bug verify "+id)
			if again := stopCheck(t, projDir, "sess-far"); strings.TrimSpace(again) != "" {
				t.Fatalf("same debt: want silence, got:\n%s", again)
			}
		})
	}
}

// B-0198: the other project gone, or its reminder off, is silence.
func TestCardBornElsewhereFailOpen(t *testing.T) {
	for name, sabotage := range map[string]func(t *testing.T, otherDir string){
		"folder gone": func(t *testing.T, dir string) {
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
		},
		"clone gone": func(t *testing.T, _ string) {
			if err := os.RemoveAll(filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "outro")); err != nil {
				t.Fatal(err)
			}
		},
		"reminder off": func(t *testing.T, dir string) { setSetting(t, dir, "hooks.card_birth_reminder", "false") },
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, otherDir, _, out := bugElsewhere(t)
			runBindWork(t, "sess-gone", projDir, "cd "+otherDir+` && cerne bug new "Save crashes"`, out)
			sabotage(t, otherDir)
			if stop := stopCheck(t, projDir, "sess-gone"); strings.TrimSpace(stop) != "" {
				t.Fatalf("want silence, got:\n%s", stop)
			}
		})
	}
}
