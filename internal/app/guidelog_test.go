package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// F-0666 crit. 5: the query log keeps a text with secrets redacted and cut at
// 300 characters, for every command; an ordinary query stays as typed.
func TestQueryLogRedactsAndCapsText(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	token := "ghp_" + "Abcdefghijklmnopqrstuvwxyz0123456789"
	RecordSessionQuery(dir, now, "s", "guide", "cli", "agent", "push failed with "+token, 0, nil)
	RecordSessionQuery(dir, now, "s", "search", "cli", "agent", strings.Repeat("a", 400), 0, nil)
	RecordSessionQuery(dir, now, "s", "search", "cli", "agent", "deploy no gitea", 0, nil)
	got := readQueries(dir)
	if len(got) != 3 {
		t.Fatalf("lines = %+v", got)
	}
	if !strings.Contains(got[0].Query, "[redacted]") || strings.Contains(got[0].Query, token) {
		t.Errorf("secret kept: %q", got[0].Query)
	}
	if n := len([]rune(got[1].Query)); n != 300 {
		t.Errorf("long query has %d characters, want 300", n)
	}
	if got[2].Query != "deploy no gitea" {
		t.Errorf("plain query changed: %q", got[2].Query)
	}
}

func rec(dir string, at time.Time, session, cmd, text string, n int) {
	var top []string
	if n > 0 {
		top = []string{"faq:Some section"}
	}
	RecordSessionQuery(dir, at, session, cmd, "cli", "agent", text, n, top)
}

// F-0666 crit. 2: the guide counts by command and among the most repeated, and
// a guide question with no section leaves top_no_result for guide_no_section.
func TestQueryUsageCountsGuideApart(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	since := now.AddDate(0, 0, -7)
	rec(dir, since.AddDate(0, 0, -2), "s", "guide", "zzqx helm", 0)
	for i := 0; i < 3; i++ {
		rec(dir, now.Add(-time.Duration(i)*time.Hour), "s", "guide", "como abrir um pr", 2)
	}
	rec(dir, now.Add(-4*time.Hour), "s", "guide", "zzqx helm", 0)
	rec(dir, now.Add(-5*time.Hour), "s", "guide", "zzqx helm", 0)
	rec(dir, now.Add(-6*time.Hour), "s", "guide", "plugh", 0)
	rec(dir, now.Add(-7*time.Hour), "s", "search", "deploy", 0)
	rec(dir, now.Add(-8*time.Hour), "s", "search", "deploy", 0)

	st := QueryUsage(dir, since)
	if st.Total != 8 || st.ByCommand["guide"] != 6 || st.ByCommand["search"] != 2 || st.NoResult != 5 {
		t.Fatalf("stats = %+v", st)
	}
	if len(st.Top) == 0 || st.Top[0].Query != "como abrir um pr" || st.Top[0].Count != 3 {
		t.Errorf("top = %+v", st.Top)
	}
	if len(st.TopNoResult) != 1 || st.TopNoResult[0].Query != "deploy" || st.TopNoResult[0].Count != 2 {
		t.Errorf("top_no_result = %+v", st.TopNoResult)
	}
	if len(st.GuideNoSection) != 2 || st.GuideNoSection[0].Query != "zzqx helm" || st.GuideNoSection[0].Count != 2 ||
		st.GuideNoSection[1].Query != "plugh" || st.GuideNoSection[1].Count != 1 {
		t.Errorf("guide_no_section = %+v", st.GuideNoSection)
	}
	b, _ := json.Marshal(QueryUsage(t.TempDir(), since))
	if !strings.Contains(string(b), `"guide_no_section":[]`) {
		t.Errorf("empty log: %s", b)
	}
}

// F-0666 crit. 4: cerne gaps lists only search and ask, and a guide question
// with results does not fill the gap of a search with the same text.
func TestGapsLeaveOutGuide(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	rec(dir, now.Add(-3*time.Hour), "s", "guide", "zzqx helm", 0)
	rec(dir, now.Add(-2*time.Hour), "s", "guide", "zzqx helm", 0)
	rec(dir, now.Add(-2*time.Hour), "s", "search", "deploy runbook", 0)
	r := Gaps(dir, now, 7)
	if len(r.Gaps) != 1 || r.Gaps[0].Query != "deploy runbook" {
		t.Fatalf("gaps = %+v", r.Gaps)
	}
	rec(dir, now.Add(-time.Hour), "s", "guide", "deploy runbook", 2)
	r = Gaps(dir, now, 7)
	if r.Filled != 0 || len(r.Gaps) != 1 {
		t.Fatalf("a guide hit filled the gap: %+v", r)
	}
}

// F-0666 crit. 4, 5: a guide question never reaches the dream summary, which
// is sent to a prompt and to the backend.
func TestBuildDreamPassLeavesOutGuideQuestions(t *testing.T) {
	root, projDir, cache := t.TempDir(), t.TempDir(), t.TempDir()
	dreamTranscript(t, root, projDir, "", "sess-main", 24*time.Hour, dreamSaid("hello there"))
	RecordSessionQuery(cache, dreamNow, "sess-main", "guide", "cli", "agent", "como mudo o estado de um card", 0, nil)
	RecordSessionQuery(cache, dreamNow, "sess-main", "search", "cli", "agent", "deploy runbook", 0, nil)
	pass, err := BuildDreamPass(cache, projDir, []string{root}, dreamNow, 7)
	if err != nil || len(pass.Sessions) != 1 {
		t.Fatalf("err %v, pass %+v", err, pass)
	}
	text := pass.Sessions[0].Text
	if !strings.Contains(text, "deploy runbook") || strings.Contains(text, "como mudo") {
		t.Fatalf("digest:\n%s", text)
	}
}

// F-0666 crit. 4: the unread searches and the synonym pairs read only search;
// a guide miss, hit and read change neither.
func TestUnreadAndSynonymsLeaveOutGuide(t *testing.T) {
	cache := t.TempDir()
	at := dreamNow.Add(-time.Hour)
	rec(cache, at, "s", "guide", "como mudo o estado", 0)
	rec(cache, at.Add(time.Minute), "s", "guide", "mover card", 2)
	RecordRead(cache, at.Add(2*time.Minute), "F-0001", "cli", "agent", "s")
	unread, outside, top := unreadSearches(cache, at.Add(-time.Hour), dreamNow)
	if unread != 0 || outside != 0 || len(top) != 0 {
		t.Errorf("unread = %d %d %+v", unread, outside, top)
	}
	if got := synonymPairs(cache, nil, at.Add(-time.Hour), nil); len(got) != 0 {
		t.Errorf("pairs = %+v", got)
	}
}

// askGuide records a guide question at sessNow-ago with its first section.
func askGuide(dir, sess, actor string, ago time.Duration, text, first string) {
	var top []string
	if first != "" {
		top = []string{first}
	}
	RecordSessionQuery(dir, sessNow.Add(-ago), sess, "guide", "cli", actor, text, len(top), top)
}

// F-0666 crit. 3: a guide question followed, in its session and within 10
// minutes, by a failed call of the agent; the failure counts for the last
// question before it.
func TestGuideUnhelpful(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	d := l.dir
	const move = "faq:How do I move a card…"
	// counts: twice, the second with another spelling
	askGuide(d, "A", "agent", 60*minute, "como mudo o estado de um card", move)
	l.rec("A", 57*minute, "feature", CallUnknownCommand, "move")
	askGuide(d, "A", "agent", 30*minute, "Como mudo o estado de um card", move)
	l.rec("A", 28*minute, "feature", CallUnknownCommand, "move")
	// counts for the second question only
	askGuide(d, "D", "agent", 50*minute, "primeira", "faq:One")
	askGuide(d, "D", "agent", 48*minute, "segunda", "faq:Two")
	l.rec("D", 47*minute, "show", CallBadArgs, "")
	// no section
	askGuide(d, "E", "agent", 40*minute, "zzqx", "")
	l.rec("E", 39*minute, "show", CallNotFound, "")
	// do not count
	askGuide(d, "B", "agent", 100*minute, "tarde", "faq:Late")
	l.rec("B", 89*minute, "show", CallNotFound, "") // 11 minutes
	askGuide(d, "C", "agent", 20*minute, "pendencia", "faq:C")
	l.rec("C", 19*minute, "lint", CallFindings, "")
	l.rec("C", 18*minute, "feature", CallHumanGate, "approve")
	askGuide(d, "F", "agent", 20*minute, "outra sessao", "faq:F")
	l.rec("G", 19*minute, "show", CallNotFound, "")
	askGuide(d, "", "agent", 20*minute, "sem sessao", "faq:N")
	l.rec("", 19*minute, "show", CallNotFound, "")
	askGuide(d, "H", "human", 20*minute, "pessoa", "faq:H")
	l.recAs("H", "agent", "cli", 19*minute, "show", CallNotFound, "")
	askGuide(d, "I", "agent", 10*24*time.Hour, "antiga", "faq:I")
	l.rec("I", 10*24*time.Hour-minute, "show", CallNotFound, "")

	st := CallUsage(d, sessNow.Add(-7*24*time.Hour))
	got := st.GuideUnhelpful
	if len(got) != 3 {
		t.Fatalf("guide_unhelpful = %+v", got)
	}
	a := got[0]
	if a.Query != "Como mudo o estado de um card" || a.First != move || a.Command != "feature" || a.Word != "move" ||
		a.Class != CallUnknownCommand || a.Count != 2 || !a.Last.Equal(sessNow.Add(-28*minute)) {
		t.Errorf("first = %+v", a)
	}
	rest := map[string]GuideMiss{got[1].Query: got[1], got[2].Query: got[2]}
	if m, ok := rest["segunda"]; !ok || m.First != "faq:Two" || m.Command != "show" || m.Class != CallBadArgs || m.Count != 1 {
		t.Errorf("segunda = %+v in %+v", m, got)
	}
	if m, ok := rest["zzqx"]; !ok || m.First != "" || m.Class != CallNotFound {
		t.Errorf("zzqx = %+v in %+v", m, got)
	}
	b, _ := json.Marshal(st)
	if !strings.Contains(string(b), `"guide_unhelpful"`) {
		t.Errorf("no guide_unhelpful key: %s", b)
	}
}

// F-0666 crit. 3: with no line that has a session the list is empty, and the
// item does not show.
func TestGuideUnhelpfulEmpty(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	askGuide(l.dir, "", "agent", 20*minute, "sem sessao", "faq:N")
	l.rec("", 19*minute, "show", CallNotFound, "")
	b, _ := json.Marshal(CallUsage(l.dir, sessNow.Add(-7*24*time.Hour)))
	if !strings.Contains(string(b), `"guide_unhelpful":[]`) {
		t.Fatalf("got %s", b)
	}
}

// F-0666 crit. 3: a failed call of a person in the session is not the agent's
// failure after its question.
func TestGuideUnhelpfulIgnoresHumanFailures(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	askGuide(l.dir, "A", "agent", 20*minute, "pergunta", "faq:One")
	l.recAs("A", "human", "cli", 18*minute, "show", CallNotFound, "")
	// guideUnhelpful itself, not CallUsage: the caller already keeps agent lines only
	got := guideUnhelpful(readQueries(l.dir), readCallLines(t, l.dir), sessNow.Add(-7*24*time.Hour))
	if len(got) != 0 {
		t.Fatalf("guide_unhelpful = %+v", got)
	}
}

// F-0666 crit. 3: every agent failure in the window of a question counts for
// it, each for one question only.
func TestGuideUnhelpfulPairsEveryFailureInTheWindow(t *testing.T) {
	l := sessLog{t, t.TempDir()}
	askGuide(l.dir, "A", "agent", 20*minute, "como mudo o estado", "faq:One")
	l.rec("A", 19*minute, "feature", CallUnknownCommand, "move")
	l.rec("A", 17*minute, "show", CallNotFound, "")
	got := CallUsage(l.dir, sessNow.Add(-7*24*time.Hour)).GuideUnhelpful
	if len(got) != 2 {
		t.Fatalf("guide_unhelpful = %+v", got)
	}
}
