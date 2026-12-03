package app

import (
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/store"
)

// questionsSpec is a spec approved with two open questions: #1 lists options
// (the recommended one first), #2 lists none.
const questionsSpec = "---\ncerne_id: F-0001\n---\n\n# Spec\n\n" +
	"Modo: [ESCLARECER: sincrona ou assincrona? | assincrona | sincrona (recomendada)]\n\n" +
	"Formato: [ESCLARECER: qual formato?]\n" + testBarTail

// approvedWithQuestions approves F-0001 over spec with its questions open —
// the approve the CLI allows with --force and the UI with a warning.
func approvedWithQuestions(t *testing.T, spec string) (repoDir, projDir string) {
	t.Helper()
	repoDir, projDir, _ = newFeatureBackend(t)
	seedCandidateSpec(t, repoDir, "F-0001", spec)
	if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil); err != nil {
		t.Fatalf("approve: %v", err)
	}
	return repoDir, projDir
}

// approvalStale is the one fact every surface reads (lint.SpecChangedAfterApproval).
func approvalStale(t *testing.T, repoDir string) bool {
	t.Helper()
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	changed, _, _ := lint.SpecChangedAfterApproval(repoDir, f)
	return changed
}

func approvedCopy(t *testing.T, repoDir string) string {
	t.Helper()
	data, err := os.ReadFile(store.ApprovedSpecPath(repoDir, "F-0001"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func openClarification(t *testing.T, repoDir string, n int) OpenClarification {
	t.Helper()
	items, err := ListClarifications(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range items {
		if c.Index == n {
			return c
		}
	}
	t.Fatalf("no open clarification #%d in %+v", n, items)
	return OpenClarification{}
}

// TestClarifyListedAnswerKeepsApproval: an answer that is one of the options
// the approver saw — the text --pick writes, the same text typed, the text
// with its recommended suffix, or the UI's anchored answer — keeps the
// approval, and the spec and its approved copy change in one commit.
func TestClarifyListedAnswerKeepsApproval(t *testing.T) { // F-0556 crit. 1
	cases := []struct {
		name   string
		answer func(repoDir, projDir string) (Answered, error)
	}{
		{"pick writes the option text", func(r, p string) (Answered, error) {
			return AnswerClarification(r, p, "F-0001", 1, "", "sincrona")
		}},
		{"answer typed equal to an option", func(r, p string) (Answered, error) {
			return AnswerClarification(r, p, "F-0001", 1, "", "assincrona")
		}},
		{"answer typed with the recommended suffix", func(r, p string) (Answered, error) {
			return AnswerClarification(r, p, "F-0001", 1, "", "sincrona (recomendada)")
		}},
		{"the UI's anchored answer", func(r, p string) (Answered, error) {
			c := openClarification(t, r, 1)
			return AnswerClarificationAt(r, p, "F-0001", c.Doc, c.Offset, c.Raw, "assincrona")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repoDir, projDir := approvedWithQuestions(t, questionsSpec)
			ans, err := tc.answer(repoDir, projDir)
			if err != nil {
				t.Fatalf("answer: %v", err)
			}
			if ans.Approval != ApprovalKept {
				t.Errorf("Approval = %q, want %q", ans.Approval, ApprovalKept)
			}
			if approvalStale(t, repoDir) {
				t.Fatalf("a listed option staled the approval; copy:\n%s", approvedCopy(t, repoDir))
			}
			if !strings.Contains(approvedCopy(t, repoDir), "[ESCLARECIDO: sincrona ou assincrona? → ") {
				t.Errorf("approved copy does not carry the choice:\n%s", approvedCopy(t, repoDir))
			}
			files := gitOut(t, repoDir, "show", "--name-only", "--format=", "HEAD")
			for _, want := range []string{"content/features/F-0001/spec.md", "content/approved/F-0001/spec.md"} {
				if !strings.Contains(files, want) {
					t.Errorf("the answer's commit does not carry %s: %q", want, files)
				}
			}
		})
	}
}

// assertStaleUntouched checks an answer that must stale the approval: the
// outcome says so and the approved copy is the one the approve kept.
func assertStaleUntouched(t *testing.T, repoDir string, ans Answered, before string) {
	t.Helper()
	if ans.Approval != ApprovalStale {
		t.Errorf("Approval = %q, want %q", ans.Approval, ApprovalStale)
	}
	if !approvalStale(t, repoDir) {
		t.Errorf("approval still valid, want stale")
	}
	if got := approvedCopy(t, repoDir); got != before {
		t.Errorf("approved copy changed:\n%s\nwant:\n%s", got, before)
	}
}

// TestClarifyFreeTextAnswerStalesApproval: a text that is not one of the
// listed options stales the approval, as before F-0556 — even one that only
// starts like an option.
func TestClarifyFreeTextAnswerStalesApproval(t *testing.T) { // F-0556 crit. 2
	for _, answer := range []string{"sincrona com fila", "Sincrona", "sincrona ou assincrona?"} {
		t.Run(answer, func(t *testing.T) {
			repoDir, projDir := approvedWithQuestions(t, questionsSpec)
			before := approvedCopy(t, repoDir)
			ans, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", answer)
			if err != nil {
				t.Fatalf("answer: %v", err)
			}
			assertStaleUntouched(t, repoDir, ans, before)
		})
	}
}

// TestClarifyAnswerWithoutOptionsStalesApproval: a marker that lists no
// options offers no choice the approver saw, so any answer stales.
func TestClarifyAnswerWithoutOptionsStalesApproval(t *testing.T) { // F-0556 crit. 3
	repoDir, projDir := approvedWithQuestions(t, questionsSpec)
	before := approvedCopy(t, repoDir)
	ans, err := AnswerClarification(repoDir, projDir, "F-0001", 2, "", "json")
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	assertStaleUntouched(t, repoDir, ans, before)
}

// TestClarifyAnswerNeverRenewsStaleApproval: an approval already stale stays
// stale whatever the answer — the copy is not touched.
func TestClarifyAnswerNeverRenewsStaleApproval(t *testing.T) { // F-0556 crit. 4
	repoDir, projDir := approvedWithQuestions(t, questionsSpec)
	before := approvedCopy(t, repoDir)
	if _, err := AnswerClarification(repoDir, projDir, "F-0001", 2, "", "json"); err != nil {
		t.Fatalf("free answer: %v", err)
	}
	ans, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona")
	if err != nil {
		t.Fatalf("listed answer: %v", err)
	}
	assertStaleUntouched(t, repoDir, ans, before)

	// A stale spec the answer would make equal to the rewritten copy: approved
	// as "open, resolved", edited to "resolved, open". Answering the open one
	// turns both into "resolved, resolved" — only the check made before the
	// write keeps this from renewing the approval.
	t.Run("an answer that would hide the stale edit", func(t *testing.T) {
		const open, done = "[ESCLARECER: modo? | a | b]", "[ESCLARECIDO: modo? → a]"
		swapped := "---\ncerne_id: F-0001\n---\n\n# Spec\n\nModo: " + open + " " + done + "\n" + testBarTail
		repoDir, projDir := approvedWithQuestions(t, swapped)
		before := approvedCopy(t, repoDir)
		spec, _ := os.ReadFile(FeatureDocPath(repoDir, "F-0001", "spec.md"))
		edited := strings.Replace(string(spec), open+" "+done, done+" "+open, 1)
		if err := SaveFeatureDoc(repoDir, projDir, "F-0001", "spec", edited); err != nil {
			t.Fatal(err)
		}
		ans, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "a")
		if err != nil {
			t.Fatalf("answer: %v", err)
		}
		assertStaleUntouched(t, repoDir, ans, before)
	})
}

// TestClarifySpecEditedElsewhereStalesApproval: a change outside the answered
// marker stales the approval, before the answer or after it.
func TestClarifySpecEditedElsewhereStalesApproval(t *testing.T) { // F-0556 crit. 5
	t.Run("edited before the answer", func(t *testing.T) {
		repoDir, projDir := approvedWithQuestions(t, questionsSpec)
		before := approvedCopy(t, repoDir)
		spec, _ := os.ReadFile(FeatureDocPath(repoDir, "F-0001", "spec.md"))
		if err := SaveFeatureDoc(repoDir, projDir, "F-0001", "spec", string(spec)+"\nCritério novo.\n"); err != nil {
			t.Fatal(err)
		}
		ans, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona")
		if err != nil {
			t.Fatalf("answer: %v", err)
		}
		assertStaleUntouched(t, repoDir, ans, before)
	})
	t.Run("edited after the answer", func(t *testing.T) {
		repoDir, projDir := approvedWithQuestions(t, questionsSpec)
		if _, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona"); err != nil {
			t.Fatalf("answer: %v", err)
		}
		spec, _ := os.ReadFile(FeatureDocPath(repoDir, "F-0001", "spec.md"))
		if err := SaveFeatureDoc(repoDir, projDir, "F-0001", "spec", string(spec)+"\nCritério novo.\n"); err != nil {
			t.Fatal(err)
		}
		if !approvalStale(t, repoDir) {
			t.Fatal("an edit after a listed answer left the approval valid")
		}
	})
}

// TestClarifyListedAnswerConservativeCopy: when the answered marker is not in
// the approved copy exactly once, the copy is left alone and the approval
// stales — the behaviour before F-0556, never a guess.
func TestClarifyListedAnswerConservativeCopy(t *testing.T) { // F-0556 crit. 1, 5
	t.Run("marker twice", func(t *testing.T) {
		twice := strings.Replace(questionsSpec, "Formato: [ESCLARECER: qual formato?]",
			"Outra vez: [ESCLARECER: sincrona ou assincrona? | assincrona | sincrona (recomendada)]", 1)
		repoDir, projDir := approvedWithQuestions(t, twice)
		before := approvedCopy(t, repoDir)
		ans, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona")
		if err != nil {
			t.Fatalf("answer: %v", err)
		}
		assertStaleUntouched(t, repoDir, ans, before)
	})
	t.Run("marker written otherwise in the copy", func(t *testing.T) {
		multi := strings.Replace(questionsSpec, "ou assincrona? | assincrona", "ou assincrona? |\nassincrona", 1)
		repoDir, projDir := approvedWithQuestions(t, multi)
		// The same content, CRLF: still a valid approval, but the marker's
		// raw text differs from the spec's, so the copy is not found.
		crlf := strings.ReplaceAll(approvedCopy(t, repoDir), "\n", "\r\n")
		if err := os.WriteFile(store.ApprovedSpecPath(repoDir, "F-0001"), []byte(crlf), 0o644); err != nil {
			t.Fatal(err)
		}
		commitBackend(t, repoDir)
		if approvalStale(t, repoDir) {
			t.Fatal("fixture: a CRLF copy must still be a valid approval")
		}
		ans, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona")
		if err != nil {
			t.Fatalf("answer: %v", err)
		}
		assertStaleUntouched(t, repoDir, ans, crlf)
	})
}

// TestClarifyApprovalOutcomeOnlyForApprovedSpec: the outcome exists only where
// an approval does — an approved feature's spec. A plan answer, a candidate's
// answer and a note's answer report none, and no copy is written.
func TestClarifyApprovalOutcomeOnlyForApprovedSpec(t *testing.T) { // F-0556 crit. 7
	repoDir, projDir := approvedWithQuestions(t, questionsSpec)
	before := approvedCopy(t, repoDir)
	writeFeatureDoc(t, repoDir, "F-0001", "plan.md", "---\ncerne_id: F-0001\n---\n\n# Plano\n\n[ESCLARECER: qual fila? | redis | nats]\n")
	commitBackend(t, repoDir)
	ans, err := AnswerClarification(repoDir, projDir, "F-0001", 3, "", "redis")
	if err != nil {
		t.Fatalf("plan answer: %v", err)
	}
	if ans.Approval != "" || approvedCopy(t, repoDir) != before {
		t.Errorf("plan answer: Approval = %q, copy changed = %v; want none", ans.Approval, approvedCopy(t, repoDir) != before)
	}

	candDir, candProj, _ := newFeatureBackend(t)
	seedCandidateSpec(t, candDir, "F-0001", questionsSpec)
	ans, err = AnswerClarification(candDir, candProj, "F-0001", 1, "", "sincrona")
	if err != nil {
		t.Fatalf("candidate answer: %v", err)
	}
	if ans.Approval != "" {
		t.Errorf("candidate: Approval = %q, want none", ans.Approval)
	}
	if _, err := os.Stat(store.ApprovedSpecPath(candDir, "F-0001")); err == nil {
		t.Error("candidate: an answer wrote an approved copy")
	}
}

// TestClarifyCorrectFollowsListedRule: a correction of an answer is held to
// the same rule. The resolved marker no longer lists the options, so the
// listed answer's edit event records them; a correction to another of them
// keeps the approval, free text stales it.
func TestClarifyCorrectFollowsListedRule(t *testing.T) { // F-0556 crit. 6
	t.Run("listed answer records the marker and its options", func(t *testing.T) {
		repoDir, projDir := approvedWithQuestions(t, questionsSpec)
		if _, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona"); err != nil {
			t.Fatal(err)
		}
		evs, _ := store.ReadEvents(repoDir)
		last := evs[len(evs)-1]
		if last.Type != "feature.doc_edited" || last.Payload["doc"] != "spec" ||
			last.Payload["clarify_marker"] != "[ESCLARECIDO: sincrona ou assincrona? → sincrona]" ||
			last.Payload["clarify_options"] != `["assincrona","sincrona"]` {
			t.Fatalf("last event = %s %v, want the spec edit recording the marker and its options", last.Type, last.Payload)
		}
	})
	t.Run("to another listed option, twice", func(t *testing.T) {
		repoDir, projDir := approvedWithQuestions(t, questionsSpec)
		if _, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona"); err != nil {
			t.Fatal(err)
		}
		ans, err := CorrectClarification(repoDir, projDir, "F-0001", 1, "assincrona")
		if err != nil {
			t.Fatalf("correct: %v", err)
		}
		if ans.Approval != ApprovalKept || approvalStale(t, repoDir) {
			t.Fatalf("Approval = %q, stale = %v; want kept", ans.Approval, approvalStale(t, repoDir))
		}
		c := openResolved(t, repoDir, 1)
		ans, err = CorrectClarificationAt(repoDir, projDir, "F-0001", c.Doc, c.Offset, c.Raw, "sincrona (recomendada)")
		if err != nil {
			t.Fatalf("second correct: %v", err)
		}
		if ans.Approval != ApprovalKept || approvalStale(t, repoDir) {
			t.Fatalf("second correction: Approval = %q, stale = %v; want kept", ans.Approval, approvalStale(t, repoDir))
		}
		if !strings.Contains(approvedCopy(t, repoDir), "→ sincrona → assincrona → sincrona (recomendada)]") {
			t.Errorf("approved copy does not carry the trail:\n%s", approvedCopy(t, repoDir))
		}
	})
	t.Run("to free text", func(t *testing.T) {
		repoDir, projDir := approvedWithQuestions(t, questionsSpec)
		if _, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona"); err != nil {
			t.Fatal(err)
		}
		before := approvedCopy(t, repoDir)
		ans, err := CorrectClarification(repoDir, projDir, "F-0001", 1, "sincrona com fila")
		if err != nil {
			t.Fatalf("correct: %v", err)
		}
		assertStaleUntouched(t, repoDir, ans, before)
	})
	t.Run("answered before the approve: no record", func(t *testing.T) {
		resolved := strings.Replace(questionsSpec, "[ESCLARECER: sincrona ou assincrona? | assincrona | sincrona (recomendada)]",
			"[ESCLARECIDO: sincrona ou assincrona? → sincrona]", 1)
		repoDir, projDir := approvedWithQuestions(t, resolved)
		before := approvedCopy(t, repoDir)
		ans, err := CorrectClarification(repoDir, projDir, "F-0001", 1, "assincrona")
		if err != nil {
			t.Fatalf("correct: %v", err)
		}
		assertStaleUntouched(t, repoDir, ans, before)
	})
	t.Run("a record from before a re-approve does not count", func(t *testing.T) {
		repoDir, projDir := approvedWithQuestions(t, questionsSpec)
		if _, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "sincrona"); err != nil {
			t.Fatal(err)
		}
		if _, err := AnswerClarification(repoDir, projDir, "F-0001", 1, "", "json"); err != nil { // #2 is now #1
			t.Fatal(err)
		}
		if _, err := TransitionFeature(repoDir, projDir, "F-0001", domain.ActionApprove, "", "", nil); err != nil {
			t.Fatalf("re-approve: %v", err)
		}
		before := approvedCopy(t, repoDir)
		ans, err := CorrectClarification(repoDir, projDir, "F-0001", 1, "assincrona")
		if err != nil {
			t.Fatalf("correct: %v", err)
		}
		assertStaleUntouched(t, repoDir, ans, before)
	})
}

func openResolved(t *testing.T, repoDir string, n int) OpenClarification {
	t.Helper()
	items, err := ListResolvedClarifications(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range items {
		if c.Index == n {
			return c
		}
	}
	t.Fatalf("no resolved clarification #%d in %+v", n, items)
	return OpenClarification{}
}
