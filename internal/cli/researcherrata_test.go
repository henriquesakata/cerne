package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0751 crit. 1, 3, 4, 5, 7: a research takes an erratum like a note does: one
// commit, the body untouched, read back by show, search and list.
func TestResearchErrata(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	recordResearch(t, projDir, "Quais as dores do SDD?")
	recordResearch(t, projDir, "Outra pergunta")
	run := func(args ...string) string {
		t.Helper()
		out, err := execCerne(t, append(args, "--dir", projDir)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	commits := func() int {
		t.Helper()
		out, err := exec.Command("git", "-C", repoDir, "rev-list", "--count", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(out)))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	body := filepath.Join(repoDir, "content", "research", "Q-0001.md")
	before, err := os.ReadFile(body)
	if err != nil {
		t.Fatal(err)
	}
	was := commits()
	run("research", "errata", "q-0001", "A leitura foi parcial: zanzibar ficou de fora.") // N-0061: any case
	if after, _ := os.ReadFile(body); string(after) != string(before) {
		t.Error("the erratum changed the body")
	}
	if n := commits(); n != was+1 {
		t.Errorf("commits %d -> %d, want one more", was, n)
	}
	file := filepath.Join(t.TempDir(), "e.md")
	if err := os.WriteFile(file, []byte("Segunda, de arquivo."), 0o644); err != nil {
		t.Fatal(err)
	}
	run("research", "errata", "Q-0001", "--file", file)

	out := run("show", "Q-0001")
	if i, j := strings.Index(out, "A deriva da spec dói mais."), strings.Index(out, "zanzibar"); i < 0 || j < i || !strings.Contains(out, "Segunda, de arquivo.") {
		t.Errorf("show must print both errata after the body:\n%s", out)
	}
	if js := run("show", "Q-0001", "--json"); !strings.Contains(js, "zanzibar") {
		t.Errorf("show --json lacks the erratum:\n%s", js)
	}
	if out := run("search", "zanzibar"); !strings.Contains(out, "Q-0001") {
		t.Errorf("search by the erratum's text:\n%s", out)
	}

	for _, line := range strings.Split(strings.TrimSpace(run("research", "list")), "\n") {
		if strings.HasPrefix(line, "Q-") && strings.Contains(line, "has errata") != strings.HasPrefix(line, "Q-0001") {
			t.Errorf("list marks only the corrected one: %s", line)
		}
	}
	var list struct {
		Research []struct {
			ID        string `json:"id"`
			HasErrata bool   `json:"has_errata"`
		} `json:"research"`
	}
	js := run("research", "list", "--json")
	if err := json.Unmarshal([]byte(js[strings.Index(js, "{"):]), &list); err != nil || len(list.Research) != 2 {
		t.Fatalf("list --json: %v\n%s", err, js)
	}
	for _, r := range list.Research {
		if r.HasErrata != (r.ID == "Q-0001") {
			t.Errorf("list --json: %+v", r)
		}
	}

	events, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range events {
		if e.Type == "errata.added" && e.EntityID == "Q-0001" && e.Actor != "" && e.Payload["excerpt"] != "" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("errata.added events with an actor = %d, want 2", n)
	}
}

// F-0751 crit. 2: refused without writing anything.
func TestResearchErrataRefuses(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	recordResearch(t, projDir, "Quais as dores do SDD?")
	if out, err := execCerne(t, "note", "new", "A note", "--facet", "code", "--dir", projDir); err != nil {
		t.Fatalf("note new: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"Q-0099", "text"}, {"N-0001", "text"}, {"Q-0001", "  "}} {
		if out, err := execCerne(t, append(append([]string{"research", "errata"}, args...), "--dir", projDir)...); err == nil {
			t.Errorf("research errata %q must refuse:\n%s", args, out)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(repoDir, "content", "errata", "*")); len(left) != 0 {
		t.Errorf("a refused erratum left %v", left)
	}
}

// F-0751 crit. 8: the help says when it is an erratum and when it is a new
// research, and lists no runbook flag.
func TestResearchErrataHelp(t *testing.T) {
	help, _ := execCerne(t, "research", "errata", "--help")
	for _, want := range []string{"mistake in the record itself", "--follows"} {
		if !strings.Contains(help, want) {
			t.Errorf("help lacks %q:\n%s", want, help)
		}
	}
	if strings.Contains(help, "--step") || strings.Contains(help, "--no-step") {
		t.Errorf("help lists a runbook flag:\n%s", help)
	}
}
