package cli

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// fixToday pins "today" of the mark's date to day, in a zone far from UTC.
func fixToday(t *testing.T, day string) {
	t.Helper()
	// 23:30 at UTC-11: the UTC day is already the next one.
	d, err := time.ParseInLocation(time.DateOnly, day, time.FixedZone("far", -11*3600))
	if err != nil {
		t.Fatal(err)
	}
	old := app.Today
	app.Today = func() time.Time { return d.Add(23*time.Hour + 30*time.Minute) }
	t.Cleanup(func() { app.Today = old })
}

// mark runs 'feature set <id> <args>'.
func mark(t *testing.T, projDir, id string, args ...string) error {
	t.Helper()
	_, err := execCerne(t, append([]string{"feature", "set", id, "--dir", projDir}, args...)...)
	return err
}

func holdOf(t *testing.T, repoDir, id string) store.Hold {
	t.Helper()
	h := loadCard(t, repoDir, id).Hold
	if h == nil {
		return store.Hold{}
	}
	return *h
}

func inState(t *testing.T, projDir, repoDir, id string, s domain.FeatureState) {
	t.Helper()
	rewriteCard(t, projDir, repoDir, id, func(f *store.Feature) { f.State = s })
}

// F-0811 crit. 2
func TestMarkReasonAndDate(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Waits for a date", reviewedSpecBody)
	fixToday(t, "2026-12-30")
	step := func(reason, until string, args ...string) {
		t.Helper()
		if err := mark(t, projDir, id, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if h := holdOf(t, repoDir, id); h.Reason != reason || h.Until != until {
			t.Fatalf("%v: reason %q until %q, want %q %q", args, h.Reason, h.Until, reason, until)
		}
	}
	step("next release", "2027-01-10", "--hold", "on", "--reason", "next release", "--until", "2027-01-10")
	step("the pilot", "2027-01-10", "--hold", "on", "--reason", "the pilot")
	step("the pilot", "2027-02-01", "--hold", "on", "--until", "2027-02-01")
	step("the pilot", "", "--hold", "on", "--until", "")
	step("", "", "--hold", "off")
	step("", "", "--hold", "on")
	for _, other := range [][]string{{"--owner", "ana"}, {"--priority", "p1"}, {"--fixes", id}, {"--accept-mode", "human"}, {"--origin", "agent"}} {
		if err := mark(t, projDir, id, append([]string{"--hold", "on"}, other...)...); err == nil {
			t.Errorf("--hold with %s passed", other[0])
		}
	}
}

// F-0811 crit. 3: an agent writes a mark only with why.
func TestMarkAgentOwesTheReason(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Ask why", reviewedSpecBody)
	t.Setenv("CERNE_ACTOR", "agent")
	for _, args := range [][]string{
		{"--hold", "on"}, {"--hold", "on", "--reason", ""}, {"--hold", "on", "--reason", "   "},
		{"--hold", "on", "--reason"},
	} {
		err := mark(t, projDir, id, args...)
		if !errors.Is(err, app.ErrHold) || !strings.Contains(err.Error(), "ask the person") || !strings.Contains(err.Error(), "never make one up") {
			t.Errorf("%v: %v", args, err)
		}
		if h := holdOf(t, repoDir, id); h.On {
			t.Fatalf("%v wrote %+v", args, h)
		}
	}
	if err := mark(t, projDir, id, "--hold", "on", "--reason", "the next release"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CERNE_ACTOR", "")
	other := humanCard(t, projDir, "feature", "A person says nothing", reviewedSpecBody)
	if err := mark(t, projDir, other, "--hold", "on"); err != nil || !holdOf(t, repoDir, other).On {
		t.Fatalf("a person marks with no reason: %v", err)
	}
}

// F-0811 crit. 4
func TestMarkRefusesBadInput(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Bad input", reviewedSpecBody)
	fixToday(t, "2026-12-30")
	for name, args := range map[string][]string{
		"format":            {"--hold", "on", "--until", "10/01/2027"},
		"yesterday":         {"--hold", "on", "--until", "2026-12-29"},
		"too long":          {"--hold", "on", "--reason", strings.Repeat("é", 501)},
		"reason, no --hold": {"--reason", "why"},
		"until, no --hold":  {"--until", "2027-01-01"},
		"reason on release": {"--hold", "off", "--reason", "why"},
	} {
		if err := mark(t, projDir, id, args...); !errors.Is(err, app.ErrHold) {
			t.Errorf("%s: %v", name, err)
		}
		if h := holdOf(t, repoDir, id); h.On {
			t.Fatalf("%s wrote %+v", name, h)
		}
	}
	// Today in the machine's zone, and 500 characters, pass.
	if err := mark(t, projDir, id, "--hold", "on", "--reason", strings.Repeat("é", 500), "--until", "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	// A date that passed and did not change is accepted: only the reason is fixed.
	fixToday(t, "2027-01-05")
	if err := mark(t, projDir, id, "--hold", "on", "--reason", "fixed", "--until", "2026-12-30"); err != nil {
		t.Fatal(err)
	}
	if h := holdOf(t, repoDir, id); h.Reason != "fixed" || h.Until != "2026-12-30" {
		t.Fatalf("hold = %+v", h)
	}
}

// F-0811 crit. 5: who the mark is of, and who takes it off or changes it.
func TestWhoseMark(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Whose wait", reviewedSpecBody)
	quote := []string{"--on-behalf", "their words"}
	set := map[string][]string{"person": nil, "agent": nil, "agent with the words": quote}
	for _, state := range []domain.FeatureState{domain.StateCandidate, domain.StateApproved} {
		for setter, words := range set {
			for _, change := range [][]string{{"--hold", "off"}, {"--hold", "on", "--reason", "another"}} {
				for _, remover := range []string{"person", "agent", "agent with the words"} {
					name := strings.Join([]string{string(state), "set by " + setter, change[1], "by " + remover}, ", ")
					rewriteCard(t, projDir, repoDir, id, func(f *store.Feature) { f.State, f.Hold = state, nil })
					actor := func(who string) {
						t.Setenv("CERNE_ACTOR", map[bool]string{true: "", false: "agent"}[who == "person"])
					}
					actor(setter)
					if err := mark(t, projDir, id, append([]string{"--hold", "on", "--reason", "why"}, words...)...); err != nil {
						t.Fatalf("%s: set: %v", name, err)
					}
					actor(remover)
					args := change
					if remover == "agent with the words" {
						args = append(append([]string{}, change...), quote...)
					}
					err := mark(t, projDir, id, args...)
					refused := remover == "agent" && (state == domain.StateCandidate || setter != "agent")
					if refused != errors.Is(err, app.ErrHumanGate) || !refused && err != nil {
						t.Errorf("%s: %v, want refused=%v", name, err, refused)
					}
					if refused && err != nil && !strings.Contains(err.Error(), "never invent a quote") {
						t.Errorf("%s: %v", name, err)
					}
				}
			}
		}
	}
	// The words stay on the event, and a mark of F-0810 by a person is the person's.
	evs, _ := store.ReadEvents(repoDir)
	words := false
	for _, ev := range evs {
		words = words || ev.EntityID == id && ev.Type == "feature.hold" && ev.Payload["on_behalf"] == "their words" && ev.Payload["reason"] != ""
	}
	if !words {
		t.Error("no event keeps the words")
	}
	for by, refused := range map[string]bool{"local": true, "agent:m-1": false} {
		rewriteCard(t, projDir, repoDir, id, func(f *store.Feature) {
			f.State, f.Hold = domain.StateApproved, &store.Hold{On: true, By: by}
		})
		t.Setenv("CERNE_ACTOR", "agent")
		if err := mark(t, projDir, id, "--hold", "off"); refused != errors.Is(err, app.ErrHumanGate) {
			t.Errorf("an old mark by %s: %v", by, err)
		}
	}
}

// F-0811 crit. 1: the states a card is marked in, a task too.
func TestMarkableStates(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := humanCard(t, projDir, "epic", "Epic with a task", reviewedSpecBody)
	task := humanCard(t, projDir, "task", "Its task", reviewedSpecBody, "--parent", epic)
	id := humanCard(t, projDir, "feature", "Every state", reviewedSpecBody)
	linkIssue(t, projDir, repoDir, id)
	if err := mark(t, projDir, task, "--hold", "on"); err != nil {
		t.Errorf("a task: %v", err)
	}
	for _, s := range []domain.FeatureState{domain.StateApproved, domain.StateInDevelopment} {
		inState(t, projDir, repoDir, id, s)
		if err := mark(t, projDir, id, "--hold", "on"); err != nil {
			t.Errorf("%s: %v", s, err)
		}
		if f := loadCard(t, repoDir, id); f.ApprovalHeld {
			t.Errorf("%s: the mark holds the tracker sync", s)
		}
	}
	for _, s := range []domain.FeatureState{domain.StateImplemented, domain.StateDone, domain.StateRejected, domain.StateSuperseded} {
		inState(t, projDir, repoDir, id, s)
		if err := mark(t, projDir, id, "--hold", "on"); !errors.Is(err, app.ErrHold) || !strings.Contains(err.Error(), string(s)) {
			t.Errorf("%s: %v", s, err)
		}
	}
}

// F-0811 crit. 2, 3: the three creation commands take the reason and the date.
func TestMarkAtBirth(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	fixToday(t, "2026-12-30")
	born := func(out string) store.Hold {
		t.Helper()
		ids := newCardID.FindAllString(out, -1)
		return holdOf(t, repoDir, ids[0])
	}
	why := []string{"--hold", "--reason", "real users asking", "--until", "2027-02-09"}
	for i, verb := range []string{"feature", "epic"} {
		t.Setenv("CERNE_ACTOR", []string{"", "agent"}[i])
		id := humanCard(t, projDir, verb, "Born waiting "+verb, reviewedSpecBody, why...)
		h := holdOf(t, repoDir, id)
		if !h.On || h.Reason != "real users asking" || h.Until != "2027-02-09" || h.For != "person" {
			t.Errorf("%s hold = %+v", verb, h)
		}
	}
	// The agent's own card: the mark is the agent's.
	out := execCerneOKOut(t, "feature", "new", "Born by itself", "--context", "c", "--origin", "agent", "--hold", "--reason", "more tests", "--dir", projDir)
	if h := born(out); h.For != "agent" || h.Reason != "more tests" {
		t.Errorf("hold = %+v", h)
	}
	idea := func() string {
		t.Helper()
		t.Setenv("CERNE_ACTOR", "")
		out := execCerneOKOut(t, "idea", "new", "Promote me "+time.Now().Format("150405.000000"), "--facet", "code", "--component", "store", "--dir", projDir)
		return strings.Fields(out)[0]
	}
	first := idea()
	out = execCerneOKOut(t, "idea", "promote", first, "--hold", "--reason", "the pilot", "--dir", projDir)
	if h := born(strings.SplitN(out, "->", 2)[1]); h.Reason != "the pilot" {
		t.Errorf("promote hold = %+v", h)
	}
	second := idea()
	t.Setenv("CERNE_ACTOR", "agent")
	cards := func() int {
		all, err := store.LoadAllFeatures(repoDir)
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	n := cards()
	for name, args := range map[string][]string{
		"agent, no reason":    {"feature", "new", "Refused one", "--context", "c", "--origin", "agent", "--hold"},
		"agent, empty reason": {"epic", "new", "Refused two", "--context", "c", "--origin", "agent", "--hold", "--reason", ""},
		"agent, no value":     {"feature", "new", "Refused three", "--context", "c", "--origin", "agent", "--hold", "--reason"},
		"promote, no reason":  {"idea", "promote", second, "--hold", "--on-behalf", "later"},
		"reason, no --hold":   {"feature", "new", "Refused four", "--context", "c", "--origin", "agent", "--reason", "why"},
		"until, no --hold":    {"idea", "promote", second, "--on-behalf", "go", "--until", "2027-01-01"},
		"past date":           {"feature", "new", "Refused five", "--context", "c", "--origin", "agent", "--hold", "--reason", "why", "--until", "2026-01-01"},
	} {
		if _, err := execCerne(t, append([]string{args[0], args[1], "--dir", projDir}, args[2:]...)...); !errors.Is(err, app.ErrHold) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := cards(); got != n {
		t.Fatalf("a refusal wrote a card: %d, want %d", got, n)
	}
}

// holdEvents are the mark's entries of the card's history: "on|off reason".
func holdEvents(t *testing.T, repoDir, id string) []string {
	t.Helper()
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range evs {
		if ev.EntityID == id && ev.Type == "feature.hold" {
			out = append(out, strings.TrimSpace(ev.Payload["hold"]+" "+ev.Payload["reason"]))
		}
	}
	return out
}

// F-0811 crit. 1: a mark on an approved card holds no renewal, of an agent or
// of a person, and stays.
func TestRenewalKeepsTheMark(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Renewed while waiting", reviewedSpecBody)
	linkIssue(t, projDir, repoDir, id)
	t.Setenv("CERNE_ACTOR", "agent")
	round(t, projDir, id, "approve")
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "the pilot", "--until", "2099-01-01")
	amend := func(more string) {
		t.Helper()
		body := strings.Replace(reviewedSpecBody, "Algo real quebra ao salvar.", "Algo real quebra ao salvar"+more+".", 1)
		writeDoc(t, repoDir, id, "spec.md", "---\ncerne_id: "+id+"\n---\n\n"+body)
		commitBackend(t, repoDir)
	}
	kept := func(who string) {
		t.Helper()
		f := loadCard(t, repoDir, id)
		if f.Hold == nil || !f.Hold.On || f.Hold.Reason != "the pilot" || f.Hold.Until != "2099-01-01" || f.ApprovalHeld {
			t.Fatalf("after %s renews: hold %+v, approval held %v", who, f.Hold, f.ApprovalHeld)
		}
		if s := nextOf(t, projDir, id); strings.Contains(s.Step, "approve") {
			t.Fatalf("after %s renews, the approval is still open: %+v", who, s)
		}
	}
	amend(" e ao abrir")
	round(t, projDir, id, "approve")
	kept("an agent")
	amend(" e ao fechar")
	t.Setenv("CERNE_ACTOR", "")
	mustExec(t, projDir, "feature", "approve", id)
	kept("a person")
}

// F-0811 crit. 13: the mark ends with the card, and the history keeps it.
func TestMarkEndsWithTheCard(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.gauntlet", "off")
	for name, end := range map[domain.FeatureState]func(id string){
		domain.StateRejected: func(id string) { mustExec(t, projDir, "feature", "reject", id, "--reason", "no") },
		domain.StateSuperseded: func(id string) {
			by := humanCard(t, projDir, "feature", "Successor of "+id, reviewedSpecBody, "--force")
			mustExec(t, projDir, "feature", "supersede", id, "--by", by, "--reason", "replaced")
		},
		domain.StateImplemented: func(id string) {
			inState(t, projDir, repoDir, id, domain.StateInDevelopment)
			writeDoc(t, repoDir, id, "result.md", "---\ncerne_id: "+id+"\n---\n\n## Resultado\n\nFeito e verificado na máquina.\n\n## Aceitação\n\ncritério 1 → conferido à mão.\n\n## Débitos e follow-ups\n\nNenhum.\n\n## Aprendizados e desvios\n\nNenhum.\n")
			commitBackend(t, repoDir)
			mustExec(t, projDir, "feature", "complete", id, "--force")
		},
	} {
		id := humanCard(t, projDir, "feature", "Ends as "+string(name), reviewedSpecBody, "--force", "--hold", "--reason", "waiting")
		end(id)
		f := loadCard(t, repoDir, id)
		if f.State != name || f.Hold == nil || f.Hold.On || f.Hold.Reason != "" {
			t.Errorf("%s: state %s hold %+v", name, f.State, f.Hold)
		}
		if got := holdEvents(t, repoDir, id); !slices.Equal(got, []string{"on waiting", "off waiting"}) {
			t.Errorf("%s history = %v", name, got)
		}
	}
}

// F-0811 crit. 13: the return from approved marks the card with its reason.
func TestRevertMarksWithItsReason(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Sent back to wait", reviewedSpecBody)
	mustExec(t, projDir, "feature", "approve", id)
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "revert", id, "--reason", strings.Repeat("é", 600))
	if h := holdOf(t, repoDir, id); !h.On || h.Reason != strings.Repeat("é", 500) || h.For != "agent" {
		t.Fatalf("hold = %+v", h)
	}
	// An agent's revert leaves a person's mark as it is.
	t.Setenv("CERNE_ACTOR", "")
	mustExec(t, projDir, "feature", "set", id, "--hold", "off")
	inState(t, projDir, repoDir, id, domain.StateApproved)
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "mine")
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "revert", id, "--reason", "other")
	if h := holdOf(t, repoDir, id); h.Reason != "mine" || h.For != "person" {
		t.Fatalf("hold = %+v", h)
	}
}

// block is the lines of out from the one that starts with head up to the blank one.
func block(out, head string) string {
	i := strings.Index(out, head)
	if i < 0 {
		return ""
	}
	rest, _, _ := strings.Cut(out[i:], "\n\n")
	return rest
}

// F-0811 crit. 10, 11: the queue takes every marked card out of its group and
// lists five, the dated ones first; a date that passed brings the card back.
func TestQueueOfMarkedCards(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	fixToday(t, "2026-12-30")
	day := func(d int) time.Time { return time.Date(2026, 12, d, 12, 0, 0, 0, time.UTC) }
	type c struct {
		state         domain.FeatureState
		until, reason string
		since         int
	}
	var ids []string
	for i, m := range []c{
		{domain.StateApproved, "2027-02-01", "later date", 1},
		{domain.StateInDevelopment, "2026-12-30", "today " + strings.Repeat("x", 200), 2},
		{domain.StateCandidate, "2026-12-31", "tomorrow", 3},
		{domain.StateApproved, "", "marked\nlongest", 1},
		{domain.StateInDevelopment, "", "marked second", 2},
		{domain.StateCandidate, "", "marked last", 20},
		{domain.StateInDevelopment, "2026-12-29", "passed in development", 1},
		{domain.StateCandidate, "2026-12-29", "passed in candidate", 1},
		{domain.StateApproved, "", "", 25},
	} {
		id := humanCard(t, projDir, "feature", "Queued "+string(rune('a'+i))+" "+m.reason[:min(len(m.reason), 6)], reviewedSpecBody, "--force")
		rewriteCard(t, projDir, repoDir, id, func(f *store.Feature) {
			f.State, f.Hold = m.state, &store.Hold{On: true, By: "local", At: day(m.since), Until: m.until, Reason: m.reason}
		})
		ids = append(ids, id)
	}
	out := execCerneOKOut(t, "next", "--dir", projDir)
	hold := block(out, "ON HOLD (7)")
	if !strings.Contains(hold, "cerne feature list --hold") {
		t.Fatalf("no ON HOLD (7):\n%s", out)
	}
	var listed []string
	for _, line := range strings.Split(hold, "\n")[1:] {
		listed = append(listed, strings.Fields(line)[0])
	}
	if want := []string{ids[1], ids[2], ids[0], ids[3], ids[4]}; !slices.Equal(listed, want) {
		t.Errorf("listed %v, want %v:\n%s", listed, want, hold)
	}
	if !strings.Contains(hold, "2026-12-30") || !strings.Contains(hold, "marked longest") || strings.Contains(hold, strings.Repeat("x", 120)) {
		t.Errorf("lines:\n%s", hold)
	}
	groups := strings.Replace(out, hold, "", 1)
	for i, id := range ids {
		if back := i == 6 || i == 7; strings.Contains(groups, "  "+id+"  ") != back {
			t.Errorf("%s in a group = %v:\n%s", id, !back, out)
		}
	}
	for _, want := range []string{"hold date passed: passed in development", "hold date passed: passed in candidate"} {
		if !strings.Contains(groups, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	// The passed one still holds the approval in candidate.
	if s := nextOf(t, projDir, ids[7]); !strings.Contains(s.Step, "on hold") {
		t.Errorf("next = %+v", s)
	}
	js := execCerneOKOut(t, "next", "--json", "--dir", projDir)
	for _, want := range []string{`"reason": "tomorrow"`, `"until": "2026-12-31"`, `"reason": "passed in candidate"`} {
		if !strings.Contains(js, want) {
			t.Errorf("json lacks %s", want)
		}
	}
	status := execCerneOKOut(t, "status", "--dir", projDir)
	if !strings.Contains(status, "ON HOLD (9)") {
		t.Errorf("status:\n%s", status)
	}
	for _, id := range ids {
		if strings.Contains(status, "  "+id+"  ") {
			t.Errorf("status lists %s:\n%s", id, status)
		}
	}
	list := execCerneOKOut(t, "feature", "list", "--hold", "--dir", projDir)
	for _, id := range ids {
		if !strings.Contains(list, id) {
			t.Errorf("list --hold lacks %s:\n%s", id, list)
		}
	}
}

// F-0811 crit. 12: show, context and next <id> say the wait, and start warns
// and goes on.
func TestReadTheMarkBeforeStarting(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	setSetting(t, projDir, "gates.plan", "advanced")
	setSetting(t, projDir, "gates.gauntlet", "off")
	fixToday(t, "2026-12-30")
	id := humanCard(t, projDir, "feature", "Read before start", reviewedSpecBody)
	mustExec(t, projDir, "feature", "approve", id)
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "the pilot ends", "--until", "2026-12-30")
	fixToday(t, "2027-01-02")
	_ = repoDir
	for _, args := range [][]string{{"show", id}, {"context", id}, {"next", id}} {
		out := execCerneOKOut(t, append(args, "--dir", projDir)...)
		for _, want := range []string{"on hold: since ", "until 2026-12-30 (date passed)", "the pilot ends"} {
			if !strings.Contains(out, want) {
				t.Errorf("%v lacks %q:\n%s", args, want, out)
			}
		}
		js := execCerneOKOut(t, append(args, "--json", "--dir", projDir)...)
		if !strings.Contains(js, "the pilot ends") {
			t.Errorf("%v --json lacks the reason:\n%s", args, js)
		}
	}
	t.Setenv("CERNE_ACTOR", "agent")
	out := execCerneOKOut(t, "feature", "start", id, "--dir", projDir)
	for _, want := range []string{"warning: " + id + " is on hold", "the pilot ends", "cerne feature set " + id + " --hold off --on-behalf", "never invent a quote"} {
		if !strings.Contains(out, want) {
			t.Errorf("start lacks %q:\n%s", want, out)
		}
	}
	if f := loadCard(t, repoDir, id); f.State != domain.StateInDevelopment || !f.Hold.On {
		t.Errorf("card = %+v", f)
	}
}

// F-0811 crit. 7, 11: a pending handoff that cites the card is its wait, with
// the origin work open or closed, unless another work of the card has none.
func TestQueueSaysThePendingHandoff(t *testing.T) {
	projDir, repoDir := handoffProject(t) // F-0001, W-0001 and HO-0001
	const line = "handoff pending: HO-0001 — rodar a suíte"
	says := func(want bool) {
		t.Helper()
		for _, args := range [][]string{{"next"}, {"show", "F-0001"}, {"next", "F-0001"}} {
			out := execCerneOKOut(t, append(args, "--dir", projDir)...)
			if strings.Contains(out, line) != want {
				t.Errorf("%v says it = %v, want %v:\n%s", args, !want, want, out)
			}
		}
	}
	inState(t, projDir, repoDir, "F-0001", domain.StateApproved)
	mustCerne(t, "work", "done", "W-0001", "--dir", projDir)
	says(true)
	if out := execCerneOKOut(t, "next", "--json", "--dir", projDir); !strings.Contains(out, `"id": "HO-0001"`) {
		t.Errorf("next --json:\n%s", out)
	}
	mustCerne(t, "work", "start", "Outra frente no mesmo card", "--ref", "F-0001", "--force", "--dir", projDir)
	says(false)
}

// F-0811 crit. 11: a marked epic whose children are concluded is not offered
// to close; one whose date passed is.
func TestMarkedEpicIsNotOfferedToClose(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	fixToday(t, "2026-12-30")
	epic := humanCard(t, projDir, "epic", "Epic waiting to close", reviewedSpecBody)
	child := humanCard(t, projDir, "task", "Its only step", reviewedSpecBody, "--parent", epic)
	inState(t, projDir, repoDir, child, domain.StateDone)
	for until, offered := range map[string]bool{"2027-01-01": false, "2026-12-01": true} {
		rewriteCard(t, projDir, repoDir, epic, func(f *store.Feature) {
			f.State, f.Hold = domain.StateInDevelopment, &store.Hold{On: true, By: "local", Until: until, Reason: "why"}
		})
		out := execCerneOKOut(t, "next", "--dir", projDir)
		if got := strings.Contains(out, "EPICS READY TO CLOSE"); got != offered {
			t.Errorf("until %s: offered = %v:\n%s", until, got, out)
		}
	}
}

// F-0811 crit. 3, 4: a --reason with no value took the next flag as its text.
func TestMarkRefusesAFlagAsTheReason(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	fixToday(t, "2026-12-30")
	id := humanCard(t, projDir, "feature", "Reason with no value", reviewedSpecBody)
	for _, actor := range []string{"", "agent"} {
		t.Setenv("CERNE_ACTOR", actor)
		err := mark(t, projDir, id, "--hold", "on", "--reason", "--until=2027-05-01")
		if !errors.Is(err, app.ErrHoldInput) || !strings.Contains(err.Error(), "--reason has no value") {
			t.Errorf("actor %q: %v", actor, err)
		}
		if asks := strings.Contains(err.Error(), "ask the person"); asks != (actor == "agent") {
			t.Errorf("actor %q: told to ask the person = %v: %v", actor, asks, err)
		}
		if h := holdOf(t, repoDir, id); h.On {
			t.Errorf("actor %q: a refused mark was written: %+v", actor, h)
		}
	}
}

// F-0811 crit. 13: a release by hand keeps in the history what the mark said.
func TestReleaseRecordsTheReason(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Released by hand", reviewedSpecBody)
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "waiting")
	mustExec(t, projDir, "feature", "set", id, "--hold", "off")
	if got := holdEvents(t, repoDir, id); !slices.Equal(got, []string{"on waiting", "off waiting"}) {
		t.Errorf("history = %v", got)
	}
	if h := holdOf(t, repoDir, id); h.On || h.Reason != "" {
		t.Errorf("hold = %+v", h)
	}
}

// F-0811 crit. 6: who put the mark and since when go together; a later change
// is on the history.
func TestMarkKeepsWhoPutIt(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Put by a person", reviewedSpecBody)
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "waiting")
	before := holdOf(t, repoDir, id)
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "still waiting", "--on-behalf", "their words")
	after := holdOf(t, repoDir, id)
	if after.Reason != "still waiting" || after.By != before.By || !after.At.Equal(before.At) {
		t.Errorf("before %+v, after %+v", before, after)
	}
}

// F-0811 crit. 5, 6: a person who changes an agent's own mark makes it theirs,
// and it no longer reads as put by the agent.
func TestPersonTakesOverAnAgentsMark(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	id := humanCard(t, projDir, "feature", "Put by an agent", reviewedSpecBody)
	mustExec(t, projDir, "feature", "approve", id)
	t.Setenv("CERNE_ACTOR", "agent")
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "waiting")
	before := holdOf(t, repoDir, id)
	t.Setenv("CERNE_ACTOR", "")
	mustExec(t, projDir, "feature", "set", id, "--hold", "on", "--reason", "still waiting")
	after := holdOf(t, repoDir, id)
	if app.HoldForPerson(before) || !app.HoldForPerson(after) || strings.HasPrefix(after.By, "agent") {
		t.Errorf("before %+v, after %+v", before, after)
	}
}

// F-0811 crit. 12: a start that pulls a marked epic along says why it waited.
func TestStartWarnsOfAMarkedEpic(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	epic := humanCard(t, projDir, "epic", "Epic on hold", reviewedSpecBody)
	child := humanCard(t, projDir, "task", "Its first step", reviewedSpecBody, "--parent", epic)
	mustExec(t, projDir, "feature", "approve", epic)
	mustExec(t, projDir, "feature", "set", epic, "--hold", "on", "--reason", "the pilot ends")
	writeDoc(t, repoDir, epic, "plan.md", "---\ncerne_id: "+epic+"\n---\n\n# Epic on hold\n\nSem plano: construir a partir da spec.\n")
	commitBackend(t, repoDir)
	out := execCerneOKOut(t, "feature", "start", child, "--dir", projDir)
	if loadCard(t, repoDir, epic).State != domain.StateInDevelopment {
		t.Fatalf("the epic did not start:\n%s", out)
	}
	for _, want := range []string{"warning: " + epic + " is on hold", "the pilot ends"} {
		if !strings.Contains(out, want) {
			t.Errorf("start lacks %q:\n%s", want, out)
		}
	}
}
