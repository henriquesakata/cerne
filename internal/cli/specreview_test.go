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
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

const reviewedSpecBody = "**Nível:** padrão\n\n## Problema\n\nAlgo real quebra ao salvar.\n\n" +
	"## Objetivo e critérios de aceitação\n\n1. QUANDO salva, O SISTEMA DEVE gravar\n\n" +
	"## Verificação\n\nTeste.\n\nBarra: dispensada por decisão humana (teste)\n"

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
