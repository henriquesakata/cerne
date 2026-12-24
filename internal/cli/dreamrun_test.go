package cli

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/henriquesakata/cerne/internal/version"
)

type dreamPlain struct{}

func (dreamPlain) Complete(context.Context, string) (string, error) { return "[]", nil }

type dreamMetered struct {
	dreamPlain
	u llm.Usage
}

func (d dreamMetered) CompleteUsage(context.Context, string) (string, llm.Usage, error) {
	return "[]", d.u, nil
}

// F-0731 crit. 2
func TestCompleteDream_TokensOrTheReasonThereAreNone(t *testing.T) {
	for _, tc := range []struct {
		name       string
		prov       llm.Provider
		in, out    int
		model      string
		unmeasured string
	}{
		{"reports", dreamMetered{u: llm.Usage{Model: "m-1", InputTokens: 100, OutputTokens: 20}}, 100, 20, "m-1", ""},
		{"reports zeros", dreamMetered{}, 0, 0, "", "the provider reported no token usage"},
		{"cannot report", dreamPlain{}, 0, 0, "", "the mode codex-cli does not report token usage"},
	} {
		reply, run, err := completeDream(context.Background(), tc.prov, "codex-cli", "p")
		if err != nil || reply != "[]" {
			t.Fatalf("%s: %q, %v", tc.name, reply, err)
		}
		if run.InputTokens != tc.in || run.OutputTokens != tc.out || run.Model != tc.model || run.Unmeasured != tc.unmeasured {
			t.Errorf("%s: %+v", tc.name, run)
		}
	}
}

// F-0731 crit. 1, 2
func TestDream_TheEventOfADelegatedPassHasVersionAndModeAndNoTokens(t *testing.T) {
	projDir, repoDir := dreamPassProject(t, "delegation")
	for _, args := range [][]string{{"dream"}, {"dream", "--ingest", "--from", "-"}} {
		if out, err := execCerneStdin(t, dreamGoodAnswer, append(args, "--dir", projDir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	p := lastDreamEvent(t, repoDir, "dream.ingested")
	if p["version"] != version.Short() || p["mode"] != "delegation" {
		t.Errorf("payload = %v", p)
	}
	if _, ok := p["input_tokens"]; ok {
		t.Errorf("a delegated pass wrote tokens: %v", p)
	}
}

// F-0731 crit. 2
func TestDream_AnAPIPassRecordsTheModelAndItsTokens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"model":"m-1","usage":{"input_tokens":90,"cache_read_input_tokens":10,"output_tokens":20},"content":[{"type":"text","text":"[]"}]}`)
	}))
	t.Cleanup(srv.Close)
	projDir, repoDir := dreamPassProject(t, "byo-key")
	t.Setenv("TEST_BYO_KEY", "sk-byo")
	enableByoKey(t, projDir, srv.URL, "TEST_BYO_KEY")
	if err := project.SetSetting(projDir, "dream.enabled", project.ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "dream", "--yes", "--dir", projDir); err != nil {
		t.Fatalf("dream: %v\n%s", err, out)
	}
	p := lastDreamEvent(t, repoDir, "dream.ingested")
	if p["mode"] != "byo-key" || p["model"] != "m-1" || p["input_tokens"] != "100" || p["output_tokens"] != "20" {
		t.Errorf("payload = %v", p)
	}
}

func lastDreamEvent(t *testing.T, repoDir, typ string) map[string]string {
	t.Helper()
	evs, err := store.ReadEventsOfType(repoDir, typ)
	if err != nil || len(evs) == 0 {
		t.Fatalf("no %s event: %v", typ, err)
	}
	return evs[len(evs)-1].Payload
}
