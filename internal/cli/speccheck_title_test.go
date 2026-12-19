package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	titleOKBar = "Barra: não aplicável (sem comparável) — padrão alternativo: testes\n"
	titleCheck = "Persistir o cache de índices"
)

// titleSpec writes a well-formed spec whose Problem section is relCtx.
func titleSpec(t *testing.T) string {
	t.Helper()
	body := strings.Replace(specCheckBody(t, titleOKBar, ""), "## Problema\n\ntexto", "## Problema\n\n"+relCtx, 1)
	p := filepath.Join(t.TempDir(), "spec.md")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// F-0673 crit. 1, 5: a live registration with a similar title is shown with
// the guard's line, and the exit code stays 0 for a well-formed spec.
func TestSpecCheckTitleShowsLiveMatch(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newOriginFeature(t, projDir, titleCheck)
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir)
	if err != nil {
		t.Fatalf("a live match must not fail the check: %v\n%s", err, out)
	}
	nth(t, out, "Duplicate guard: feature new would refuse this title (similar live registrations):")
	nth(t, out, "F-0001  [candidate]  "+titleCheck)
}

// F-0673 crit. 1: a delivered (implemented) match is a warning only.
func TestSpecCheckTitleShowsReadyMatch(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	newOriginFeature(t, projDir, titleCheck)
	f, _ := store.LoadFeature(repoDir, "F-0001")
	f.State = domain.StateImplemented
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, "Already delivered, awaiting acceptance (warning only):")
	nth(t, out, "F-0001  [implemented]")
	if strings.Contains(out, "would refuse") {
		t.Fatalf("a ready match never refuses:\n%s", out)
	}
	out, _ = execCerne(t, "spec", "check", "--file", titleSpec(t), "--title", "Tradução da interface para espanhol", "--dir", projDir)
	nth(t, out, "Duplicate guard: no live or ready registration with a similar title.")
}

// F-0673 crit. 2: the candidates block follows, with --link advice instead of
// a link command (the card does not exist yet).
func TestSpecCheckTitleShowsCandidates(t *testing.T) {
	projDir, _ := relatedProject(t)
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, "Candidate ideas and pendings")
	nth(t, out, "add --link I-0001 to the feature new")
	nth(t, out, "add --link P-0001 to the feature new")
	nth(t, out, "paid by the new card")
	if strings.Contains(out, "idea link") || strings.Contains(out, "pending link") {
		t.Fatalf("no card to link yet:\n%s", out)
	}
}

// F-0673 crit. 4: without --title the output and the exit code are today's.
func TestSpecCheckWithoutTitleUnchanged(t *testing.T) {
	projDir, _ := relatedProject(t)
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--dir", projDir)
	if err != nil || out != "No format issues found.\n" {
		t.Fatalf("text: %v %q", err, out)
	}
	out, err = execCerne(t, "spec", "check", "--json", "--file", titleSpec(t), "--dir", projDir)
	if err != nil || out != "[]\n" {
		t.Fatalf("json: %v %q", err, out)
	}
	// a spec with format issues: main's literal output, text, JSON and exit code
	bad := filepath.Join(t.TempDir(), "bad.md")
	if err := os.WriteFile(bad, []byte("## Problema\n\ntexto\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err = execCerne(t, "spec", "check", "--file", bad, "--dir", projDir)
	if !errors.Is(err, errSpecCheckFailed) || !strings.HasPrefix(out, "error: incomplete-spec: ") || strings.Contains(out, "Duplicate guard") || !strings.Contains(out, "bar-missing") {
		t.Fatalf("bad text: %v %q", err, out)
	}
	jout, jerr := execCerne(t, "spec", "check", "--json", "--file", bad, "--dir", projDir)
	if !errors.Is(jerr, errSpecCheckFailed) || !strings.HasPrefix(jout, `[{"code":"incomplete-spec"`) || strings.Contains(jout, "similar") {
		t.Fatalf("bad json: %v %q", jerr, jout)
	}
}

// F-0673 crit. 5: a format error fails the check even with a live match.
func TestSpecCheckTitleExitFromFormatOnly(t *testing.T) {
	projDir, _, _ := setupProject(t)
	newOriginFeature(t, projDir, titleCheck)
	bad := filepath.Join(t.TempDir(), "bad.md")
	if err := os.WriteFile(bad, []byte("## Problema\n\ntexto\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "spec", "check", "--file", bad, "--title", titleCheck, "--dir", projDir)
	if !errors.Is(err, errSpecCheckFailed) {
		t.Fatalf("err %v\n%s", err, out)
	}
	nth(t, out, "F-0001  [candidate]")
}

// F-0673 crit. 6: the check writes nothing and spends no id.
func TestSpecCheckTitleWritesNothing(t *testing.T) {
	projDir, repoDir := relatedProject(t)
	if _, err := gitback.CommitAndPush(repoDir, "settle"); err != nil {
		t.Logf("nothing to settle: %v", err)
	}
	headBefore, treeBefore := gitHead(t, repoDir), treeHash(t, repoDir)
	idBefore, _ := store.NextID(repoDir, "F")
	if out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	idAfter, _ := store.NextID(repoDir, "F")
	if gitHead(t, repoDir) != headBefore || treeHash(t, repoDir) != treeBefore || idAfter != idBefore {
		t.Fatalf("the check changed the backend: head %q->%q id %s->%s", headBefore, gitHead(t, repoDir), idBefore, idAfter)
	}
}

// F-0673 crit. 7: --json with --title is an object with the four lists, empty
// ones as [] and never null.
func TestSpecCheckTitleJSON(t *testing.T) {
	projDir, _ := relatedProject(t)
	newOriginFeature(t, projDir, titleCheck)
	out, err := execCerne(t, "spec", "check", "--json", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got struct {
		Issues  []json.RawMessage `json:"issues"`
		Similar struct {
			Live  []map[string]string `json:"live"`
			Ready []map[string]string `json:"ready"`
		} `json:"similar"`
		Related []map[string]string `json:"related"`
		LeftOut []json.RawMessage   `json:"left_out"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(got.Similar.Live) != 1 || got.Similar.Live[0]["id"] != "F-0002" || got.Similar.Live[0]["state"] != "candidate" || got.Similar.Live[0]["title"] != titleCheck {
		t.Fatalf("similar.live: %s", out)
	}
	if len(got.Related) == 0 || got.Related[0]["kind"] == "" || got.Related[0]["title"] == "" {
		t.Fatalf("related: %s", out)
	}
	for _, empty := range []string{`"issues":[]`, `"ready":[]`, `"left_out":[]`} {
		if !strings.Contains(out, empty) {
			t.Fatalf("want %s (never null):\n%s", empty, out)
		}
	}
}

// F-0673 crit. 7: an empty related and an empty similar.live are [] too.
func TestSpecCheckTitleJSONEmptyLists(t *testing.T) {
	projDir, _, _ := setupProject(t)
	out, err := execCerne(t, "spec", "check", "--json", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, empty := range []string{`"related":[]`, `"live":[]`, `"ready":[]`, `"left_out":[]`} {
		if !strings.Contains(out, empty) {
			t.Fatalf("want %s:\n%s", empty, out)
		}
	}
	if strings.Contains(out, "null") || strings.Contains(out, "unavailable") {
		t.Fatalf("null or unavailable:\n%s", out)
	}
}

// F-0673 crit. 3: the check lists a research with 'cerne show', no link advice.
func TestSpecCheckTitleListsResearch(t *testing.T) {
	projDir, _ := relatedProject(t)
	recordResearch(t, projDir, "Como o cache persistente de índices em disco se comporta")
	out, err := execCerne(t, "spec", "check", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	nth(t, out, "Q-0001  research")
	nth(t, out, "→ cerne show Q-0001")
	if strings.Contains(out, "--link Q-0001") || strings.Contains(out, "link Q-0001") {
		t.Fatalf("a research has no link advice:\n%s", out)
	}
}

// F-0673 crit. 5: a failed read keeps the issues, leaves its list [] and names
// the part in "unavailable"; the exit code stays with the format issues.
func TestSpecCheckTitleJSONUnavailable(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	if err := os.MkdirAll(filepath.Join(repoDir, "entities", "ideas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "entities", "ideas", "I-0001.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "corrupt idea"); err != nil {
		t.Fatal(err)
	}
	out, err := execCerne(t, "spec", "check", "--json", "--file", titleSpec(t), "--title", titleCheck, "--dir", projDir)
	if err != nil {
		t.Fatalf("a read failure must not fail the check: %v\n%s", err, out)
	}
	var got struct {
		Issues      []json.RawMessage `json:"issues"`
		Related     []any             `json:"related"`
		Unavailable []string          `json:"unavailable"`
	}
	if jerr := json.Unmarshal([]byte(out), &got); jerr != nil || got.Issues == nil || got.Related == nil || len(got.Unavailable) == 0 || !strings.HasPrefix(got.Unavailable[0], "related: ") {
		t.Fatalf("shape: %v\n%s", jerr, out)
	}
}
