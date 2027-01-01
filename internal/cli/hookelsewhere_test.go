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

// B-0198: one run reads two clones, and each card is read from its own: the
// same id is owed a second vote here and a first check there.
func TestCardBornElsewhereSameID(t *testing.T) {
	projDir, cacheDir, otherDir, id, out := bugElsewhere(t)
	runBindWork(t, "sess-twin", projDir, "cd "+otherDir+` && cerne bug new "Save crashes"`, out)
	if local := agentBug(t, projDir, "Load crashes"); local != id {
		t.Fatalf("want the same id in both projects, got %s and %s", local, id)
	}
	mustVerify(t, projDir, id, "not-a-bug")
	markOpened(t, cacheDir, "sess-twin", "", id)
	stop := stopCheck(t, projDir, "sess-twin")
	wantAll(t, "stop", stop, "in project outro", "second vote", "untagged")
	if n := strings.Count(stop, "takes a second vote"); n != 1 {
		t.Fatalf("second vote named %d times:\n%s", n, stop)
	}
}

// B-0198: with the reminder off in the session's project, a card of another is
// told at neither moment, as with it off in the card's.
func TestCardBornElsewhereSessionSwitchOff(t *testing.T) {
	projDir, _, otherDir, _, out := bugElsewhere(t)
	setSetting(t, projDir, "hooks.card_birth_reminder", "false")
	if note := runBindWork(t, "sess-off", projDir, "cd "+otherDir+` && cerne bug new "Save crashes"`, out); strings.TrimSpace(note) != "" {
		t.Fatalf("want silence, got:\n%s", note)
	}
}

// B-0198: the folder kept for a far card must still be that project's: gone, it
// resolves to the one above it, and reused it is another. Both hold a B-0001.
func TestCardBornElsewhereFolderChanged(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, projDir, far string){
		"gone under a parent project": func(t *testing.T, _, far string) {
			if err := os.RemoveAll(far); err != nil {
				t.Fatal(err)
			}
		},
		"now another project": func(t *testing.T, projDir, far string) {
			cfg, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(far, ".cernerc"), cfg, 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			projDir, _, _ := checkProject(t)
			outside := t.TempDir() // init refuses to nest: create outside, then move in
			if out, err := execInit(t, "--docs-language", "pt-BR", "--name", "outro", "--backend", newOrigin(t), "--dir", outside); err != nil {
				t.Fatalf("init far: %v\n%s", err, out)
			}
			far := filepath.Join(projDir, "far")
			if err := os.Rename(outside, far); err != nil {
				t.Fatal(err)
			}
			id := agentBug(t, far, "Save crashes")
			out := id + " created (candidate)"
			if twin := agentBug(t, projDir, "Load crashes"); twin != id {
				t.Fatalf("want the same id, got %s and %s", id, twin)
			}
			runBindWork(t, "sess-moved", projDir, "cd "+far+` && cerne bug new "Save crashes"`, out)
			change(t, projDir, far)
			if stop := stopCheck(t, projDir, "sess-moved"); strings.TrimSpace(stop) != "" {
				t.Fatalf("want silence, got:\n%s", stop)
			}
		})
	}
}
