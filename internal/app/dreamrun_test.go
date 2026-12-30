package app

import (
	"testing"
	"time"
)

// F-0731 crit. 1, 2
func TestIngestDream_TheEventCarriesHowThePassRan(t *testing.T) {
	repo, proj, _ := newFeatureBackend(t)
	run := DreamRun{Version: "1.2.3", Mode: "byo-key", Model: "m-1", InputTokens: 100, OutputTokens: 20}
	if _, err := IngestDream(repo, proj, t.TempDir(), dreamPassOf(), nil, nil, run, dreamNow); err != nil {
		t.Fatal(err)
	}
	p := dreamEvent(t, repo, "dream.ingested").Payload
	for k, want := range map[string]string{"version": "1.2.3", "mode": "byo-key", "model": "m-1", "input_tokens": "100", "output_tokens": "20", "created_at": dreamNow.UTC().Format(time.RFC3339Nano)} {
		if p[k] != want {
			t.Errorf("%s = %q, want %q", k, p[k], want)
		}
	}
	for _, k := range []string{"work", "pass", "shared", "unmeasured"} {
		if v, ok := p[k]; ok {
			t.Errorf("empty field %s was written as %q", k, v)
		}
	}
}

// F-0731 crit. 1, 2, 4
func TestIngestDreamNotes_TheEventCarriesHowThePassRan(t *testing.T) {
	repo, proj, pass := notesFilterFixture(t)
	run := DreamRun{Version: "1.2.3", Mode: "delegation", Work: "W-0009", Pass: "abc", Shared: true, Unmeasured: "why"}
	if _, err := IngestDreamNotes(repo, proj, pass, []int{1}, nil, run, dreamNow); err != nil {
		t.Fatal(err)
	}
	p := dreamEvent(t, repo, "dream.notes_ingested").Payload
	for k, want := range map[string]string{"version": "1.2.3", "mode": "delegation", "work": "W-0009", "pass": "abc", "shared": "true", "unmeasured": "why"} {
		if p[k] != want {
			t.Errorf("%s = %q, want %q", k, p[k], want)
		}
	}
	for _, k := range []string{"model", "input_tokens", "output_tokens"} {
		if v, ok := p[k]; ok {
			t.Errorf("%s = %q on a pass with no tokens: never zero", k, v)
		}
	}
}
