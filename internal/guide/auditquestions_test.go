package guide_test

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/henriquesakata/cerne/internal/cli"
	"github.com/henriquesakata/cerne/internal/guide"
)

// auditQuestion is one line of testdata/audit_questions.tsv: a question a
// fresh agent asked in the F-0583 audits and the rank-1 entry it should get.
type auditQuestion struct {
	question, source, title string
	knownLoss               bool // "~": left rank 1 under the F-0584 ranking, listed in its result
}

func readAuditQuestions(t *testing.T) []auditQuestion {
	t.Helper()
	f, err := os.Open("testdata/audit_questions.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []auditQuestion
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		loss := strings.HasPrefix(line, "~")
		p := strings.Split(strings.TrimPrefix(line, "~"), "\t")
		if len(p) != 3 {
			t.Fatalf("malformed line %q", line)
		}
		out = append(out, auditQuestion{p[0], p[1], p[2], loss})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// F-0584 crit. 6: every question of the F-0583 audits keeps its accepted entry
// at rank 1, so an FAQ edit (or a ranking change) that takes another question's
// place fails here, naming the question, the entry it expects and the one that
// took its place. Known losses ("~") are not charged.
// F-0653 crit. 1, 2
// F-0691 crit. 6: the question about where a delivered card's rework shows keeps its entry at rank 1.
// F-0685 crit. 8: the question about a card's tools and the volume they returned keeps its entry at rank 1.
// F-0678 crit. 12: the question an agent asks after forgetting a card in its
// handoff is one of the audit lines, so the entry that answers it keeps rank 1.
// F-0692 crit. 7: "how do I know whether the agent uses the notes it receives" is an
// audit line, so the entry that explains the use measure keeps rank 1.
// F-0716 crit. 7: "why is my feature not on the wiki page" is an audit line, so
// the entry that gives the ceiling, the order and what to do keeps rank 1.
// F-0783 crit. 6: the questions about many notes without a condition are audit
// lines, so the entry that points to the pass keeps rank 1.
func TestAuditQuestionsKeepRankOne(t *testing.T) {
	qs := readAuditQuestions(t)
	if len(qs) < 800 {
		t.Fatalf("only %d audit questions; the file lost lines", len(qs))
	}
	corpus := guide.Corpus(cli.Root())
	misses := make([]string, len(qs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < runtime.NumCPU(); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				q := qs[i]
				if q.knownLoss {
					continue
				}
				got := guide.Search(corpus, q.question, 1)
				if len(got) == 1 && got[0].Source == q.source && strings.HasPrefix(got[0].Title, q.title) {
					continue
				}
				took := "nothing"
				if len(got) == 1 {
					took = fmt.Sprintf("[%s] %.60s", got[0].Source, got[0].Title)
				}
				misses[i] = fmt.Sprintf("%q\n    want [%s] %s\n    got  %s", q.question, q.source, q.title, took)
			}
		}()
	}
	for i := range qs {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	var lost []string
	for _, m := range misses {
		if m != "" {
			lost = append(lost, m)
		}
	}
	if len(lost) > 0 {
		t.Errorf("%d of %d audit questions left rank 1:\n%s", len(lost), len(qs), strings.Join(lost, "\n"))
	}
}

func TestMaskQuestionRanksFirst(t *testing.T) { // F-0609 crit. 9
	got := guide.Search(guide.Corpus(cli.Root()), "how do I keep the project name and side labels out of the blind judge's files?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "--mask") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

func TestInstructionTextQuestionRanksFirst(t *testing.T) { // F-0623 crit. 8
	got := guide.Search(guide.Corpus(cli.Root()), "how does cerne treat a fetched web reference whose text tries to give orders to the agent", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "instruction-in-content") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

// F-0632 crit. 9: the question about the review comments of merged PRs gets
// the entry that teaches dream.review_feedback in first place (the question is
// also pinned in audit_questions.tsv).
func TestReviewFeedbackQuestionRanksTheEntryFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I make cerne learn from what repeats in the review comments of merged PRs", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I make cerne learn from what repeats in the review comments of merged PRs?") ||
		!strings.Contains(got[0].Text, "dream.review_feedback") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

// F-0633 crit. 8: the question about patterns across the sessions of several
// machines gets the entry that teaches dream.share_digests in first place
// (the question is also pinned in audit_questions.tsv).
func TestShareDigestsQuestionRanksTheEntryFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I gather the patterns of the sessions of several machines", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I gather the patterns of the sessions of several machines?") ||
		!strings.Contains(got[0].Text, "dream.share_digests") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

// F-0654 crit. 6: the question about probing only some Copilot capabilities
// gets the entry that teaches the partial run in first place (the question is
// also pinned in audit_questions.tsv).
func TestPartialProbeQuestionRanksFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I record a Copilot probe of only some capabilities, on another version", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I record a Copilot probe of only some capabilities") ||
		!strings.Contains(got[0].Text, `"partial": true`) {
		t.Fatalf("rank 1 = %+v", got)
	}
}

// F-0679 crit. 9: the question about a handoff's old next step gets the entry
// that teaches the history block and --rev in first place (the question is also
// pinned in audit_questions.tsv).
func TestHandoffHistoryQuestionRanksFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "what was the old next step of a handoff before someone amended it?", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "Handoff history: who edited an HO- and when") ||
		!strings.Contains(got[0].Text, "--rev N") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

func TestCerneFrictionQuestionRanksFirst(t *testing.T) { // F-0689 crit. 7
	got := guide.Search(guide.Corpus(cli.Root()), "que comandos do cerne mais falharam num card?", 1)
	if len(got) != 1 || !strings.Contains(got[0].Text, "failed_by_command") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

// F-0725 crit. 9: how to retire a note gets, in first place, the entry that
// names --dry-run (the question is also pinned in audit_questions.tsv).
func TestRetireNoteQuestionRanksFirst(t *testing.T) {
	got := guide.Search(guide.Corpus(cli.Root()), "how do I retire a note", 1)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I retire a note?") ||
		!strings.Contains(got[0].Text, "--dry-run") {
		t.Fatalf("rank 1 = %+v", got)
	}
}

// F-0786 crit. 9: the question about a hollow dot in the spend chart gets the
// Dashboard entry in first place (both wordings are also pinned in
// audit_questions.tsv).
func TestHollowDotQuestionRanksFirst(t *testing.T) {
	for _, q := range []string{"por que o ponto de uma semana está vazado no gráfico de consumo", "why is a week's dot hollow in the spend chart"} {
		got := guide.Search(guide.Corpus(cli.Root()), q, 1)
		if len(got) != 1 || !strings.HasPrefix(got[0].Title, "How do I see at a glance whether the project is getting") ||
			!strings.Contains(got[0].Text, "hollow dot") {
			t.Fatalf("%q: rank 1 = %+v", q, got)
		}
	}
}
