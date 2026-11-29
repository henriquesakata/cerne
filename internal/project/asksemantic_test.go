package project

import (
	"slices"
	"testing"
)

// F-0532 crit. 7: the three ask keys are declared in the ai group, in the
// project and host scopes, human-only, and the search is off by default.
func TestAskSemanticSettingsDeclared(t *testing.T) {
	projDir, _ := settingsFixture(t, "", "", false)
	view := ResolveSettings(projDir)
	for _, tc := range []struct {
		id, typ string
		def     any
	}{
		{"ask.semantic", "bool", false},
		{"ask.embed_url", "string", "http://localhost:11434"},
		{"ask.embed_model", "string", ""},
	} {
		s := findSetting(t, view, tc.id)
		if s.Type != tc.typ || s.Default != tc.def || s.Value != tc.def || s.Origin != OriginDefault {
			t.Errorf("%s = type %q, default %v, value %v from %s", tc.id, s.Type, s.Default, s.Value, s.Origin)
		}
		if !slices.Equal(s.Scopes, []string{ScopeProject, ScopeHost}) || s.Group != "ai" || s.Title == "" || s.Description == "" {
			t.Errorf("%s = scopes %v, group %q", tc.id, s.Scopes, s.Group)
		}
		if !s.HumanOnly || !SettingHumanOnly(tc.id) {
			t.Errorf("%s must be human-only", tc.id)
		}
	}
}

// F-0532 crit. 7: absent configuration is off, and a project value that is not
// true keeps it off whatever the host stores.
func TestAskSemanticOnlyWhenTrue(t *testing.T) {
	for _, tc := range []struct {
		name, project, host string
		want                bool
	}{
		{"unset", "", "", false},
		{"project on", "[ask]\nsemantic = true\n", "", true},
		{"host on", "", "[ask]\nsemantic = true\n", true},
		{"project off over host on", "[ask]\nsemantic = false\n", "[ask]\nsemantic = true\n", false},
		{"invalid project over host on", "[ask]\nsemantic = \"no\"\n", "[ask]\nsemantic = true\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projDir, _ := settingsFixture(t, tc.project, tc.host, false)
			if got := AskSemantic(projDir); got != tc.want {
				t.Errorf("AskSemantic = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAskEmbedReadsUrlAndModel(t *testing.T) {
	projDir, _ := settingsFixture(t, "[ask]\nembed_model = \"bge-m3\"\n", "", false)
	url, model := AskEmbed(projDir)
	if url != "http://localhost:11434" || model != "bge-m3" {
		t.Fatalf("AskEmbed = %q, %q", url, model)
	}
}
