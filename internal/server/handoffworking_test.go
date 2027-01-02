package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

const giver = "abcdef12-3456-7890-abcd-ef1234567890"

// B-0205: a pending handoff is no wait while the session that recorded it keeps
// writing in the journal of the work it passed.
func TestHandoffOfAWorkingSessionInPayloads(t *testing.T) {
	now := time.Now().UTC()
	cards := map[string]domain.FeatureState{"F-0002": domain.StateInDevelopment, "F-0003": domain.StateApproved, "F-0004": domain.StateCandidate, "F-0005": domain.StateInDevelopment}
	refs := []string{"F-0002", "F-0003", "F-0004", "F-0005"}
	pending := func(id, work string, age time.Duration, from string) store.Handoff {
		return store.Handoff{ID: id, State: domain.HandoffPending, FromWork: work, Refs: refs, FromSession: from, Next: "go on", CreatedAt: now.Add(-age)}
	}
	entry := func(by string, age time.Duration) store.LogEntry {
		return store.LogEntry{UTC: now.Add(-age).Format(time.RFC3339), Actor: "owner", RecordedBy: by, Text: "step"}
	}
	const own = "agent:session-abcdef12"
	one := []store.Handoff{pending("HO-0001", "W-0001", time.Hour, giver)}
	for _, c := range []struct {
		name    string
		origin  domain.WorkState
		hos     []store.Handoff
		log     []store.LogEntry // of W-0001
		waiting string           // the handoff the cards show, "" for none
		other   string           // a second active work that keeps its own
	}{
		{"it goes on", domain.WorkActive, one, []store.LogEntry{entry(own, 30*time.Minute)}, "", ""},
		{"no entry", domain.WorkActive, one, nil, "HO-0001", ""},
		{"entries only before the handoff", domain.WorkActive, one, []store.LogEntry{entry(own, 70*time.Minute)}, "HO-0001", ""},
		{"the entry of another session", domain.WorkActive, one, []store.LogEntry{entry("agent:session-99999999", 30*time.Minute)}, "HO-0001", ""},
		{"an entry with no session", domain.WorkActive, one, []store.LogEntry{entry("agent", 30*time.Minute)}, "HO-0001", ""},
		{"a handoff with no session", domain.WorkActive, []store.Handoff{pending("HO-0001", "W-0001", time.Hour, "")}, []store.LogEntry{entry(own, 30*time.Minute)}, "HO-0001", ""},
		{"it went to another work: old entry, fresh signal", domain.WorkActive, []store.Handoff{pending("HO-0001", "W-0001", 5*time.Hour, giver)}, []store.LogEntry{entry(own, 3*time.Hour)}, "HO-0001", ""},
		{"the origin work closed", domain.WorkDone, one, []store.LogEntry{entry(own, 30*time.Minute)}, "HO-0001", ""},
		{"two handoffs, the working one newer", domain.WorkActive, []store.Handoff{pending("HO-0001", "W-0001", time.Hour, giver), pending("HO-0002", "W-0002", 2*time.Hour, "99999999")},
			[]store.LogEntry{entry(own, 30*time.Minute)}, "", "HO-0002"},
		{"two handoffs, the working one older", domain.WorkActive, []store.Handoff{pending("HO-0001", "W-0001", time.Hour, giver), pending("HO-0002", "W-0002", 10*time.Minute, "99999999")},
			[]store.LogEntry{entry(own, 30*time.Minute)}, "", "HO-0002"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repoDir, projDir, _ := newGitBackend(t)
			writes := []error{store.SaveWork(repoDir, store.Work{ID: "W-0001", State: c.origin, Refs: refs, Session: giver})}
			if c.other != "" {
				writes = append(writes, store.SaveWork(repoDir, store.Work{ID: "W-0002", State: domain.WorkActive, Refs: refs}))
			}
			for id, s := range cards {
				f := store.Feature{ID: id, Title: id, State: s, CreatedAt: now, UpdatedAt: now}
				if id == "F-0005" {
					f.Hold = &store.Hold{On: true, Reason: "the release", By: "owner", At: now}
				}
				writes = append(writes, store.SaveFeature(repoDir, f))
			}
			for _, h := range c.hos {
				writes = append(writes, store.SaveHandoff(repoDir, h))
			}
			for i, e := range c.log {
				e.Seq = i + 1
				writes = append(writes, store.SaveLogEntry(repoDir, "W-0001", e))
			}
			signals := filepath.Join(filepath.Dir(repoDir), "sessions")
			writes = append(writes, os.MkdirAll(signals, 0o755), os.WriteFile(filepath.Join(signals, giver), []byte("W-0009\n"), 0o644))
			for _, err := range writes {
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := gitback.CommitAndPush(repoDir, "seed"); err != nil {
				t.Fatal(err)
			}
			h := New(repoDir, projDir, "")
			type handoff struct{ ID string }
			type work struct {
				ID      string
				Handoff *handoff
			}
			var state struct {
				Handoffs map[string]handoff `json:"pending_handoffs"`
				Work     map[string][]work  `json:"active_work"`
				Marks    map[string]any     `json:"hold_marks"`
			}
			doJSON(t, h, http.MethodGet, "/api/state", "", &state)
			if _, ok := state.Marks["F-0005"]; !ok {
				t.Errorf("the mark keeps its clock: %+v", state.Marks)
			}
			// the work of a session that stopped keeps its handoff; the working one shows none
			passed := map[string]string{}
			for _, ho := range c.hos {
				passed[ho.FromWork] = ho.ID
			}
			if c.waiting == "" {
				delete(passed, "W-0001")
			}
			for _, id := range refs {
				var page struct {
					Handoff *handoff `json:"pending_handoff"`
					Work    []work   `json:"active_work"`
				}
				doJSON(t, h, http.MethodGet, "/api/features/"+id, "", &page)
				got, onPage := state.Handoffs[id].ID, ""
				if page.Handoff != nil {
					onPage = page.Handoff.ID
				}
				if got != c.waiting || onPage != c.waiting {
					t.Errorf("%s: board %q, page %q, want %q", id, got, onPage, c.waiting)
				}
				for _, list := range [][]work{state.Work[id], page.Work} {
					for _, w := range list {
						own := ""
						if w.Handoff != nil {
							own = w.Handoff.ID
						}
						if own != passed[w.ID] {
							t.Errorf("%s: %s carries %q, want %q", id, w.ID, own, passed[w.ID])
						}
					}
				}
				wantWorks := 0
				if c.origin == domain.WorkActive {
					wantWorks++
				}
				if c.other != "" {
					wantWorks++
				}
				if len(state.Work[id]) != wantWorks || len(page.Work) != wantWorks {
					t.Errorf("%s: works %+v, page %+v, want %d", id, state.Work[id], page.Work, wantWorks)
				}
			}
		})
	}
}
