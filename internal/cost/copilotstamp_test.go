package cost

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

func TestStampCopilotPremium(t *testing.T) { // F-0629 crit. 12
	claude := stampReport("F-0001", cc(1, 2, 3, 4), 2)
	if doc := mustStamp(t, resultDoc("F-0001"), claude); !strings.Contains(doc, "Tokens lidos dos transcripts do Claude Code (`cerne cost F-0001 --stamp`)") ||
		strings.Contains(doc, "Copilot") || strings.Contains(doc, "copilot") {
		t.Fatalf("Claude-only block changed:\n%s", doc)
	}

	r := stampReport("F-0001", cc(1, 2, 3, 4), 2)
	r.Sessions = 3
	r.Copilot = &CopilotUsage{Sessions: 1, PremiumRequests: 1.5, ByModel: map[string]float64{"model-a": 1, "model-b": 0.5}}
	doc := mustStamp(t, resultDoc("F-0001"), r)
	for _, want := range []string{
		"Tokens lidos dos transcripts do Claude Code e dos logs de sessão do Copilot CLI (`cerne cost F-0001 --stamp`)",
		"Requisições premium do Copilot (multiplicador de requisição, não tokens nem dinheiro): 1.5, por modelo: model-a 1; model-b 0.5.\n",
		`"copilot_premium":1.5`, `"copilot_premium_by_model":{"model-a":1,"model-b":0.5}`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("block lacks %q:\n%s", want, doc)
		}
	}
	// The premium is its own line: the token table does not carry it.
	if strings.Contains(doc, "| premium") {
		t.Errorf("premium in the token table:\n%s", doc)
	}
	a, ok := anchor(doc)
	if !ok || a.CopilotPremium != 1.5 || a.CopilotPremiumByModel["model-b"] != 0.5 || a.Counters != cc(1, 2, 3, 4) {
		t.Fatalf("anchor = %+v, %v", a, ok)
	}

	// An anchor from before the Copilot reader has neither field and reads clean.
	old := resultDoc("F-0002") + "\n## Custo\n\nx\n\n" +
		`<!-- cerne:cost v1 {"id":"F-0002","counters":{"input":1,"cache_creation":0,"cache_read":0,"output":0},"sidechain":{"input":0,"cache_creation":0,"cache_read":0,"output":0},"by_model":{},"messages":1,"sessions":1,"first":"","last":"","unattributed":{"input":0,"cache_creation":0,"cache_read":0,"output":0}} -->` + "\n"
	if a, ok := anchor(old); !ok || a.CopilotPremium != 0 || a.CopilotPremiumByModel != nil || a.Counters.Input != 1 {
		t.Fatalf("old anchor = %+v, %v", a, ok)
	}

	// With only Copilot read, the phrase names only it.
	only := stampReport("F-0003", cc(1, 0, 0, 0), 1)
	only.Copilot = &CopilotUsage{Sessions: 1, ByModel: map[string]float64{}}
	if doc := mustStamp(t, resultDoc("F-0003"), only); !strings.Contains(doc, "Tokens lidos dos logs de sessão do Copilot CLI (`cerne cost F-0003 --stamp`)") ||
		strings.Contains(doc, "Requisições premium") {
		t.Fatalf("copilot-only block:\n%s", doc)
	}
}

func TestRollupSumsCopilotPremium(t *testing.T) { // F-0629 crit. 12
	in := fixture(t)
	saveFeature(t, in.RepoDir, "E-0001", domain.StateInDevelopment)
	for i, premium := range []float64{2, 0.5} {
		id := []string{"F-0002", "F-0003"}[i]
		if err := store.SaveFeature(in.RepoDir, store.Feature{ID: id, Title: id, Parent: "E-0001", State: domain.StateImplemented, CreatedAt: base, UpdatedAt: base}); err != nil {
			t.Fatal(err)
		}
		r := stampReport(id, cc(1, 1, 1, 1), 1)
		r.Copilot = &CopilotUsage{Sessions: 1, PremiumRequests: premium, ByModel: map[string]float64{"model-a": premium}}
		writeResult(t, in.RepoDir, id, mustStamp(t, resultDoc(id), r))
	}
	writeSession(t, in.Roots[0], "s", tmsg{ts: at(2), id: "a", req: "r", c: cc(100, 0, 0, 0)})
	bindAt(t, in.CacheDir, "s", "", "E-0001", at(1))

	r := compute(t, in, "E-0001")
	if r.Children == nil || r.Children.CopilotPremium != 2.5 || r.Children.Counters != cc(2, 2, 2, 2) || *r.Total != cc(102, 2, 2, 2) {
		t.Fatalf("children = %+v, total %+v", r.Children, r.Total)
	}
	doc := mustStamp(t, resultDoc("E-0001"), r)
	if !strings.Contains(doc, "requisições premium do Copilot: 2.5") {
		t.Errorf("Filhos line lacks the premium:\n%s", doc)
	}
	// Without premium among the children, the line is the old one.
	r.Children.CopilotPremium = 0
	if doc := mustStamp(t, resultDoc("E-0001"), r); strings.Contains(doc, "requisições premium") {
		t.Errorf("premium shown at zero:\n%s", doc)
	}
}
