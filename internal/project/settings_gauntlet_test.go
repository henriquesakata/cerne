package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func gauntletCernerc(t *testing.T, projDir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(projDir, ".cernerc"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestGauntletSettingDeclared pins F-0392 criterion 1: gates.gauntlet is a
// project-scope string with values on/off, default on, marked human-only.
func TestGauntletSettingDeclared(t *testing.T) {
	var s Setting
	for _, r := range settingsRegistry {
		if r.ID == "gates.gauntlet" {
			s = r
		}
	}
	if s.Type != "string" || s.Default != "on" || !slices.Equal(s.Scopes, []string{ScopeProject}) ||
		!slices.Equal(s.Enum, []string{"on", "off"}) || s.Title == "" || s.Description == "" || !s.HumanOnly {
		t.Fatalf("gates.gauntlet = %+v, want string, default on, scopes [project], enum [on off], human-only", s)
	}
	if !SettingHumanOnly("gates.gauntlet") || SettingHumanOnly("graph.enabled") || SettingHumanOnly("nope") {
		t.Error("SettingHumanOnly must be true only for gates.gauntlet")
	}
	// F-0449 crit. 3: the mirror's switch and destinations are the owner's too;
	// F-0502 crit. 1: so is the link-suggestion switch;
	// F-0503 crit. 1: and so is sending reference URLs to an archive service;
	// F-0515 crit. 1: and so are the approve and accept gates;
	// F-0516 crit. 14: and so are the paths and facets that always need a person;
	// F-0532 crit. 7: and so are the semantic ask switch, its server and its model;
	// F-0518 crit. 6, 12: and so are the risk gate's calibration and its proposal threshold;
	// F-0557 crit. 11: and so is whose identity signs the backend commits;
	// F-0618 crit. 11: and so is the dream pass's switch.
	// F-0643 crit. 3: and so is silencing the local-backend warning.
	// F-0698 crit. 7: and so is reading the delivered cards.
	// F-0633 crit. 7: and so is sharing the session digests through the backend.
	// F-0763 crit. 4: and so is linking a base.
	// F-0789 crit. 1: and so is who checks a bug an agent found.
	// F-0785 crit. 9: and so is whether the spec review shows or holds.
	humanOnly := []string{"ask.embed_model", "ask.embed_url", "ask.model", "ask.semantic", "dream.delivered_cards", "dream.enabled", "dream.share_digests", "features.enabled", "gates.accept", "gates.approve", "gates.bug_check", "gates.gauntlet", "gates.plan", "gates.risk_calibration", "gates.risk_human_facets", "gates.risk_human_paths", "gates.risk_relax_after", "gates.spec_review", "git.commit_as", "git.local_backend_ok", "knowledge.bases", "links.suggest", "mirror.enabled", "mirror.trackers", "references.archive", "usage.card_record"}
	for _, r := range settingsRegistry {
		if r.HumanOnly != slices.Contains(humanOnly, r.ID) {
			t.Errorf("%s: human-only = %v; want human-only exactly %v", r.ID, r.HumanOnly, humanOnly)
		}
	}
}

// TestGauntletSettingResolvesFromGates: the existing [gates] gauntlet line is
// the stored value, next to other [gates] keys.
func TestGauntletSettingResolvesFromGates(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", false)
	writeCernerc(t, projDir, baseCernerc+"[gates]\napprove = \"human\"\ngauntlet = \"off\"\n")
	got := findSetting(t, ResolveSettings(projDir), "gates.gauntlet")
	if got.Value != "off" || got.Origin != ScopeProject {
		t.Errorf("gates.gauntlet = %v from %s, want off from project", got.Value, got.Origin)
	}
	d, _ := settingsFixture(t, "", "", false)
	if got := findSetting(t, ResolveSettings(d), "gates.gauntlet"); got.Value != "on" || got.Origin != OriginDefault {
		t.Errorf("unset = %v from %s, want on from default", got.Value, got.Origin)
	}
}

// TestGauntletSettingWrites pins criterion 2: only the gauntlet line moves.
func TestGauntletSettingWrites(t *testing.T) {
	projDir, _ := settingsFixture(t, "[gates]\napprove = \"human\"\naccept = \"human\"\n", "", false)
	if err := SetSetting(projDir, "gates.gauntlet", ScopeProject, "off"); err != nil {
		t.Fatal(err)
	}
	if got := gauntletCernerc(t, projDir); !strings.Contains(got, "approve = \"human\"") || !strings.Contains(got, "accept = \"human\"") || !strings.Contains(got, "gauntlet = \"off\"") {
		t.Errorf("after set: %s", got)
	}
	if err := SetSetting(projDir, "gates.gauntlet", ScopeProject, "on"); err != nil {
		t.Fatal(err)
	}
	if got := gauntletCernerc(t, projDir); !strings.Contains(got, "gauntlet = \"on\"") || strings.Contains(got, "\"off\"") {
		t.Errorf("after set on: %s", got)
	}
	if err := UnsetSetting(projDir, "gates.gauntlet", ScopeProject); err != nil {
		t.Fatal(err)
	}
	if got := gauntletCernerc(t, projDir); strings.Contains(got, "gauntlet") || !strings.Contains(got, "approve = \"human\"") || !strings.Contains(got, "accept = \"human\"") {
		t.Errorf("after unset: %s", got)
	}

	bare, _ := settingsFixture(t, "", "", false)
	if err := SetSetting(bare, "gates.gauntlet", ScopeProject, "off"); err != nil {
		t.Fatal(err)
	}
	if got := gauntletCernerc(t, bare); !strings.Contains(got, "[gates]") {
		t.Errorf("no [gates] created: %s", got)
	}
	if cfg, _, err := LoadConfig(bare); err != nil || cfg.Gates.GauntletEnabled() {
		t.Errorf("config after set off: err=%v enabled=%v", err, cfg.Gates.GauntletEnabled())
	}
	if err := SetSetting(bare, "gates.gauntlet", ScopeHost, "off"); !errors.Is(err, ErrSettingScope) {
		t.Errorf("host scope: err = %v, want ErrSettingScope", err)
	}
}

// TestGauntletSettingInvalid pins criterion 3: "of" shows as a problem, the
// effective value is on, and the gate agrees.
func TestGauntletSettingInvalid(t *testing.T) {
	projDir, _ := settingsFixture(t, "[gates]\ngauntlet = \"of\"\n", "", false)
	got := findSetting(t, ResolveSettings(projDir), "gates.gauntlet")
	if got.Value != "on" || len(got.Invalid) != 1 {
		t.Errorf("gates.gauntlet = %v invalid %v, want on with one problem", got.Value, got.Invalid)
	}
	cfg, _, err := LoadConfig(projDir)
	if err != nil || !cfg.Gates.GauntletEnabled() {
		t.Errorf("gate for \"of\": err=%v enabled=%v, want on", err, cfg.Gates.GauntletEnabled())
	}
}

// TestGauntletUnsetLastGatesKey: removing the only [gates] key leaves a valid
// .cernerc with the top-level keys intact and the Gauntlet back on.
func TestGauntletUnsetLastGatesKey(t *testing.T) {
	projDir, _ := settingsFixture(t, "[gates]\ngauntlet = \"off\"\n", "", false)
	if err := UnsetSetting(projDir, "gates.gauntlet", ScopeProject); err != nil {
		t.Fatal(err)
	}
	got := gauntletCernerc(t, projDir)
	if strings.Contains(got, "gauntlet") || !strings.Contains(got, "project_id = \"p\"") || !strings.Contains(got, "backend = \"b\"") {
		t.Errorf("after unset of the last key: %q", got)
	}
	cfg, _, err := LoadConfig(projDir)
	if err != nil || !cfg.Gates.GauntletEnabled() {
		t.Errorf("file must stay valid TOML with the Gauntlet on: err=%v", err)
	}
	if v := findSetting(t, ResolveSettings(projDir), "gates.gauntlet"); v.Value != "on" || v.Origin != OriginDefault {
		t.Errorf("gates.gauntlet = %v from %s, want on from default", v.Value, v.Origin)
	}
}
