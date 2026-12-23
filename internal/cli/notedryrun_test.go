package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/telemetry"
)

// citationsOf is the list a command printed, without the lines around it.
func citationsOf(out string) string {
	var list []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, " ") && (strings.Contains(l, "a.go:") || strings.Contains(l, "D-0001")) {
			list = append(list, l)
		}
	}
	return strings.Join(list, "\n")
}

// F-0725 crit. 4: --dry-run shows the same list and writes nothing, and a
// refusal is the same with and without it.
func TestNoteLeavingDryRun(t *testing.T) {
	projDir, repoDir, write := citeProject(t, 4)
	write("a.go", "// N-0001 N-0002 N-0003 N-0004\n")
	mustCerne(t, "decision", "new", "regra que segue N-0001 N-0002 N-0003 N-0004", "--dir", projDir)
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("# junta das duas\n\nCorpo.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"note", "retire", "N-0001", "--reason", "x"},
		{"note", "supersede", "N-0002", "--reason", "x", "--file", body},
		{"note", "merge", "N-0003", "N-0004", "--reason", "x", "--file", body, "--force"},
	} {
		head, err := gitback.HeadSHA(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		events, err := store.ReadEvents(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		dry := mustCerne(t, append(args, "--dry-run", "--dir", projDir)...)
		wants(t, dry, "Dry run: nothing written.")
		for _, r := range telemetry.Snapshot() { // newest first
			if r.Kind == "backend" {
				if r.Status != "ok" {
					t.Fatalf("%v: a dry run that passed is logged as status=%s", args, r.Status)
				}
				break
			}
		}
		after, _ := gitback.HeadSHA(repoDir)
		now, _ := store.ReadEvents(repoDir)
		if after != head || len(now) != len(events) {
			t.Fatalf("%v wrote: head %s → %s, events %d → %d", args, head, after, len(events), len(now))
		}
		real := mustCerne(t, append(args, "--dir", projDir)...)
		if got, want := citationsOf(dry), citationsOf(real); got == "" || got != want {
			t.Fatalf("%v lists:\n%s\nthe real run lists:\n%s", args, got, want)
		}
	}
	// no id was spent: the merge's note follows the supersede's
	if _, err := store.LoadNote(repoDir, "N-0006"); err != nil {
		t.Fatalf("ids: %v", err)
	}
	mustCerne(t, "note", "new", "assunto sem par algum", "--force", "--dir", projDir)
	for _, args := range [][]string{
		{"note", "retire", "N-0001", "--reason", "x"}, // not active
		{"note", "retire", "N-0099", "--reason", "x"}, // not found
		{"note", "retire", "N-0007"},                  // no reason
		{"note", "supersede", "N-0007", "--reason", "x", "--by", "N-0007"},
		{"note", "supersede", "N-0001", "--reason", "x", "--file", body},
		{"note", "supersede", "N-0007", "--reason", "x", "--file", body}, // similar note
		{"note", "merge", "N-0007", "N-0007", "--reason", "x", "--file", body},
		{"note", "merge", "N-0007", "N-0001", "--reason", "x", "--file", body},
	} {
		_, real := execCerne(t, append(args, "--dir", projDir)...)
		out, dry := execCerne(t, append(args, "--dry-run", "--dir", projDir)...)
		if real == nil || dry == nil || real.Error() != dry.Error() {
			t.Fatalf("%v: refusal %v, with --dry-run %v\n%s", args, real, dry, out)
		}
	}
}
