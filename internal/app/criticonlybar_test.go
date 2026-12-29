package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gauntlet"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

const criticOnlyBar = "Barra: só o crítico (regra de gate, nada para pôr lado a lado)\n"

// The approve takes the form and owes no judge question; neither level advice
// about the Gauntlet's cost applies to it.
// F-0772 crit. 1
func TestApproveTakesCriticOnlyBar(t *testing.T) {
	for _, level := range []string{"leve", "padrão"} {
		t.Run(level, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			spec := strings.Replace(adviceSpec(level, strings.TrimSpace(criticOnlyBar)), "Pergunta ao juiz: qual decide melhor?\n", "", 1)
			seedCandidateSpec(t, repoDir, "F-0001", spec)
			for _, a := range ApproveAdvices(repoDir, projDir, "F-0001") {
				if a.Code == AdviceLightWithBar || a.Code == AdviceStandardWithoutBar {
					t.Errorf("advice %s: %s", a.Code, a.Message)
				}
			}
			if q, exempt, err := AcceptedJudgeQuestion(repoDir, "F-0001"); q != "" || exempt || err != nil {
				t.Errorf("accepted question = %q, exempt %v, %v; want none and not exempt", q, exempt, err)
			}
			out, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil)
			if err != nil {
				t.Fatalf("approve: %v", err)
			}
			if out.JudgeQuestion != "" || out.Bar != strings.TrimSpace(criticOnlyBar) {
				t.Errorf("bar %q, question %q", out.Bar, out.JudgeQuestion)
			}
		})
	}
}

// A task starts with a critic-only bar of its own or inherited from a parent
// whose spec asks for the critic only.
// F-0772 crit. 4
func TestStartTaskWithCriticOnlyBar(t *testing.T) {
	for name, bars := range map[string][2]string{
		"inherited": {criticOnlyBar, "Barra: herdada de E-0001\n"},
		"own":       {namedTaskBar, criticOnlyBar},
	} {
		t.Run(name, func(t *testing.T) {
			repoDir, projDir, _ := newFeatureBackend(t)
			seedWithSpec(t, repoDir, store.Feature{ID: "E-0001", State: domain.StateInDevelopment}, taskBody+bars[0])
			seedWithSpec(t, repoDir, store.Feature{ID: "T-0001", Parent: "E-0001", State: domain.StateApproved}, taskBody+bars[1])
			if _, err := TransitionFeature(repoDir, projDir, "T-0001", domain.ActionStart, "", "", nil); err != nil {
				t.Fatalf("start: %v", err)
			}
		})
	}
}

// complete refuses a critic-only card until a pass of the critic is recorded,
// by the command that records it, and asks for no section in the result.
// F-0772 crit. 2, 3
func TestCompleteCriticOnlyCard(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	spec := "# Spec\n\nConteúdo real da spec, sem critérios numerados.\n\n## Verificação\n\n" + criticOnlyBar
	seedCompletable(t, repoDir, spec, resultBody("", ""))
	_, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil)
	if !errors.Is(err, ErrResultIncomplete) || !strings.Contains(err.Error(), "cerne gauntlet critic F-0001 --pass 1") {
		t.Fatalf("err = %v, want ErrResultIncomplete naming the command", err)
	}
	if err := CheckResultRecord(repoDir, reload(t, repoDir, "F-0001"), project.GatesConfig{Gauntlet: "off"}); err != nil {
		t.Errorf("Gauntlet off charges nothing, got %v", err)
	}
	minors := 0
	if _, err := RecordCriticPass(repoDir, projDir, "F-0001", gauntlet.CriticPass{N: 1, Minors: &minors}); err != nil {
		t.Fatalf("RecordCriticPass: %v", err)
	}
	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionComplete, "", "", nil); err != nil {
		t.Fatalf("complete with a recorded pass: %v", err)
	}
}
