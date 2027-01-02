package cli

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

const reviewedSpecBody = "**Nível:** padrão\n\n## Problema\n\nAlgo real quebra ao salvar.\n\n" +
	"## Objetivo e critérios de aceitação\n\n1. QUANDO salva, O SISTEMA DEVE gravar\n\n" +
	"## Decisões do design\n\nN/A\n\n## Desenho\n\nN/A\n\n" +
	"## Execução recomendada (agente)\n\nN/A\n\n## Fora de escopo\n\nN/A\n\n## Verificação\n\nTeste.\n\nBarra: dispensada por decisão humana (teste)\n"

// reviewCard registers a candidate with a written, standard spec.
func reviewCard(t *testing.T, projDir, title, body string) string {
	t.Helper()
	out, err := execCerne(t, "feature", "new", title, "--file", writeBodyFile(t, body),
		"--facet", "code", "--component", "store", "--origin", "agent", "--dir", projDir)
	if err != nil {
		t.Fatalf("feature new: %v\n%s", err, out)
	}
	return regexp.MustCompile(`F-\d{4}`).FindString(out)
}

func reviewFiles(t *testing.T, repoDir, id string) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(repoDir, "content", "artifacts", id, "spec-review-*.md"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func readString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// F-0785 crit. 1
func TestSpecReviewRecordsTheRound(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := reviewCard(t, projDir, "Grava a rodada", reviewedSpecBody)
	sha := app.ShortSpecSHA(readString(t, app.FeatureDocPath(repoDir, id, "spec.md")))
	findings := "verdict: approve\n\n- nit: nothing\n"
	for i, c := range []struct {
		verdict string
		run     func() (string, error)
	}{
		{"approve", func() (string, error) {
			return execCerne(t, "spec", "review", id, "--verdict", "approve", "--file", writeBodyFile(t, findings), "--dir", projDir)
		}},
		{"request-changes", func() (string, error) {
			return execCerneStdin(t, findings, "spec", "review", strings.ToLower(id), "--verdict", "request-changes", "--dir", projDir)
		}},
	} {
		out, err := c.run()
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.verdict, err, out)
		}
		files := reviewFiles(t, repoDir, id)
		if len(files) != i+1 {
			t.Fatalf("files = %v", files)
		}
		name := filepath.Base(files[i])
		if !strings.Contains(out, name) || !strings.Contains(out, "verdict "+c.verdict) {
			t.Errorf("answer %q lacks the file name %s or the verdict", out, name)
		}
		body := readString(t, files[i])
		stamp := regexp.MustCompile(`(?m)^Rodada: \d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ · spec sha256:` + sha + ` · verdict:` + c.verdict + `$`)
		if !stamp.MatchString(body) || !strings.HasPrefix(body, "# Revisão da spec") || !strings.HasSuffix(body, "---\n\n"+findings) {
			t.Errorf("file:\n%s", body)
		}
	}
}

// F-0785 crit. 2
func TestSpecReviewRefusals(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := reviewCard(t, projDir, "Recusas da rodada", reviewedSpecBody)
	gone := reviewCard(t, projDir, "Rejeitada antes da rodada", reviewedSpecBody)
	mustExec(t, projDir, "feature", "reject", gone, "--reason", "não vale")
	stub := reviewCard(t, projDir, "Spec no esqueleto", reviewedSpecBody)
	missing := reviewCard(t, projDir, "Spec que sumiu", reviewedSpecBody)
	writeDocRaw(t, repoDir, stub, "spec.md", "---\ncerne_id: "+stub+"\n---\n\n"+spectmpl.StubIn(doclang.PT, "Spec no esqueleto"))
	if err := os.Remove(app.FeatureDocPath(repoDir, missing, "spec.md")); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	full := writeBodyFile(t, "findings\n")
	events := func() int {
		evs, err := store.ReadEvents(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		return len(evs)
	}
	before := events()
	for _, c := range []struct{ id, verdict, file, want string }{
		{id, "lgtm", full, `--verdict takes one of approve, request-changes; got "lgtm"`},
		{id, "", full, "--verdict takes one of approve, request-changes"},
		{id, "approve", writeBodyFile(t, "  \n"), "the findings are empty"},
		{"F-0999", "approve", full, "F-0999 not found"},
		{gone, "approve", full, gone + " is rejected"},
		{stub, "approve", full, "missing or still the template stub"},
		{missing, "approve", full, "missing or still the template stub"},
	} {
		_, err := execCerne(t, "spec", "review", c.id, "--verdict", c.verdict, "--file", c.file, "--dir", projDir)
		if !errors.Is(err, app.ErrSpecReview) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %q: err = %v, want %q", c.id, c.verdict, err, c.want)
		}
		if files := reviewFiles(t, repoDir, c.id); len(files) != 0 {
			t.Errorf("%s: wrote %v", c.id, files)
		}
	}
	if after := events(); after != before {
		t.Errorf("events %d → %d", before, after)
	}
}

// F-0785 crit. 3
func TestSpecReviewOfAnEarlierText(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := reviewCard(t, projDir, "Rascunho lido antes", reviewedSpecBody)
	mustExec(t, projDir, "spec", "review", id, "--verdict", "approve", "--spec-changed", "--file", writeBodyFile(t, "ok\n"))
	if body := readString(t, reviewFiles(t, repoDir, id)[0]); !strings.Contains(body, " · verdict:approve · text:earlier\n") {
		t.Errorf("stamp lacks text:earlier:\n%s", body)
	}
	if r := app.SpecReviewOf(repoDir, projDir, id); r == nil || r.State != app.ReviewChanged {
		t.Errorf("state = %+v, want changed", r)
	}
}

// F-0785 crit. 4
func TestSpecReviewEvent(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := reviewCard(t, projDir, "Evento da rodada", reviewedSpecBody)
	mustExec(t, projDir, "spec", "review", id, "--verdict", "request-changes", "--spec-changed", "--file", writeBodyFile(t, "no\n"))
	types, byType := cardEvents(t, repoDir, id)
	ev := byType["feature.spec_reviewed"]
	want := map[string]string{
		"verdict": "request-changes", "level": "padrão", "text": "earlier",
		"sha":  app.ShortSpecSHA(readString(t, app.FeatureDocPath(repoDir, id, "spec.md"))),
		"file": filepath.Base(reviewFiles(t, repoDir, id)[0]),
	}
	for k, v := range want {
		if ev.Payload[k] != v {
			t.Errorf("payload[%s] = %q, want %q (events %v)", k, ev.Payload[k], v, types)
		}
	}
	mustExec(t, projDir, "spec", "review", id, "--verdict", "approve", "--file", writeBodyFile(t, "ok\n"))
	_, byType = cardEvents(t, repoDir, id)
	if _, marked := byType["feature.spec_reviewed"].Payload["text"]; marked {
		t.Error("a round on the current text carries the earlier mark")
	}
	if n := len(slices.DeleteFunc(types, func(s string) bool { return s != "feature.spec_reviewed" })); n != 1 {
		t.Errorf("events of the first round = %d", n)
	}
}

func approveCheck(t *testing.T, projDir, id string) (string, error) {
	t.Helper()
	return execCerne(t, "feature", "approve", id, "--check", "--dir", projDir)
}

func reviewLine(out string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "Spec review:") {
			return l
		}
	}
	return ""
}

// F-0785 crit. 5, 3
func TestApproveCheckSpecReviewLine(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := reviewCard(t, projDir, "Linha da checagem", reviewedSpecBody)
	line := func() string {
		out, err := approveCheck(t, projDir, id)
		if err != nil {
			t.Fatalf("check: %v\n%s", err, out)
		}
		return reviewLine(out)
	}
	none := "Spec review: none recorded — " + app.AnnounceAsk(app.KindSpecReview, id) + ", then run a fresh-context spec critic and record it: cerne spec review " + id +
		` --verdict approve|request-changes --reversible yes|no --structural yes|no [--why "<reason>"] --file <findings.md> (how: cerne guide "spec review")`
	if got := line(); got != none {
		t.Errorf("line = %q, want %q", got, none)
	}
	date := `Spec review: round of \d{4}-\d\d-\d\dT\d\d:\d\dZ, verdict `
	mustExec(t, projDir, "spec", "review", id, "--verdict", "approve", "--file", writeBodyFile(t, "ok\n"))
	if got := line(); !regexp.MustCompile("^" + date + "approve; same text$").MatchString(got) {
		t.Errorf("line = %q", got)
	}
	mustExec(t, projDir, "spec", "review", id, "--verdict", "request-changes", "--spec-changed", "--file", writeBodyFile(t, "no\n"))
	if got := line(); !regexp.MustCompile("^" + date + "request changes; the spec changed after it$").MatchString(got) {
		t.Errorf("line = %q", got)
	}
	for name, want := range map[string]string{
		"screen": "Spec review: round of 2099-01-02T03:04Z by the screen critics, no verdict; same text",
		"legacy": "Spec review: undated round by the screen critics, no verdict; cannot tell whether the spec changed",
	} {
		other := reviewCard(t, projDir, "Rodada "+name, reviewedSpecBody)
		file, body := "roast.md", "# Roast\n\nsem carimbo\n"
		if name == "screen" {
			sha := app.ShortSpecSHA(readString(t, app.FeatureDocPath(repoDir, other, "spec.md")))
			file, body = "roast-a.md", "# Roast\n\nRodada: 2099-01-02T03:04:05Z · spec sha256:"+sha+" — x\n\n## C\n\nok\n"
		}
		if err := app.SaveArtifact(repoDir, projDir, other, file, []byte(body)); err != nil {
			t.Fatal(err)
		}
		out, _ := approveCheck(t, projDir, other)
		if got := reviewLine(out); got != want {
			t.Errorf("%s: line = %q, want %q", name, got, want)
		}
	}
}

// F-0785 crit. 6
func TestApproveCheckOmitsSpecReview(t *testing.T) {
	projDir, _, _ := setupProject(t)
	setSetting(t, projDir, "gates.approve", "human") // reads the human gate (F-0810)
	setSetting(t, projDir, "gates.spec_review", "required")
	light := reviewCard(t, projDir, "Card leve", strings.Replace(reviewedSpecBody, "padrão", "leve", 1))
	bare := reviewCard(t, projDir, "Card sem nivel", strings.Replace(reviewedSpecBody, "**Nível:** padrão\n\n", "", 1))
	for _, id := range []string{light, bare} {
		out, _ := approveCheck(t, projDir, id)
		if reviewLine(out) != "" || strings.Contains(out, "spec-unreviewed") {
			t.Errorf("%s:\n%s", id, out)
		}
	}
	setSetting(t, projDir, "gates.spec_review", "off")
	std := reviewCard(t, projDir, "Chave desligada", reviewedSpecBody)
	out, err := approveCheck(t, projDir, std)
	if err != nil || reviewLine(out) != "" || strings.Contains(out, "spec-unreviewed") {
		t.Errorf("off: %v\n%s", err, out)
	}
}

// requiredProject is a project whose spec review holds the approval.
func requiredProject(t *testing.T) (projDir, repoDir string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	setSetting(t, projDir, "gates.spec_review", "required")
	return projDir, repoDir
}

func unreviewed(t *testing.T, projDir, repoDir, id string) bool {
	t.Helper()
	imps, err := app.ApproveReadiness(repoDir, projDir, id)
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(imps, func(im app.ApproveImpediment) bool { return im.Code == app.ImpedimentSpecUnreviewed && !im.Hard })
}

// F-0785 crit. 7
func TestRequiredSpecReviewHoldsTheTerminalApprove(t *testing.T) {
	projDir, repoDir := requiredProject(t)
	id := reviewCard(t, projDir, "Sem rodada", reviewedSpecBody)
	out, err := approveCheck(t, projDir, id)
	if !errors.Is(err, errCheckImpediments) || !strings.Contains(out, "spec-unreviewed: ") || !strings.Contains(out, "cerne spec review "+id) {
		t.Fatalf("check err = %v\n%s", err, out)
	}
	_, err = execCerne(t, "feature", "approve", id, "--dir", projDir)
	if !errors.Is(err, app.ErrIncompleteCard) {
		t.Fatalf("approve err = %v", err)
	}
	for _, want := range []string{"missing tags, capability or spec review", "spec-unreviewed", "cerne spec review " + id, "--force skips this check only: it approves the card with no spec review"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal lacks %q:\n%v", want, err)
		}
	}
	mustExec(t, projDir, "feature", "approve", id, "--force")

	// The core the screen calls does not refuse.
	ui := reviewCard(t, projDir, "Aprovada pela tela", reviewedSpecBody)
	if _, err := app.TransitionFeature(repoDir, projDir, ui, domain.ActionApprove, "", "", nil); err != nil {
		t.Fatalf("screen approve: %v", err)
	}

	// Request-changes, and a text that moved on, do not hold.
	changed := reviewCard(t, projDir, "Texto mudou depois", reviewedSpecBody)
	mustExec(t, projDir, "spec", "review", changed, "--verdict", "request-changes", "--spec-changed", "--file", writeBodyFile(t, "no\n"))
	mustExec(t, projDir, "feature", "approve", changed)

	// A stale approval renewed owes no round.
	writeDoc(t, repoDir, ui, "spec.md", "---\ncerne_id: "+ui+"\n---\n\n"+reviewedSpecBody+"\nMais uma linha.\n")
	commitBackend(t, repoDir)
	if unreviewed(t, projDir, repoDir, ui) {
		t.Error("a re-approval lists spec-unreviewed")
	}
}

// F-0785 crit. 7
func TestRequiredSpecReviewHoldsTrackerAndEpicChild(t *testing.T) {
	projDir, repoDir := requiredProject(t)
	out, err := execCerne(t, "epic", "new", "Épico com filho", "--file", writeBodyFile(t, reviewedSpecBody), "--facet", "code", "--component", "store", "--origin", "agent", "--dir", projDir)
	if err != nil {
		t.Fatalf("epic: %v\n%s", err, out)
	}
	epic := regexp.MustCompile(`E-\d{4}`).FindString(out)
	child := reviewCard(t, projDir, "Filho sem rodada", reviewedSpecBody)
	mustExec(t, projDir, "feature", "reparent", child, epic)
	mustExec(t, projDir, "spec", "review", epic, "--verdict", "approve", "--file", writeBodyFile(t, "ok\n"))
	out, err = execCerne(t, "feature", "approve", epic, "--dir", projDir)
	if err != nil {
		t.Fatalf("approve epic: %v\n%s", err, out)
	}
	if f := loadCard(t, repoDir, child); f.State != domain.StateCandidate || !strings.Contains(out, child+" stays in candidate: spec-unreviewed") {
		t.Errorf("child = %s\n%s", f.State, out)
	}
	// The tracker refuses over the same list it reads.
	if !unreviewed(t, projDir, repoDir, child) {
		t.Error("the readiness the tracker reads lacks spec-unreviewed")
	}
}

// F-0785 crit. 7
func TestRequiredSpecReviewAndBugs(t *testing.T) {
	projDir, repoDir := requiredProject(t)
	t.Setenv("CERNE_ACTOR", "agent")
	id := agentBug(t, projDir, "Salvar quebra")
	if unreviewed(t, projDir, repoDir, id) {
		t.Error("an agent sees spec-unreviewed on a bug its check decides")
	}
	st, err := app.NextStep(repoDir, projDir, id)
	if err != nil || strings.Contains(st.Step, "spec-unreviewed") || st.Command == "" {
		t.Errorf("next = %+v, %v; want the check", st, err)
	}
	out := mustVerify(t, projDir, id, "confirmed", "--source", "spec F-0001 crit. 1")
	if f := loadCard(t, repoDir, id); f.State != domain.StateApproved {
		t.Fatalf("confirmed check did not approve: %s\n%s", f.State, out)
	}

	// A person at the terminal is not the check: criterion 7 holds.
	other := agentBug(t, projDir, "Outro defeito distinto")
	for _, k := range []string{"CERNE_ACTOR", "CLAUDECODE", "CURSOR_AGENT", "COPILOT_CLI", "CODEX_THREAD_ID"} {
		t.Setenv(k, "")
	}
	if _, err := execCerne(t, "feature", "approve", other, "--dir", projDir); !errors.Is(err, app.ErrIncompleteCard) {
		t.Errorf("person approve of an agent bug: err = %v", err)
	}
	// Whoever reads it, the next step is the check, not a review.
	if st, err := app.NextStep(repoDir, projDir, other); err != nil || strings.Contains(st.Step, "spec-unreviewed") || st.Command == "" {
		t.Errorf("a person's next = %+v, %v; want the check", st, err)
	}

	// A person's report is its own approval, also after it was undone.
	person, err := app.CreateBugByHuman(repoDir, projDir, "Tela branca ao abrir", "", []string{"code"}, []string{"store"}, reviewedSpecBody, app.DocAuthor{})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, projDir, "feature", "revert", person.ID, "--reason", "de volta")
	if f := loadCard(t, repoDir, person.ID); f.State != domain.StateCandidate {
		t.Fatalf("reverted bug is %s", f.State)
	}
	if unreviewed(t, projDir, repoDir, person.ID) {
		t.Error("a person's bug report owes a spec review")
	}
}

// F-0785 crit. 7: with a question still open, the refusal names the new case
// among what --force also crosses.
func TestClarificationRefusalNamesSpecUnreviewed(t *testing.T) {
	projDir, _ := requiredProject(t)
	id := reviewCard(t, projDir, "Pergunta aberta", reviewedSpecBody+"\n[ESCLARECER: qual formato? | json | yaml]\n")
	_, err := execCerne(t, "feature", "approve", id, "--dir", projDir)
	if !errors.Is(err, app.ErrOpenClarifications) || !strings.Contains(err.Error(), "spec-unreviewed") {
		t.Errorf("err = %v", err)
	}
}
