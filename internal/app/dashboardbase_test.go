package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/stats"
	"github.com/henriquesakata/cerne/internal/store"
)

// knowledgeBase is a backend with its machine logs beside it, as in the cache.
type knowledgeBase struct {
	t           *testing.T
	cache, repo string
	proj        string
}

func newKnowledgeBase(t *testing.T) knowledgeBase {
	t.Helper()
	cache := t.TempDir()
	repo := filepath.Join(cache, "repo")
	if err := store.InitLayout(repo, store.Project{Name: "Demo"}); err != nil {
		t.Fatalf("InitLayout: %v", err)
	}
	return knowledgeBase{t: t, cache: cache, repo: repo, proj: dashProject(t, "features.enabled", "false")}
}

func (k knowledgeBase) ok(err error) {
	k.t.Helper()
	if err != nil {
		k.t.Fatal(err)
	}
}

func (k knowledgeBase) report(days int) DashboardReport {
	k.t.Helper()
	rep, err := Dashboard(k.repo, k.proj, dashNow, days)
	k.ok(err)
	if rep.Base == nil || rep.Cards != nil {
		k.t.Fatalf("base = %v, cards = %v", rep.Base, rep.Cards)
	}
	return rep
}

// note saves a note made at at, with its created event.
func (k knowledgeBase) note(id string, at time.Time, state domain.NoteState, byAgent bool, components ...string) {
	k.t.Helper()
	k.ok(store.SaveNote(k.repo, store.Note{ID: id, Title: "Note " + id, State: state, ByAgent: byAgent, Components: components, CreatedAt: at}))
	dashEvent(k.t, k.repo, id, "note.created", at)
}

func (k knowledgeBase) work(id string, state domain.WorkState, ended time.Time, weighted float64, refs ...string) {
	k.t.Helper()
	w := store.Work{ID: id, Title: "Work " + id, State: state, Refs: refs, CreatedAt: ended.Add(-time.Hour), UpdatedAt: ended}
	if weighted > 0 {
		w.Cost = &store.WorkCost{Weighted: weighted, MeasuredAt: ended}
	}
	k.ok(store.SaveWork(k.repo, w))
}

func (k knowledgeBase) search(at time.Time, actor, session, text string, results int, top ...string) {
	RecordSessionQuery(k.cache, at, session, "search", "cli", actor, text, results, top)
}

// F-0708 crit. 17, 25, 26
func TestDashboardOfAKnowledgeBase(t *testing.T) {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(3, 2, 12), domain.NoteActive, false, "billing")
	k.note("N-0002", dashAt(4, 25, 12), domain.NoteActive, false, "billing", "queue")
	k.note("N-0003", dashAt(5, 4, 12), domain.NoteActive, false, "billing")
	k.note("N-0004", dashAt(5, 4, 13), domain.NoteSuperseded, false, "billing")
	k.ok(store.SaveReference(k.repo, store.Reference{ID: "R-0001", State: domain.ReferenceCurrent, Components: []string{"queue"}, CreatedAt: dashAt(5, 5, 9)}))
	dashEvent(t, k.repo, "R-0001", "reference.created", dashAt(5, 5, 9))
	k.ok(store.SaveReference(k.repo, store.Reference{ID: "R-0002", State: domain.ReferenceObsolete, CreatedAt: dashAt(3, 2, 12)}))
	k.ok(store.SaveDecision(k.repo, store.Decision{ID: "D-0001", State: domain.DecisionActive, CreatedAt: dashAt(3, 2, 12)}))
	k.ok(store.SaveRunbook(k.repo, store.Runbook{ID: "RB-0001", State: domain.RunbookActive, CreatedAt: dashAt(3, 2, 12)}))
	k.ok(store.SaveResearch(k.repo, store.Research{ID: "Q-0001", CreatedAt: dashAt(3, 2, 12)}))
	k.work("W-0001", domain.WorkDone, dashAt(4, 24, 12), 0)
	k.work("W-0002", domain.WorkDone, dashAt(5, 4, 12), 0)
	k.work("W-0003", domain.WorkAbandoned, dashAt(5, 5, 12), 0, "F-0001") // every closed work counts
	k.work("W-0004", domain.WorkActive, dashAt(5, 5, 12), 0)
	// Searches: the log begins before the previous period.
	k.search(dashAt(4, 1, 9), "agent", "", "old", 0)
	k.search(dashAt(4, 24, 9), "agent", "s0", "queue retry", 1, "N-0002")
	k.search(dashAt(5, 4, 9), "agent", "s1", "billing", 1, "N-0001")
	RecordRead(k.cache, dashAt(5, 4, 9).Add(time.Minute), "N-0001", "cli", "agent", "s1")
	k.search(dashAt(5, 4, 10), "agent", "s2", "nothing here", 0)
	k.search(dashAt(5, 4, 11), "human", "s3", "billing", 1, "N-0001")

	rep := k.report(7)
	if rep.MinSample != 8 || rep.Bucket != "week" {
		t.Errorf("min_sample %d, bucket %q", rep.MinSample, rep.Bucket)
	}
	indicator(t, rep, "new_knowledge", "3", "1", 3, "1")
	indicator(t, rep, "searches", "2", "1", 2, "1")
	indicator(t, rep, "search_read_share", "0.33", "0", 3, "1")
	indicator(t, rep, "works_closed", "2", "1", 2, "1")
	if _, ok := rep.Indicators["work_spend"]; ok || len(rep.Indicators) != 4 {
		t.Errorf("indicators = %v", rep.Indicators)
	}
	b := rep.Base
	if b.LiveTotal != 7 {
		t.Errorf("live = %d", b.LiveTotal)
	}
	want := DashboardColumn{Start: "2026-05-04", Total: 3, Parts: map[string]float64{"note": 2, "reference": 1}}
	if len(b.Created) != 8 || !reflect.DeepEqual(b.Created[7], want) {
		t.Errorf("created = %+v", b.Created)
	}
	want = DashboardColumn{Start: "2026-05-04", Total: 2, Parts: map[string]float64{"work": 2}}
	if len(b.ClosedWorks) != 8 || !reflect.DeepEqual(b.ClosedWorks[7], want) {
		t.Errorf("closed works = %+v", b.ClosedWorks)
	}
	if w := []DashboardTheme{{"billing", 3, 1}, {"queue", 2, 1}}; !reflect.DeepEqual(b.Themes, w) {
		t.Errorf("themes = %+v", b.Themes)
	}
	if w := []DashboardKind{{"note", 3}, {"decision", 1}, {"reference", 1}, {"research", 1}, {"runbook", 1}}; !reflect.DeepEqual(b.Kinds, w) {
		t.Errorf("kinds = %+v", b.Kinds)
	}
	// Under the minimum of each block, the block is empty.
	if b.Searches != nil || len(b.WorkSpend)+len(b.TopWorks)+len(b.Changes) != 0 {
		t.Errorf("searches %+v, work spend %+v", b.Searches, b.WorkSpend)
	}
}

// F-0708 crit. 25
func TestDashboardSearchLogStartedLaterHasNoPrevious(t *testing.T) {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(3, 2, 12), domain.NoteActive, false)
	indicator(t, k.report(7), "searches", "0", "null", 0, "null") // no log at all
	k.search(dashAt(4, 24, 9), "agent", "s0", "queue", 0)         // after the previous period began
	rep := k.report(7)
	indicator(t, rep, "searches", "0", "null", 0, "null")
	indicator(t, rep, "search_read_share", "null", "null", 0, "null")
	indicator(t, rep, "new_knowledge", "0", "0", 0, "0") // the event log is older
}

// F-0708 crit. 27
func TestDashboardAgentBlocks(t *testing.T) {
	k := newKnowledgeBase(t)
	k.note("N-0001", dashAt(3, 2, 12), domain.NoteActive, false)
	for i := range 7 {
		k.search(dashAt(5, 4, i), "agent", "s", fmt.Sprintf("q%d", i), 0)
	}
	k.search(dashAt(5, 4, 8), "agent", "s", "q0", 0)
	for i := range 6 {
		id := fmt.Sprintf("N-%04d", i+2)
		k.note(id, dashAt(3, 2, 12), domain.NoteActive, false)
		for range 6 - i {
			RecordNoteDeliveries(k.cache, dashAt(5, 4, 9), "hook", "", "s", []string{id})
		}
	}
	RecordNoteUse(k.cache, "N-0002", "s", dashAt(5, 4, 10))
	k.work("W-0001", domain.WorkDone, dashAt(5, 4, 12), 100)
	k.work("W-0002", domain.WorkDone, dashAt(5, 5, 12), 300)
	k.work("W-0003", domain.WorkDone, dashAt(4, 24, 12), 50)
	k.work("W-0004", domain.WorkDone, dashAt(5, 5, 13), 999, "F-0001") // its cost is the card's
	k.ok(store.SaveDecision(k.repo, store.Decision{ID: "D-0001", Title: "Change", State: domain.DecisionActive,
		Facets: []string{"process"}, Components: []string{"metric"}, CreatedAt: dashAt(5, 1, 0)}))
	RecordToolCalls(k.cache, dashAt(5, 4, 9), "s", []cost.ToolCall{
		{Agent: "main", Tool: "Bash", At: dashAt(5, 4, 9), Failed: true}, {Agent: "main", Tool: "Read", At: dashAt(5, 4, 9)}})
	for i := range 6 {
		for range i + 1 {
			RecordSkillCall(k.cache, dashAt(5, 4, 9), "s", fmt.Sprintf("skill-%d", i))
		}
	}
	rep := k.report(7)
	b := rep.Base
	// 8 searches: what they led to is shown.
	if b.Searches == nil || b.Searches.Total != 8 || b.Searches.NoResult != 8 {
		t.Errorf("searches = %+v", b.Searches)
	}
	if len(b.Notes) != 5 || b.Notes[0].ID != "N-0002" || b.Notes[0].Count != 6 || b.Notes[0].Used != 1 || b.UseSince == nil {
		t.Errorf("notes = %+v since %v", b.Notes, b.UseSince)
	}
	indicator(t, rep, "work_spend", "400", "50", 2, "1")
	if w := []DashboardItem{{"W-0002", "Work W-0002", 300}, {"W-0001", "Work W-0001", 100}}; !reflect.DeepEqual(b.TopWorks, w) {
		t.Errorf("top works = %+v", b.TopWorks)
	}
	if len(b.WorkSpend) != 8 || b.WorkSpend[7].Total != 400 || b.WorkSpend[5].Total != 50 {
		t.Errorf("work spend = %+v", b.WorkSpend)
	}
	if w := []stats.Marker{{ID: "D-0001", Title: "Change", At: dashAt(5, 1, 0)}}; !reflect.DeepEqual(b.Changes, w) {
		t.Errorf("changes = %+v", b.Changes)
	}
	if w := []DashboardAgent{{"main", 2, 1}}; !reflect.DeepEqual(b.Agents, w) {
		t.Errorf("agents = %+v", b.Agents)
	}
	if len(b.Skills) != 5 || b.Skills[0] != (DashboardSkill{"skill-5", 6}) || b.Skills[4].Name != "skill-1" {
		t.Errorf("skills = %+v", b.Skills)
	}
	if len(b.Gaps) != 5 || b.Gaps[0].Query != "q0" || b.Gaps[0].Count != 2 || b.Attention.Unanswered != 7 {
		t.Errorf("gaps = %+v, unanswered %d", b.Gaps, b.Attention.Unanswered)
	}
}

// F-0708 crit. 27, 28
func TestDashboardRunbooksAndStalledRuns(t *testing.T) {
	k := newKnowledgeBase(t)
	k.ok(store.SaveRunbook(k.repo, store.Runbook{ID: "RB-0001", Title: "Restart", State: domain.RunbookActive}))
	k.ok(store.SaveRunbook(k.repo, store.Runbook{ID: "RB-0002", Title: "Rotate", State: domain.RunbookActive}))
	run := func(id, rb string, state domain.WorkState, started time.Time, entries ...store.RunEntry) {
		k.work(id, state, started.Add(time.Hour), 0, rb)
		k.ok(store.SaveRun(k.repo, store.Run{ID: id, Runbook: rb, Window: id, Steps: []string{"S1", "S2"}, Entries: entries}))
	}
	ok := store.RunEntry{Seq: 1, Step: "S1", State: RunOK}
	run("W-0001", "RB-0001", domain.WorkDone, dashAt(5, 4, 9), ok)
	run("W-0002", "RB-0001", domain.WorkActive, dashAt(5, 4, 9), store.RunEntry{Seq: 1, Step: "S1", State: RunPare})
	run("W-0003", "RB-0002", domain.WorkActive, dashAt(5, 4, 9), ok) // open and going: not stalled
	run("W-0004", "RB-0002", domain.WorkDone, dashAt(4, 1, 9), ok)   // out of the period
	k.work("W-0005", domain.WorkDone, dashAt(5, 4, 9), 0)            // not a run
	b := k.report(7).Base
	want := []DashboardRunbook{{"RB-0001", "Restart", 2, 1}, {"RB-0002", "Rotate", 1, 0}}
	if !reflect.DeepEqual(b.Runbooks, want) {
		t.Errorf("runbooks = %+v", b.Runbooks)
	}
	if !reflect.DeepEqual(b.Attention.StalledRuns, []string{"W-0002"}) {
		t.Errorf("stalled = %v", b.Attention.StalledRuns)
	}
}

// F-0708 crit. 28: twenty items and fewer than eight searches by an agent.
func TestDashboardRarelyQueriedBase(t *testing.T) {
	k := newKnowledgeBase(t)
	for i := range 19 {
		k.note(fmt.Sprintf("N-%04d", i+1), dashAt(3, 2, 12), domain.NoteActive, i < 2)
	}
	for i := range 7 {
		k.search(dashAt(5, 4, i), "agent", "s", "q", 1)
	}
	k.search(dashAt(5, 4, 8), "human", "s", "q", 1)
	a := k.report(7).Base.Attention
	if a.RarelyQueried || a.UnreviewedNotes != 2 {
		t.Errorf("19 items: %+v", a)
	}
	k.note("N-0020", dashAt(3, 2, 12), domain.NoteActive, false)
	if !k.report(7).Base.Attention.RarelyQueried {
		t.Error("20 items, 7 agent searches: no warning")
	}
	k.search(dashAt(5, 4, 9), "agent", "s", "q", 1)
	if k.report(7).Base.Attention.RarelyQueried {
		t.Error("8 agent searches: still warned")
	}
}

// F-0708 crit. 17, 18
func TestDashboardEmptyKnowledgeBaseListsAreNeverNull(t *testing.T) {
	k := newKnowledgeBase(t)
	k.ok(os.RemoveAll(filepath.Join(k.cache, "querylog.ndjson")))
	raw, err := json.Marshal(k.report(28).Base)
	k.ok(err)
	// Only what cannot be known is null.
	rest := strings.NewReplacer(`"searches":null`, "", `"use_since":null`, "").Replace(string(raw))
	if strings.Contains(rest, "null") {
		t.Errorf("base = %s", raw)
	}
}

// F-0708 crit. 25, 28: the guide is the manual in the binary, not the base.
func TestDashboardGuideQuestionsAreNoSearchOfTheBase(t *testing.T) {
	k := newKnowledgeBase(t)
	for i := range 20 {
		k.note(fmt.Sprintf("N-%04d", i+1), dashAt(3, 2, 12), domain.NoteActive, false)
	}
	k.search(dashAt(4, 1, 9), "agent", "s", "old", 0)
	for i := range 9 {
		for _, at := range []time.Time{dashAt(4, 24, i), dashAt(5, 4, i)} {
			RecordSessionQuery(k.cache, at, "s", "guide", "cli", "agent", "how do I", 1, nil)
		}
	}
	RecordSessionQuery(k.cache, dashAt(5, 4, 10), "s", "ask", "cli", "agent", "why", 1, nil)
	rep := k.report(7)
	indicator(t, rep, "searches", "1", "0", 1, "0")
	if !rep.Base.Attention.RarelyQueried {
		t.Error("an agent that only reads the guide: no warning")
	}
	if n := QueryUsage(k.cache, dashAt(4, 30, 0)).ByActor["agent"]; n != 10 {
		t.Errorf("the usage screen counts %d, want its own 10", n)
	}
}
