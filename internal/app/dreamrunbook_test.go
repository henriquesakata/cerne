package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// runbookBody is a runbook body in the docs language of repo, with steps S1..Sn.
func runbookBody(repo string, steps int) string {
	var b strings.Builder
	for i, h := range doclang.Sections(doclang.Runbook, store.DocsLanguage(repo)) {
		b.WriteString("## " + h + "\n\n")
		if i != 2 {
			b.WriteString("Text of the section.\n\n")
			continue
		}
		for n := 1; n <= steps; n++ {
			b.WriteString("S" + string(rune('0'+n)) + ". `make step` prints ok.\n")
		}
		b.WriteString("\n")
	}
	return b.String()
}

func runbookRaw(t *testing.T, fields map[string]any) string {
	t.Helper()
	m := map[string]any{"kind": "runbook", "reason": "r"}
	for k, v := range fields {
		m[k] = v
	}
	raw, err := json.Marshal([]any{m})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func seedRunbook(t *testing.T, repo, proj, title string) store.Runbook {
	t.Helper()
	rb, err := CreateRunbook(repo, proj, title, runbookBody(repo, 3))
	if err != nil {
		t.Fatal(err)
	}
	return rb
}

// F-0734 crit. 1, 4, 7
func TestFilterDreamNotes_Runbook(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	seedRunbook(t, repo, proj, "Deploy the API")
	body := runbookBody(repo, 3)
	ok := map[string]any{"target": "N-0001", "title": "Retry a call", "text": body, "removed": []string{}}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for key, val := range ok {
			m[key] = val
		}
		m[k] = v
		return m
	}
	for _, c := range []struct {
		name, drop string
		fields     map[string]any
	}{
		{"whole note", "", ok},
		{"mixed", "", map[string]any{"target": "N-0001", "title": "Retry a call", "text": body, "removed": []string{}, "keeps": "Retry backs off.", "gist": "Back off."}},
		{"no title", DreamDropText, with("title", " ")},
		{"no body", DreamDropText, with("text", "")},
		{"format", DreamDropFormat, with("text", "S1. a\nS2. b\nS3. c\n")},
		{"two steps", DreamDropFewSteps, with("text", runbookBody(repo, 2))},
		{"secret", DreamDropSecret, with("text", body+"password = hunter2hunter2\n")},
		{"title taken", DreamDropTitleTaken, with("title", "deploy the api")},
		{"no removed list", DreamDropRemoved, with("removed", nil)},
		{"mixed without a gist", DreamDropGist, with("keeps", "Retry backs off.")},
		{"two targets", DreamDropTarget, with("target", "N-0001,N-0002")},
	} {
		kept, dropped := triggerFilter(t, repo, proj, pass, nil, runbookRaw(t, c.fields))
		if c.drop != "" {
			if len(kept) != 0 || len(dropped[c.drop]) != 1 {
				t.Errorf("%s: kept %d, dropped %v, want %s", c.name, len(kept), dropped, c.drop)
			}
			continue
		}
		if len(kept) != 1 {
			t.Errorf("%s: dropped %v", c.name, dropped)
			continue
		}
		p := kept[0]
		why := dreamWhyProcedure
		if c.name == "mixed" {
			why = dreamWhyMixed
		}
		if p.Kind != "runbook" || p.Target != "N-0001" || p.Why != why || p.Title != "Retry a call" || p.NoteHashes["N-0001"] == "" || (p.Keeps != "") != (why == dreamWhyMixed) {
			t.Errorf("%s: %+v", c.name, p)
		}
	}
}

// F-0734 crit. 3
func TestFilterDreamNotes_ErrataOfAnActiveRunbook(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	raw := `[{"kind":"errata","target":"` + rb.ID + `","text":"S2 takes a flag now.","reason":"r"}]`
	kept, dropped := triggerFilter(t, repo, proj, pass, nil, raw)
	if len(kept) != 1 || kept[0].Target != rb.ID || kept[0].Text != "S2 takes a flag now." {
		t.Fatalf("kept %+v, dropped %v", kept, dropped)
	}
	// waiting for a person, it is not queued twice
	if again, d := triggerFilter(t, repo, proj, pass, []store.DreamProposal{kept[0]}, raw); len(again) != 0 || len(d[DreamDropAlready]) != 1 {
		t.Errorf("again = %+v, %v", again, d)
	}
	for _, bad := range []string{"RB-0099", "N-0001"} {
		k, d := triggerFilter(t, repo, proj, pass, nil, `[{"kind":"errata","target":"`+bad+`","text":"x","reason":"r"}]`)
		if len(k) != 0 || len(d) != 1 {
			t.Errorf("errata of %s: %+v, %v", bad, k, d)
		}
	}
}

// F-0734 crit. 2, 3, 4
func TestFilterDreamProposals_Runbook(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	body := runbookBody(repo, 3)
	raw := func(mod func(*RawDreamProposal)) RawDreamProposal {
		return dreamRaw(func(r *RawDreamProposal) {
			r.Kind, r.Title, r.Text = "runbook", "Run the tests", body
			if mod != nil {
				mod(r)
			}
		})
	}
	kept, dropped, err := FilterDreamProposals(repo, dreamPassOf(), nil, []RawDreamProposal{
		raw(nil),
		raw(func(r *RawDreamProposal) { r.Excerpts = r.Excerpts[:2] }),
		raw(func(r *RawDreamProposal) { r.Text = runbookBody(repo, 2) }),
		raw(func(r *RawDreamProposal) { r.Text += "password = hunter2hunter2\n" }),
		raw(func(r *RawDreamProposal) { r.Title = "DEPLOY the API" }),
		raw(func(r *RawDreamProposal) { r.Scope = "personal" }),
		raw(func(r *RawDreamProposal) { r.Kind, r.Target, r.Text = "errata", rb.ID, "S2 takes a flag now." }),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0].Kind != "runbook" || kept[0].Target != "" || kept[0].Count != 3 || kept[1].Target != rb.ID {
		t.Fatalf("kept %+v", kept)
	}
	want := map[string]int{DreamDropFewSessions: 1, DreamDropFewSteps: 1, DreamDropSecret: 1, DreamDropTitleTaken: 1, DreamDropScope: 1}
	for k, n := range want {
		if dropped[k] != n {
			t.Errorf("dropped %v, want %v", dropped, want)
			break
		}
	}
	_ = domain.RunbookActive
}

// F-0734 crit. 1, 3, 7
func TestBuildDreamNotes_OffersTheRunbookKind(t *testing.T) {
	repo, proj, cache := notesProject(t, map[string]string{"a.go": "package a\n"})
	seedNotes(t, repo, proj, store.Note{ID: "N-0001", Title: "Alpha", Reason: "alpha body"})
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	old := seedRunbook(t, repo, proj, "Old procedure")
	if _, err := TransitionRunbook(repo, proj, old.ID, "", "gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := RetagRunbook(repo, proj, rb.ID, nil, []string{"cli"}, false, true, true); err != nil {
		t.Fatal(err)
	}
	_, parts, err := BuildDreamNotes(repo, proj, cache, "", notesFile, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	headings := doclang.Sections(doclang.Runbook, store.DocsLanguage(repo))
	for _, w := range append([]string{`"kind": "runbook"`, `"removed"`, `"keeps"`, "S1, S2", rb.ID + "  Deploy the API  [cli]", `"kind": "errata", "target": "RB-0001"`}, headings...) {
		if !strings.Contains(parts[0], w) {
			t.Errorf("the request lacks %q", w)
		}
	}
	if strings.Contains(parts[0], "Old procedure") {
		t.Error("a retired runbook is listed")
	}
}

// F-0734 crit. 2, 3
func TestBuildDreamPrompt_OffersTheRunbookKind(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	rb := seedRunbook(t, repo, proj, "Deploy the API")
	pass := dreamPassOf()
	pass.Runbooks = DreamRunbookLines(repo)
	got := BuildDreamPrompt(doclang.EN, pass, nil, nil, "", "answer.json")
	for _, w := range []string{"- runbook:", "S1, S2", "## Procedure", "3 sessions", rb.ID + "  Deploy the API", `"kind": "errata", "target": "RB-0001"`, "|runbook"} {
		if !strings.Contains(got, w) {
			t.Errorf("the prompt lacks %q", w)
		}
	}
}
