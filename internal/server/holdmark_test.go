package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

// F-0811 crit. 4, 6, 7, 8, 9, 10, 14: the board and the card page get each mark and each
// pending handoff, and the page writes the reason and the date.
func TestHoldMarkAndHandoffInPayloads(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t) // seeds F-0001, a candidate
	h := New(repoDir, projDir, "")
	type mark struct{ Reason, Until, By, For, At string }
	type pending struct{ ID, At, Next string }
	read := func() (map[string]mark, map[string]pending, *mark, *pending) {
		t.Helper()
		var state struct {
			Marks    map[string]mark    `json:"hold_marks"`
			Handoffs map[string]pending `json:"pending_handoffs"`
		}
		var detail struct {
			Mark    *mark    `json:"hold_mark"`
			Handoff *pending `json:"pending_handoff"`
		}
		doJSON(t, h, http.MethodGet, "/api/state", "", &state)
		doJSON(t, h, http.MethodGet, "/api/features/F-0001", "", &detail)
		if state.Marks == nil || state.Handoffs == nil {
			t.Fatalf("the maps are always present: %+v", state)
		}
		return state.Marks, state.Handoffs, detail.Mark, detail.Handoff
	}
	put := func(body string, want int) string {
		t.Helper()
		rec := doJSON(t, h, http.MethodPut, "/api/features/F-0001/hold", body, &map[string]any{})
		if rec.Code != want {
			t.Fatalf("PUT %s: status %d, want %d: %s", body, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	// A person at the page marks, whatever shell started the server.
	t.Setenv("CERNE_ACTOR", "agent")
	put(`{"on":true,"reason":"the next release","until":"2099-03-01"}`, http.StatusOK)
	marks, _, page, _ := read()
	m := marks["F-0001"]
	if m.Reason != "the next release" || m.Until != "2099-03-01" || m.For != "person" || m.By == "" || m.At == "" || page == nil || *page != m {
		t.Fatalf("mark = %+v, page %+v", m, page)
	}
	put(`{"on":true,"reason":"another"}`, http.StatusOK)
	if marks, _, _, _ := read(); marks["F-0001"].Until != "2099-03-01" || marks["F-0001"].Reason != "another" {
		t.Fatalf("mark = %+v", marks["F-0001"])
	}
	for body, want := range map[string]string{
		`{"on":true,"until":"01/03/2099"}`:                        "YYYY-MM-DD",
		`{"on":true,"until":"2000-01-01"}`:                        "before today",
		`{"on":true,"reason":"` + strings.Repeat("a", 501) + `"}`: "500",
		`{"on":false,"reason":"x"}`:                               "go with a mark",
	} {
		if out := put(body, http.StatusBadRequest); !strings.Contains(out, want) {
			t.Errorf("%.60s: %s", body, out)
		}
	}
	// A date that passed stays when only the reason is fixed.
	f, err := store.LoadFeature(repoDir, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	f.Hold.Until = "2000-01-01"
	save := func(msg string, writes ...error) {
		t.Helper()
		for _, err := range writes {
			if err != nil {
				t.Fatal(err)
			}
		}
		if _, err := gitback.CommitAndPush(repoDir, msg); err != nil {
			t.Fatal(err)
		}
	}
	save("passed", store.SaveFeature(repoDir, f))
	put(`{"on":true,"reason":"fixed","until":"2000-01-01"}`, http.StatusOK)

	// The handoff is read with its origin work closed, and copied nowhere.
	now := time.Now().UTC()
	save("handoff",
		store.SaveWork(repoDir, store.Work{ID: "W-0001", State: domain.WorkDone, Refs: []string{"F-0001"}}),
		store.SaveHandoff(repoDir, store.Handoff{ID: "HO-0001", State: domain.HandoffPending, FromWork: "W-0001", Refs: []string{"F-0001"}, Next: "old step", CreatedAt: now.Add(-time.Hour)}),
		store.SaveHandoff(repoDir, store.Handoff{ID: "HO-0002", State: domain.HandoffPending, FromWork: "W-0002", Refs: []string{"F-0001", "F-0002"}, Next: "run the suite", CreatedAt: now}))
	_, hos, _, one := read()
	if len(hos) != 1 || hos["F-0001"].ID != "HO-0002" || hos["F-0001"].Next != "run the suite" || hos["F-0001"].At == "" || one == nil || one.ID != "HO-0002" {
		t.Fatalf("handoffs = %+v, page %+v", hos, one)
	}
	save("another work", store.SaveWork(repoDir, store.Work{ID: "W-0003", State: domain.WorkActive, Refs: []string{"F-0001"}}))
	if _, hos, _, one := read(); len(hos) != 0 || one != nil {
		t.Fatalf("with a work that has none: %+v, %+v", hos, one)
	}
	put(`{"on":false}`, http.StatusOK)
	if marks, _, page, _ := read(); len(marks) != 0 || page != nil {
		t.Fatalf("released: %+v, %+v", marks, page)
	}
}

// F-0827 crit. 1, 3, 4, 5: queue says that an approved card only waits its turn
// in the handoff it shows, the same on the board and on the card page.
func TestQueueHandoffInPayloads(t *testing.T) {
	now := time.Now().UTC()
	card := func(id string, s domain.FeatureState) store.Feature {
		return store.Feature{ID: id, Title: id, State: s, CreatedAt: now, UpdatedAt: now}
	}
	pending := func(id string, age time.Duration, refs ...string) store.Handoff {
		return store.Handoff{ID: id, State: domain.HandoffPending, FromWork: "W-0001", Refs: refs, Next: "step", CreatedAt: now.Add(-age)}
	}
	for _, c := range []struct {
		name  string
		work  domain.WorkState
		cards []store.Feature
		hos   []store.Handoff
		want  map[string]bool // card with a handoff → queue
	}{
		{
			"one card in each column, the origin work open", domain.WorkActive,
			[]store.Feature{card("F-0002", domain.StateCandidate), card("F-0003", domain.StateApproved), card("B-0004", domain.StateInDevelopment)},
			[]store.Handoff{pending("HO-0001", time.Hour, "F-0002", "F-0003", "B-0004")},
			map[string]bool{"F-0002": false, "F-0003": true, "B-0004": false},
		},
		{
			"the origin work closed", domain.WorkDone,
			[]store.Feature{card("F-0002", domain.StateApproved), card("F-0003", domain.StateApproved)},
			[]store.Handoff{pending("HO-0001", time.Hour, "F-0002", "F-0003")},
			map[string]bool{"F-0002": true, "F-0003": true},
		},
		{
			"one open card left, cited twice, with a done card and an idea", domain.WorkDone,
			[]store.Feature{card("F-0002", domain.StateApproved), card("F-0003", domain.StateDone)},
			[]store.Handoff{pending("HO-0001", time.Hour, "F-0002", "F-0002", "F-0003", "I-0001")},
			map[string]bool{"F-0002": false},
		},
		{
			"the newest handoff is the queue", domain.WorkDone,
			[]store.Feature{card("F-0002", domain.StateApproved), card("F-0003", domain.StateApproved)},
			[]store.Handoff{pending("HO-0001", 2*time.Hour, "F-0002"), pending("HO-0002", time.Hour, "F-0002", "F-0003")},
			map[string]bool{"F-0002": true, "F-0003": true},
		},
		{
			"the newest handoff is the card's own", domain.WorkDone,
			[]store.Feature{card("F-0002", domain.StateApproved), card("F-0003", domain.StateApproved)},
			[]store.Handoff{pending("HO-0001", 2*time.Hour, "F-0002", "F-0003"), pending("HO-0002", time.Hour, "F-0002")},
			map[string]bool{"F-0002": false, "F-0003": true},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			repoDir, projDir, _ := newGitBackend(t)
			writes := []error{store.SaveWork(repoDir, store.Work{ID: "W-0001", State: c.work, Refs: c.hos[0].Refs})}
			for _, f := range c.cards {
				writes = append(writes, store.SaveFeature(repoDir, f))
			}
			for _, h := range c.hos {
				writes = append(writes, store.SaveHandoff(repoDir, h))
			}
			for _, err := range writes {
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err := gitback.CommitAndPush(repoDir, "seed"); err != nil {
				t.Fatal(err)
			}
			h := New(repoDir, projDir, "")
			type handoff struct {
				ID    string
				Queue bool
			}
			var state struct {
				Handoffs map[string]handoff `json:"pending_handoffs"`
			}
			doJSON(t, h, http.MethodGet, "/api/state", "", &state)
			if len(state.Handoffs) != len(c.want) {
				t.Errorf("handoffs = %+v, want %v", state.Handoffs, c.want)
			}
			for id, want := range c.want {
				var page struct {
					Handoff handoff `json:"pending_handoff"`
				}
				doJSON(t, h, http.MethodGet, "/api/features/"+id, "", &page)
				if got := state.Handoffs[id]; got.ID == "" || got.Queue != want || page.Handoff != got {
					t.Errorf("%s: board %+v, page %+v, want queue %v", id, got, page.Handoff, want)
				}
			}
		})
	}
}
