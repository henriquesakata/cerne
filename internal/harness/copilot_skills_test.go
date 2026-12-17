package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

func copilotOnly(t *testing.T, it Item) {
	t.Helper()
	if len(it.Consumers) != 1 || it.Consumers[0] != "copilot" {
		t.Errorf("%s: consumers %v, want [copilot]", it.Name, it.Consumers)
	}
}

// F-0624 crit. 4
func TestCopilotSkills(t *testing.T) {
	proj, cp := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(proj, ".github", "skills", "team", "SKILL.md"), "# team\n")
	writeFile(t, filepath.Join(cp, "skills", "mine", "SKILL.md"), "# mine\n")
	if _, err := skills.Install(proj, hooks.ProviderCopilot); err != nil {
		t.Fatal(err)
	}
	opts := Options{ProjDir: proj, Home: t.TempDir(), CopilotHome: cp}

	inv := Inspect(opts)
	team, ok := findItem(inv, "skills", "team")
	if !ok || team.Origin != OriginCopilotProject || team.State != StateConfigured || team.OutsideRepo {
		t.Errorf("team skill: %+v (found %v)", team, ok)
	}
	copilotOnly(t, team)
	mine, ok := findItem(inv, "skills", "mine")
	if !ok || mine.Origin != OriginCopilotUser || mine.State != StateConfigured || !mine.OutsideRepo {
		t.Errorf("user skill: %+v (found %v)", mine, ok)
	}
	copilotOnly(t, mine)

	// Claude Code is connected, so Copilot reads the managed copy in
	// .claude/skills (F-0630): that item shares the state of the
	// "copilot: skill" row.
	authoring := filepath.Join(proj, ".claude", "skills", "cerne-authoring", "SKILL.md")
	check := func(want, fix string) {
		t.Helper()
		var found bool
		for _, it := range Inspect(opts).Classes[2].Items {
			if it.Name == "cerne-authoring" && it.Origin == OriginLocal {
				found = true
				if it.State != want || it.Fix != fix {
					t.Errorf("managed skill state/fix %s/%q, want %s/%q", it.State, it.Fix, want, fix)
				}
			}
		}
		if !found {
			t.Errorf("managed copilot skill absent from the skills class")
		}
		row, _ := findItem(Inspect(opts), "providers", "copilot: skill")
		if row.State != want && want != StateConfigured {
			t.Errorf("provider row %s differs from the item %s", row.State, want)
		}
	}
	check(StateOK, "")
	writeFile(t, authoring, "# drifted\n")
	check(StateDivergent, "cerne skill install")
	if err := os.Remove(authoring); err != nil {
		t.Fatal(err)
	}
	check(StateMissing, "cerne skill install")
}

// Empty CopilotHome lists no user skills.
// F-0624 crit. 3
func TestCopilotSkillsSkippedWithoutHome(t *testing.T) {
	cp := t.TempDir()
	writeFile(t, filepath.Join(cp, "skills", "mine", "SKILL.md"), "# mine\n")
	if _, ok := findItem(Inspect(Options{ProjDir: t.TempDir()}), "skills", "mine"); ok {
		t.Error("user skill listed with an empty CopilotHome")
	}
}
