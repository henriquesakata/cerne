package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/spectmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// seedCandidateSpec saves a candidate whose spec.md is body, committed and
// pushed so a transition's critical section sees it.
func seedCandidateSpec(t *testing.T, repoDir, id, body string) {
	t.Helper()
	seedRawCandidateSpec(t, repoDir, id, completeSpec(body))
}

// seedRawCandidateSpec seeds body exactly as given (no sections added).
func seedRawCandidateSpec(t *testing.T, repoDir, id, body string) {
	t.Helper()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "Feature " + id, State: domain.StateCandidate}); err != nil {
		t.Fatalf("SaveFeature: %v", err)
	}
	path := FeatureDocPath(repoDir, id, "spec.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed "+id); err != nil {
		t.Fatalf("CommitAndPush seed: %v", err)
	}
}

// readinessCases are the spec shapes the readiness and the gate must agree on.
var readinessCases = []struct {
	name  string
	spec  string
	codes []string // impediment codes, in order
	hard  []bool
}{
	{"stub spec", "---\ncerne_id: F-0001\n---\n\n" + spectmpl.Stub("t"), []string{ImpedimentSpecMissing}, []bool{true}},
	{"no bar", "# t\n\n**Nível:** leve\n\n## Problema\n\nProblema real.\n\n## Verificação\n\nSó testes.\n", []string{ImpedimentBarMissing}, []bool{true}},
	{"nao aplicavel without justification", "# t\n\n**Nível:** leve\n\nProblema real.\n\nBarra: não aplicável\n", []string{ImpedimentBarMalformed}, []bool{true}},
	{"open marker over a valid bar", "# t\n\n**Nível:** leve\n\nProblema real. [ESCLARECER: qual o limite?]\n\n## Verificação\n\nBarra: referência nomeada — acesso\nPergunta ao juiz: qual é mais claro?\n", []string{ImpedimentOpenClarification}, []bool{false}},
	{"no bar and open marker", "# t\n\n**Nível:** leve\n\nProblema real. [ESCLARECER: qual o limite?]\n", []string{ImpedimentBarMissing, ImpedimentOpenClarification}, []bool{true, false}},
	{"bar without judge question", "# t\n\n**Nível:** leve\n\nProblema real.\n\n## Verificação\n\nBarra: referência nomeada — acesso\n", []string{ImpedimentJudgeQuestionMissing}, []bool{true}},
	{"valid", "# t\n\n**Nível:** leve\n\nProblema real.\n\n## Verificação\n\nBarra: referência nomeada — acesso\nPergunta ao juiz: qual é mais claro?\n", nil, nil},
}

// TestApproveReadinessCodes (F-0308 crit. 1): one call returns every
// impediment of a candidate, each with its code, a message and whether the
// shared core refuses it (hard) or only the CLI does (crossable with --force).
func TestApproveReadinessCodes(t *testing.T) {
	for _, tc := range readinessCases {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := t.TempDir()
			// Tagged, in a project with no taxonomy: only the spec impediments show.
			if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "t", State: domain.StateCandidate, Components: []string{"cli"}}); err != nil {
				t.Fatal(err)
			}
			writeSpecFixture(t, repoDir, "F-0001", tc.spec)
			got, err := approveReadiness(repoDir, "F-0001", true)
			if err != nil {
				t.Fatalf("ApproveReadiness: %v", err)
			}
			var codes []string
			var hard []bool
			for _, im := range got {
				codes = append(codes, im.Code)
				hard = append(hard, im.Hard)
				if im.Message == "" {
					t.Errorf("impediment %s has no message", im.Code)
				}
			}
			if !reflect.DeepEqual(codes, tc.codes) || !reflect.DeepEqual(hard, tc.hard) {
				t.Fatalf("codes = %v hard = %v, want %v %v", codes, hard, tc.codes, tc.hard)
			}
		})
	}
}

// The open-clarification impediment carries the question itself.
func TestApproveReadinessClarificationMessageIsTheQuestion(t *testing.T) {
	repoDir := t.TempDir()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "t", State: domain.StateCandidate, Components: []string{"cli"}}); err != nil {
		t.Fatal(err)
	}
	writeSpecFixture(t, repoDir, "F-0001", "# t\n\nReal. [ESCLARECER: qual o limite?]\n\n## Verificação\n\nBarra: x — y\nPergunta ao juiz: qual é mais claro?\n")
	got, err := approveReadiness(repoDir, "F-0001", true)
	if err != nil || len(got) != 1 || got[0].Message != "qual o limite?" {
		t.Fatalf("got %+v, %v; want one impediment whose message is the question", got, err)
	}
}

// Readiness answers only where an approve can land: a missing feature, one past
// approval, or an approved one whose approved copy still holds its spec (F-0318:
// nothing to re-approve) is an error, the same refusal the approve itself
// gives. An approved feature with a stale or a missing copy is approvable
// again (re-approve, baseline) — see approvedspec_test.go.
func TestApproveReadinessRefusesNonCandidate(t *testing.T) {
	repoDir := t.TempDir()
	if _, err := approveReadiness(repoDir, "F-0009", true); err == nil || !strings.Contains(err.Error(), "F-0009") {
		t.Fatalf("missing feature err = %v, want one naming F-0009", err)
	}
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "t", State: domain.StateInDevelopment}); err != nil {
		t.Fatal(err)
	}
	if _, err := approveReadiness(repoDir, "F-0001", true); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("in_development feature err = %v, want ErrInvalidTransition", err)
	}
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0002", Title: "t", State: domain.StateApproved}); err != nil {
		t.Fatal(err)
	}
	writeSpecFixture(t, repoDir, "F-0002", "# t\n\nProblema real.\n")
	copyPath := store.ApprovedSpecPath(repoDir, "F-0002")
	if err := os.MkdirAll(filepath.Dir(copyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, []byte(completeSpec("# t\n\nProblema real.\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := approveReadiness(repoDir, "F-0002", true); !errors.Is(err, domain.ErrInvalidTransition) {
		t.Fatalf("approved feature with nothing to renew err = %v, want ErrInvalidTransition", err)
	}
}

// TestApproveReadinessParity (F-0308 crit. 2): for every case, "no hard
// impediment" holds exactly when the real approve through the shared core is
// accepted — readiness and gate cannot drift apart.
func TestApproveReadinessParity(t *testing.T) {
	for _, tc := range readinessCases {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			seedCandidateSpec(t, repoDir, "F-0001", tc.spec)
			imps, err := approveReadiness(repoDir, "F-0001", true)
			if err != nil {
				t.Fatalf("ApproveReadiness: %v", err)
			}
			ready, untagged := true, false
			for _, im := range imps {
				if im.Hard {
					ready = false
				}
				untagged = untagged || im.Code == ImpedimentUntagged
			}
			// F-0336 crit. 6: the seed is untagged, so every case carries the
			// soft untagged impediment — and the core still decides on the hard
			// ones alone.
			if !untagged {
				t.Fatalf("untagged seed has no %s impediment: %+v", ImpedimentUntagged, imps)
			}
			_, err = TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil)
			if accepted := err == nil; accepted != ready {
				t.Fatalf("readiness says ready=%v (%+v) but approve accepted=%v (err %v)", ready, imps, accepted, err)
			}
		})
	}
}

// TestSpecMissingBarMessageOneLine (F-0308 crit. 11): the bar refusal, as the
// approve returns it, fits one line and points at the check command, which is
// where the three literal forms are printed now.
func TestSpecMissingBarMessageOneLine(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCandidateSpec(t, repoDir, "F-0001", "# t\n\nProblema real.\n\n## Verificação\n\nSó testes.\n")
	_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil)
	if !errors.Is(err, ErrSpecMissingBar) {
		t.Fatalf("err = %v, want ErrSpecMissingBar", err)
	}
	msg := err.Error()
	if strings.Contains(msg, "\n") {
		t.Fatalf("refusal spans several lines:\n%s", msg)
	}
	if want := fmt.Sprintf("cerne feature approve %s --check", "F-0001"); !strings.Contains(msg, want) {
		t.Fatalf("refusal %q does not point at %q", msg, want)
	}
}

// TestApproveEventCarriesBar (F-0308 crit. 8): approving is accepting the
// proposed bar, so the approve event records the accepted bar line — the
// human's acceptance becomes data with an actor, not a sentence in a chat.
func TestApproveEventCarriesBar(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	seedCandidateSpec(t, repoDir, "F-0001", "# t\n\nProblema real.\n\n## Verificação\n\nBarra: cerne push --dry-run — ensaio com gate\nPergunta ao juiz: qual é mais claro?\nMétodo: comparação cega\n")
	out, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	const want = "Barra: cerne push --dry-run — ensaio com gate"
	if out.Bar != want {
		t.Fatalf("outcome bar = %q, want %q", out.Bar, want)
	}
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.EntityID == "F-0001" && ev.Type == "feature.approved" {
			if ev.Payload["bar"] != want {
				t.Fatalf("approve payload = %+v, want bar %q", ev.Payload, want)
			}
			return
		}
	}
	t.Fatal("no feature.approved event")
}

// cardCases are the card shapes (tags, capability, the project's taxonomy) the
// readiness and the lint must agree on (F-0336). The spec is always valid, so
// only the card impediments show.
var cardCases = []struct {
	name       string
	facets     []string
	components []string
	caps       []string                 // capabilities linked to the card
	taxonomy   []domain.CapabilityState // the project's capability nodes
	codes      []string
}{
	{"untagged, no taxonomy", nil, nil, nil, nil, []string{ImpedimentUntagged}},
	{"facet only, no taxonomy", []string{"code"}, nil, nil, nil, nil},
	{"component only, no taxonomy", nil, []string{"cli"}, nil, nil, nil},
	{"tagged, taxonomy, no capability", []string{"code"}, []string{"cli"}, nil, []domain.CapabilityState{domain.CapabilityActive}, []string{ImpedimentCapabilityMissing}},
	{"untagged, taxonomy, no capability", nil, nil, nil, []domain.CapabilityState{domain.CapabilityActive}, []string{ImpedimentUntagged, ImpedimentCapabilityMissing}},
	{"tagged and linked", []string{"code"}, []string{"cli"}, []string{"C-0001"}, []domain.CapabilityState{domain.CapabilityActive}, nil},
	{"only a retired taxonomy", []string{"code"}, nil, nil, []domain.CapabilityState{domain.CapabilitySuperseded}, nil},
}

// seedCard writes a candidate with a valid spec and the case's card into a
// fresh backend layout, plus the project's capability nodes.
func seedCard(t *testing.T, facets, components, caps []string, taxonomy []domain.CapabilityState) string {
	t.Helper()
	repoDir := t.TempDir()
	if err := store.InitLayout(repoDir, store.Project{Name: "Demo"}); err != nil {
		t.Fatal(err)
	}
	for i, st := range taxonomy {
		if err := store.SaveCapability(repoDir, store.Capability{ID: fmt.Sprintf("C-%04d", i+1), Title: "cap", State: st}); err != nil {
			t.Fatal(err)
		}
	}
	f := store.Feature{ID: "F-0001", Title: "t", State: domain.StateCandidate, Facets: facets, Components: components, Capabilities: caps}
	if err := store.SaveFeature(repoDir, f); err != nil {
		t.Fatal(err)
	}
	writeSpecFixture(t, repoDir, "F-0001", "# t\n\nProblema real.\n\n## Verificação\n\nBarra: referência nomeada — acesso\nPergunta ao juiz: qual é mais claro?\n")
	return repoDir
}

// TestApproveReadinessCardImpediments (F-0336 crit. 1-3): a card with no tag
// on either axis is untagged; one with no capability in a project that curates
// a taxonomy is capability-missing; a project with no active node never asks
// for a capability. Both are soft, and each message carries the command that
// fixes it.
func TestApproveReadinessCardImpediments(t *testing.T) {
	wantCmd := map[string][]string{
		ImpedimentUntagged:          {"cerne feature retag F-0001 --facet <f> --component <c>"},
		ImpedimentCapabilityMissing: {"cerne feature capability F-0001 C-", "cerne capability list --tree"},
	}
	for _, tc := range cardCases {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := seedCard(t, tc.facets, tc.components, tc.caps, tc.taxonomy)
			got, err := approveReadiness(repoDir, "F-0001", true)
			if err != nil {
				t.Fatalf("ApproveReadiness: %v", err)
			}
			var codes []string
			for _, im := range got {
				codes = append(codes, im.Code)
				if im.Hard {
					t.Errorf("%s is hard, want soft", im.Code)
				}
				for _, cmd := range wantCmd[im.Code] {
					if !strings.Contains(im.Message, cmd) {
						t.Errorf("%s message %q lacks %q", im.Code, im.Message, cmd)
					}
				}
			}
			if !reflect.DeepEqual(codes, tc.codes) {
				t.Fatalf("codes = %v, want %v", codes, tc.codes)
			}
		})
	}
}

// TestCardImpedimentsMatchLint (F-0336 crit. 4): for every card, the readiness
// says untagged exactly when the lint says untagged-live, and
// capability-missing exactly when it says capability-orphan — one rule, two
// readers.
func TestCardImpedimentsMatchLint(t *testing.T) {
	for _, tc := range cardCases {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := seedCard(t, tc.facets, tc.components, tc.caps, tc.taxonomy)
			imps, err := approveReadiness(repoDir, "F-0001", true)
			if err != nil {
				t.Fatalf("ApproveReadiness: %v", err)
			}
			findings, err := lint.Run(repoDir)
			if err != nil {
				t.Fatalf("lint.Run: %v", err)
			}
			for code, rule := range map[string]string{ImpedimentUntagged: lint.RuleUntaggedLive, ImpedimentCapabilityMissing: lint.RuleCapabilityOrphan} {
				inReadiness := slices.ContainsFunc(imps, func(im ApproveImpediment) bool { return im.Code == code })
				inLint := slices.ContainsFunc(findings, func(f lint.Finding) bool { return f.Rule == rule && f.Entity == "F-0001" })
				if inReadiness != inLint {
					t.Errorf("%s in readiness = %v but %s in lint = %v", code, inReadiness, rule, inLint)
				}
			}
		})
	}
}

// TestApproveCheck_IncompleteSpec (F-0435 crit. 4): a written spec missing a
// template section is a hard impediment, and the shared core refuses it.
func TestApproveCheck_IncompleteSpec(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	spec := "# t\n\nProblema real.\n\n## Verificação\n\nBarra: não aplicável — teste\nPergunta ao juiz: x?\n"
	seedRawCandidateSpec(t, repoDir, "F-0001", spec)
	imps, err := approveReadiness(repoDir, "F-0001", false)
	if err != nil {
		t.Fatal(err)
	}
	var found *ApproveImpediment
	for i := range imps {
		if imps[i].Code == ImpedimentIncompleteSpec {
			found = &imps[i]
		}
	}
	if found == nil || !found.Hard || !strings.Contains(found.Message, "Fora de escopo") {
		t.Fatalf("impediments %+v, want a hard incomplete-spec naming Fora de escopo", imps)
	}
	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil); !errors.Is(err, ErrSpecIncomplete) {
		t.Fatalf("approve err = %v, want ErrSpecIncomplete", err)
	}
}

// TestApproveReadiness_IncompleteSpecAndBar (F-0435): a spec lacking sections
// AND a bar lists both hard impediments, not just the first.
func TestApproveReadiness_IncompleteSpecAndBar(t *testing.T) {
	repoDir := t.TempDir()
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "t", State: domain.StateCandidate, Components: []string{"cli"}}); err != nil {
		t.Fatal(err)
	}
	writeRawSpec(t, repoDir, "F-0001", "# t\n\n**Nível:** leve\n\nProblema real.\n\n## Problema\n\nX.\n")
	got, err := approveReadiness(repoDir, "F-0001", true)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, im := range got {
		codes = append(codes, im.Code)
	}
	if !reflect.DeepEqual(codes, []string{ImpedimentIncompleteSpec, ImpedimentBarMissing}) {
		t.Fatalf("codes = %v, want incomplete-spec and bar-missing together", codes)
	}
}

// writeRawSpec writes body as the spec exactly as given (no sections added).
func writeRawSpec(t *testing.T, repoDir, id, body string) {
	t.Helper()
	path := FeatureDocPath(repoDir, id, "spec.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sameRuleCases are spec shapes whose approve impediments and lint findings
// were captured from main (testdata/samerule_golden.json) before F-0438 routed
// them through doccheck.CheckSpecBody: the refactor must change none of them.
var sameRuleCases = []struct {
	name, id, spec string
	gauntlet       bool
}{
	{"feature ok", "F-0001", completeSpec("# t\n\nProblema real.\n\n## Verificação\n\nBarra: não aplicável (sem comparável) — padrão alternativo: testes\n"), true},
	{"feature truncated", "F-0001", "# t\n\n## Problema\n\nProblema real.\n", true},
	{"feature no bar", "F-0001", completeSpec("# t\n\nProblema real.\n"), true},
	{"feature malformed bar", "F-0001", completeSpec("# t\n\nProblema real.\n\nBarra:\n"), true},
	{"feature light, no bar", "F-0001", completeSpec("# t\n\nProblema real.\n"), false},
	{"feature light, truncated", "F-0001", "# t\n\n## Problema\n\nProblema real.\n", false},
	{"feature inherited bar", "F-0001", completeSpec("# t\n\nProblema real.\n\nBarra: herdada de F-0002\n"), true},
	{"task inherited bar", "T-0001", completeSpec("# t\n\nProblema real.\n\nBarra: herdada de F-0002\n"), true},
	{"task inherited bar without id", "T-0001", completeSpec("# t\n\nProblema real.\n\nBarra: herdada de\n"), true},
	{"task own bar", "T-0001", completeSpec("# t\n\nProblema real.\n\nBarra: não aplicável (sem comparável) — padrão alternativo: testes\n"), true},
	{"task truncated", "T-0001", "# t\n\n## Problema\n\nProblema real.\n", true},
	{"bug truncated", "B-0001", "# t\n\n## Problema\n\nProblema real.\n", true},
	{"bug no bar", "B-0001", completeBug("# t\n\nProblema real.\n"), true},
}

func completeBug(body string) string {
	for _, h := range doccheck.MissingSections([]byte(body), doclang.Bug, doclang.PT) {
		body += "\n## " + h + "\n\nN/A.\n"
	}
	return body
}

// TestCheckSpecBody_SameRuleAsApproveAndLint (F-0438 crit. 5): approve readiness
// and lint say, for every shape, exactly what main said before the shared check.
func TestCheckSpecBody_SameRuleAsApproveAndLint(t *testing.T) {
	got := map[string][]string{}
	for _, tc := range sameRuleCases {
		repoDir, _, _ := newFeatureBackend(t)
		seedRawCandidateSpec(t, repoDir, tc.id, tc.spec)
		var out []string
		imps, err := approveReadiness(repoDir, tc.id, tc.gauntlet)
		if err != nil {
			out = append(out, "ERR "+err.Error())
		}
		for _, im := range imps {
			if im.Code == ImpedimentUntagged || im.Code == ImpedimentCapabilityMissing || im.Code == ImpedimentLevelMissing {
				continue
			}
			out = append(out, fmt.Sprintf("approve %s hard=%v %s", im.Code, im.Hard, im.Message))
		}
		findings, err := lint.Run(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range findings {
			if (f.Rule == lint.RuleIncompleteDoc || f.Rule == lint.RuleSpecMissingBar) && (f.Entity == tc.id || strings.Contains(f.File, tc.id)) {
				out = append(out, fmt.Sprintf("lint %s %s", f.Rule, f.Detail))
			}
		}
		got[tc.name] = out
	}
	path := filepath.Join("testdata", "samerule_golden.json")
	if os.Getenv("CERNE_GOLDEN_OUT") != "" {
		data, _ := json.MarshalIndent(got, "", "  ")
		if err := os.WriteFile(os.Getenv("CERNE_GOLDEN_OUT"), data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]string
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", "  ")
		w, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("approve/lint output diverged from main.\ngot:\n%s\nwant:\n%s", g, w)
	}
}

// TestApproveReadinessLevelMissing (F-0611 crit. 1, 2): a spec with no level
// line in the closed set (absent, the template slot, a compound, an unknown
// word) lists the soft level-missing impediment with the line to write in the
// project's language; a valid level lists none; the CLI check refuses it with
// ErrIncompleteCard and the shared core does not.
func TestApproveReadinessLevelMissing(t *testing.T) {
	// F-0611 crit. 1, 2
	base := "# t\n\nProblema real.\n\n## Verificação\n\nBarra: não aplicável (efeito local) — padrão alternativo: teste\n"
	for _, tc := range []struct {
		name, level string
		missing     bool
	}{
		{"absent", "", true},
		{"template slot", "**Nível:** leve | padrão | avançado\n", true},
		{"compound", "**Nível:** leve-padrão\n", true},
		{"unknown", "**Nível:** desconhecido\n", true},
		{"valid pt", "**Nível:** leve\n", false},
		{"valid en", "**Level:** advanced\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			seedRawCandidateSpec(t, repoDir, "F-0001", completeSections(tc.level+base))
			if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "t", State: domain.StateCandidate, Facets: []string{"code"}}); err != nil {
				t.Fatal(err)
			}
			imps, err := ApproveReadiness(repoDir, projDir, "F-0001")
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(imps, func(im ApproveImpediment) bool { return im.Code == ImpedimentLevelMissing })
			if (i >= 0) != tc.missing {
				t.Fatalf("level-missing listed = %v, want %v: %+v", i >= 0, tc.missing, imps)
			}
			if i >= 0 {
				if imps[i].Hard || !strings.Contains(imps[i].Message, "**Nível:** leve | padrão | avançado") {
					t.Fatalf("impediment = %+v, want soft with the pt-BR line", imps[i])
				}
			}
			err = CheckIncompleteCard(repoDir, projDir, "F-0001")
			if tc.missing != errors.Is(err, ErrIncompleteCard) {
				t.Fatalf("CheckIncompleteCard err = %v, want refusal = %v", err, tc.missing)
			}
			if tc.missing && !strings.Contains(err.Error(), ImpedimentLevelMissing) {
				t.Fatalf("refusal lacks %s: %v", ImpedimentLevelMissing, err)
			}
			if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil); err != nil {
				t.Fatalf("the shared core refused a soft impediment: %v", err)
			}
		})
	}
}

// F-0611 crit. 1: in an English backend the impediment teaches the English
// form of the line.
func TestApproveReadinessLevelMissingEnglish(t *testing.T) {
	// F-0611 crit. 1
	repoDir, _, _ := newFeatureBackend(t)
	p, err := store.LoadProject(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	p.DocsLanguage = string(doclang.EN)
	if err := store.SaveProject(repoDir, p); err != nil {
		t.Fatal(err)
	}
	seedRawCandidateSpec(t, repoDir, "F-0001", "# t\n\nA real problem.\n")
	imps, err := approveReadiness(repoDir, "F-0001", true)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(imps, func(im ApproveImpediment) bool { return im.Code == ImpedimentLevelMissing })
	if i < 0 || !strings.Contains(imps[i].Message, "**Level:** light | standard | advanced") || strings.Contains(imps[i].Message, "Nível") {
		t.Fatalf("readiness = %+v, want level-missing with the English form", imps)
	}
}

// F-0611 crit. 1: with no spec at all, only spec-missing is listed — there is
// no level line to ask for yet.
func TestApproveReadinessLevelMissingNotWithoutSpec(t *testing.T) {
	// F-0611 crit. 1
	repoDir, _, _ := newFeatureBackend(t)
	seedRawCandidateSpec(t, repoDir, "F-0001", "---\ncerne_id: F-0001\n---\n\n"+spectmpl.Stub("t"))
	imps, err := approveReadiness(repoDir, "F-0001", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, im := range imps {
		if im.Code == ImpedimentLevelMissing {
			t.Fatalf("level-missing listed over a missing spec: %+v", imps)
		}
	}
	if !slices.ContainsFunc(imps, func(im ApproveImpediment) bool { return im.Code == ImpedimentSpecMissing }) {
		t.Fatalf("readiness = %+v, want spec-missing", imps)
	}
}
