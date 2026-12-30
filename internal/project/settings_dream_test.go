package project

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
)

func dreamSetting(t *testing.T, id string) Setting {
	t.Helper()
	for _, r := range settingsRegistry {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("%s is not in the registry", id)
	return Setting{}
}

// F-0618 crit. 11
func TestDreamSettings_DeclaredAndRead(t *testing.T) {
	on := dreamSetting(t, "dream.enabled")
	if on.Group != "ai" || on.Type != "bool" || on.Default != false || !on.HumanOnly || on.Description == "" ||
		!slices.Equal(on.Scopes, []string{ScopeProject, ScopeHost}) {
		t.Fatalf("dream.enabled = %+v; want group ai, bool, off, human-only, project and host scoped", on)
	}
	if iv := dreamSetting(t, "dream.interval_days"); iv.Type != "int" || iv.Default != int64(7) || iv.Description == "" {
		t.Fatalf("dream.interval_days = %+v; want an int defaulting to 7", iv)
	}
	if f := dreamSetting(t, "dream.focus"); f.Type != "string" || f.Default != "" || f.MaxLen < 500 || f.Description == "" {
		t.Fatalf("dream.focus = %+v; want a long text defaulting to empty", f)
	}
	if !SettingHumanOnly("dream.enabled") || SettingHumanOnly("dream.focus") {
		t.Error("only dream.enabled is human-only")
	}

	projDir, _ := settingsFixture(t, "", "", false)
	if on, err := DreamEnabled(projDir); err != nil || on {
		t.Fatalf("default DreamEnabled = %v, %v; want false", on, err)
	}
	if DreamIntervalDays(projDir) != 7 || DreamFocus(projDir) != "" {
		t.Fatalf("defaults = %d, %q; want 7 and empty", DreamIntervalDays(projDir), DreamFocus(projDir))
	}
	for id, raw := range map[string]string{"dream.enabled": "true", "dream.interval_days": "14", "dream.focus": "Only the build matters here."} {
		if err := SetSetting(projDir, id, ScopeProject, raw); err != nil {
			t.Fatalf("set %s: %v", id, err)
		}
	}
	if on, err := DreamEnabled(projDir); err != nil || !on {
		t.Fatalf("DreamEnabled = %v, %v; want true", on, err)
	}
	if DreamIntervalDays(projDir) != 14 || DreamFocus(projDir) != "Only the build matters here." {
		t.Fatalf("read back %d, %q", DreamIntervalDays(projDir), DreamFocus(projDir))
	}
	if err := SetSetting(projDir, "dream.interval_days", ScopeProject, "0"); !errors.Is(err, ErrInvalidSettingValue) {
		t.Fatalf("interval 0: %v, want ErrInvalidSettingValue", err)
	}
}

// F-0801 crit. 12: class 2 of D-0010: on, of the integrations, anyone's to change.
func TestDreamNotesDueSetting(t *testing.T) {
	r := dreamSetting(t, "dream.notes_due")
	if r.Group != "integrations" || r.Type != "int" || r.Default != int64(5) || r.HumanOnly || !strings.Contains(r.Description, "tokens") || !slices.Equal(r.Scopes, []string{ScopeProject, ScopeHost}) {
		t.Fatalf("dream.notes_due = %+v; want group integrations, int, 5, open to agents, naming the token cost, project and host scoped", r)
	}
	projDir, _ := settingsFixture(t, "", "", false)
	if n := DreamNotesDue(projDir); n != 5 {
		t.Fatalf("default = %d, want 5", n)
	}
	for _, v := range []string{"0", "12"} {
		if err := SetSetting(projDir, "dream.notes_due", ScopeProject, v); err != nil {
			t.Fatal(err)
		}
		if n := DreamNotesDue(projDir); fmt.Sprint(n) != v {
			t.Fatalf("read back %d, want %s", n, v)
		}
	}
	if err := SetSetting(projDir, "dream.notes_due", ScopeProject, "-1"); !errors.Is(err, ErrInvalidSettingValue) {
		t.Fatalf("-1: %v, want ErrInvalidSettingValue", err)
	}
}

// F-0632 crit. 8
func TestDreamReviewFeedbackSetting(t *testing.T) {
	r := dreamSetting(t, "dream.review_feedback")
	if r.Group != "ai" || r.Type != "bool" || r.Default != false || r.Description == "" {
		t.Fatalf("dream.review_feedback = %+v; want group ai, bool, off, described", r)
	}
	projDir, _ := settingsFixture(t, "", "", false)
	if DreamReviewFeedback(projDir) {
		t.Fatal("default DreamReviewFeedback = true; want false")
	}
	if err := SetSetting(projDir, "dream.review_feedback", ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if !DreamReviewFeedback(projDir) {
		t.Fatal("DreamReviewFeedback = false after set true")
	}
}

// F-0633 crit. 7
func TestDreamShareDigestsSetting(t *testing.T) {
	r := dreamSetting(t, "dream.share_digests")
	if r.Group != "ai" || r.Type != "bool" || r.Default != false || r.Description == "" || !r.HumanOnly || !slices.Equal(r.Scopes, []string{ScopeProject}) {
		t.Fatalf("dream.share_digests = %+v; want group ai, bool, off, described, human-only, project scope only", r)
	}
	projDir, _ := settingsFixture(t, "", "", false)
	if DreamShareDigests(projDir) {
		t.Fatal("default DreamShareDigests = true; want false")
	}
	if err := SetSetting(projDir, "dream.share_digests", ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if !DreamShareDigests(projDir) {
		t.Fatal("DreamShareDigests = false after set true")
	}
}

// F-0698 crit. 7
func TestDreamDeliveredCardsSetting(t *testing.T) {
	r := dreamSetting(t, "dream.delivered_cards")
	if r.Group != "ai" || r.Type != "bool" || r.Default != false || !r.HumanOnly || !strings.Contains(r.Description, "tokens") {
		t.Fatalf("dream.delivered_cards = %+v; want group ai, bool, off, human-only, naming the token cost", r)
	}
	projDir, _ := settingsFixture(t, "", "", false)
	if DreamDeliveredCards(projDir) {
		t.Fatal("default DreamDeliveredCards = true; want false")
	}
	if err := SetSetting(projDir, "dream.delivered_cards", ScopeProject, "true"); err != nil {
		t.Fatal(err)
	}
	if !DreamDeliveredCards(projDir) {
		t.Fatal("DreamDeliveredCards = false after set true")
	}
	if !SettingHumanOnly("dream.delivered_cards") {
		t.Error("an agent must not turn the key on")
	}
}
