package cli

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// inDays is today + n as a caveat review date.
func inDays(n int) string { return time.Now().AddDate(0, 0, n).Format(domain.CaveatDateLayout) }

func caveatNew(t *testing.T, projDir string, args ...string) string {
	t.Helper()
	out, err := execCerne(t, append([]string{"caveat", "new"}, append(args, "--dir", projDir)...)...)
	if err != nil {
		t.Fatalf("caveat new %v: %v\noutput: %s", args, err, out)
	}
	return out
}

// F-0699 crit. 1: each refusal by its error, and nothing written.
func TestCaveatNewRefusals(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	long := strings.Repeat("x", domain.GistMax+1)
	for _, tc := range []struct {
		name string
		args []string
		is   error
	}{
		{"no gist", []string{"--until", inDays(7)}, domain.ErrEmptyGist},
		{"long gist", []string{"--gist", long, "--until", inDays(7)}, domain.ErrGistTooLong},
		{"no until", []string{"--gist", "g"}, app.ErrCaveatUntilRequired},
		{"past until", []string{"--gist", "g", "--until", inDays(-1)}, domain.ErrCaveatUntilPast},
		{"far until", []string{"--gist", "g", "--until", inDays(domain.MaxCaveatDays + 1)}, domain.ErrCaveatUntilTooFar},
		{"bad until", []string{"--gist", "g", "--until", "amanhã"}, domain.ErrCaveatUntilFormat},
		{"bad when", []string{"--gist", "g", "--until", inDays(7), "--when", "edit:/etc/passwd"}, domain.ErrTriggerPath},
		{"operator in when", []string{"--gist", "g", "--until", inDays(7), "--when", "bash:a && b"}, domain.ErrTriggerWords},
	} {
		args := append([]string{"caveat", "new", "Aviso", "--dir", projDir}, tc.args...)
		if out, err := execCerne(t, args...); !errors.Is(err, tc.is) {
			t.Errorf("%s: err = %v, want %v\noutput: %s", tc.name, err, tc.is, out)
		}
	}
	if all, _ := store.LoadAllCaveats(repoDir); len(all) != 0 {
		t.Fatalf("refusals wrote %d caveats", len(all))
	}
}

// F-0699 crit. 2: new prints the id; the caveat is active with every flag.
func TestCaveatNewCLI(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	until := inDays(7)
	out := caveatNew(t, projDir, "Realm à frente da main", "--gist", "Não rode sync-realm da main até o merge do MR 42.",
		"--until", until, "--when", "bash:sync-realm", "--when", "edit:infra/auth/**", "--facet", "infra", "--component", "realm")
	if !strings.Contains(out, "CV-0001 created (active) until "+until) {
		t.Fatalf("output:\n%s", out)
	}
	c, err := store.LoadCaveat(repoDir, "CV-0001")
	if err != nil || c.State != domain.CaveatActive || len(c.When) != 2 || c.Until != until || c.Components[0] != "realm" {
		t.Fatalf("caveat = %+v, %v", c, err)
	}
}

// F-0699 crit. 11: list (active; --all adds the closed), show and the
// transitions through the CLI.
func TestCaveatList(t *testing.T) {
	projDir, _, _ := setupProject(t)
	caveatNew(t, projDir, "Realm à frente da main", "--gist", "Não rode sync-realm.", "--until", inDays(7))
	caveatNew(t, projDir, "Congelamento do schema de billing", "--gist", "Sem migração em billing.", "--until", inDays(3))
	if out, err := execCerne(t, "caveat", "done", "CV-0002", "--note", "liberado", "--dir", projDir); err != nil || !strings.Contains(out, "CV-0002: active -> resolved") {
		t.Fatalf("done: %v\n%s", err, out)
	}
	out, err := execCerne(t, "caveat", "list", "--dir", projDir)
	if err != nil || !strings.Contains(out, "CV-0001  until "+inDays(7)+"  Realm à frente da main") || strings.Contains(out, "CV-0002") {
		t.Fatalf("list: %v\n%s", err, out)
	}
	out, _ = execCerne(t, "caveat", "list", "--all", "--dir", projDir)
	if !strings.Contains(out, "CV-0002  resolved  until") {
		t.Fatalf("list --all:\n%s", out)
	}
	out, _ = execCerne(t, "caveat", "list", "--json", "--dir", projDir)
	var got struct {
		Caveats []store.Caveat `json:"caveats"`
	}
	if json.Unmarshal([]byte(out), &got) != nil || len(got.Caveats) != 1 || got.Caveats[0].ID != "CV-0001" {
		t.Fatalf("list --json:\n%s", out)
	}
	if out, err := execCerne(t, "caveat", "extend", "CV-0001", "--until", inDays(10), "--reason", "MR atrasou", "--dir", projDir); err != nil || !strings.Contains(out, "until "+inDays(10)) {
		t.Fatalf("extend: %v\n%s", err, out)
	}
	if _, err := execCerne(t, "caveat", "drop", "CV-0001", "--dir", projDir); !errors.Is(err, app.ErrCaveatReasonRequired) {
		t.Fatalf("drop without reason: %v", err)
	}
	if _, err := execCerne(t, "caveat", "extend", "CV-0002", "--until", inDays(5), "--reason", "x", "--dir", projDir); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("extend on resolved: %v", err)
	}
}

// F-0699 crit. 11: cerne show knows CV-.
func TestShowCaveat(t *testing.T) {
	projDir, _, _ := setupProject(t)
	caveatNew(t, projDir, "Realm à frente da main", "--gist", "Não rode sync-realm.", "--until", inDays(7), "--when", "bash:sync-realm")
	for _, args := range [][]string{{"show", "CV-0001"}, {"caveat", "show", "cv-0001"}} {
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil || !strings.Contains(out, "CV-0001  caveat  [active]  Realm à frente da main") ||
			!strings.Contains(out, "gist: Não rode sync-realm.") || !strings.Contains(out, "when: bash:sync-realm") {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	out, err := execCerne(t, "show", "CV-0001", "--json", "--dir", projDir)
	if err != nil || !strings.Contains(out, `"until"`) {
		t.Fatalf("show --json: %v\n%s", err, out)
	}
}
