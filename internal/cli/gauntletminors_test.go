package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gauntlet"
)

// A pass answers both severities and proves each fix, or nothing is written.
func TestGauntletCriticMinorRefusals(t *testing.T) { // F-0788 crit. 1, 2, 3
	projDir, _, repoDir, res := criticFixture(t)
	for name, c := range map[string]struct {
		args []string
		want error // nil: a refusal of cobra's, matched by msg alone
		msg  string
	}{
		"no --minors":            {[]string{"--pass", "1", "--majors", "0"}, nil, "missing [minors]"},
		"no --majors":            {[]string{"--pass", "1", "--minors", "0"}, nil, "missing [majors]"},
		"neither":                {[]string{"--pass", "1"}, nil, "missing [majors minors]"},
		"--minors alone":         {[]string{"--minors", "0"}, nil, "missing [majors pass]"},
		"negative minors":        {[]string{"--pass", "1", "--majors", "0", "--minors=-1"}, gauntlet.ErrCriticMinors, "--minors -1"},
		"sum short":              {[]string{"--pass", "1", "--majors", "0", "--minors", "2", "--minor-limit", "a"}, gauntlet.ErrCriticSum, "--minors 2 but 1 dispositions (--minor-fixed, --minor-refuted, --minor-limit)"},
		"sum over":               {[]string{"--pass", "1", "--majors", "0", "--minors", "0", "--minor-refuted", "a"}, gauntlet.ErrCriticSum, "--minors 0 but 1"},
		"minor without --pass":   {[]string{"--minor-fixed", provedFix}, errGauntletCriticFlags, "--minors"},
		"refuted without --pass": {[]string{"--minor-refuted", "a"}, errGauntletCriticFlags, ""},
		"limit without --pass":   {[]string{"--minor-limit", "a"}, errGauntletCriticFlags, ""},
		"major no proof":         {[]string{"--pass", "1", "--majors", "1", "--fixed", "guard added", "--minors", "0"}, gauntlet.ErrCriticProof, `--fixed "guard added"`},
		"minor no proof":         {[]string{"--pass", "1", "--majors", "0", "--minors", "1", "--minor-fixed", "a; b | proof: the test"}, gauntlet.ErrCriticProof, `--minor-fixed "a; b | proof: the test"`},
	} {
		out, err := execCerne(t, append(append([]string{"gauntlet", "critic", "F-0001"}, c.args...), "--no-push", "--dir", projDir)...)
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) || !strings.Contains(fmt.Sprint(err), c.msg) {
			t.Errorf("%s: err=%v out=%s", name, err, out)
		}
	}
	if evs := criticEvents(t, repoDir); len(evs) != 0 {
		t.Errorf("a refusal recorded %+v", evs)
	}
	if b, _ := os.ReadFile(res); string(b) != recordResultPT {
		t.Errorf("a refusal wrote:\n%s", b)
	}
}

// A pass recorded before the minors existed: rewriting the line asks for
// nothing new, recording it again does.
func TestGauntletCriticOldPass(t *testing.T) { // F-0788 crit. 1, 4
	projDir, _, repoDir, res := criticFixture(t)
	old := gauntlet.CriticPass{N: 1, Majors: 1, Fixed: []string{provedFix}}
	if _, err := app.RecordCriticPass(repoDir, projDir, "F-0001", old); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--no-push", "--dir", projDir); err != nil {
		t.Fatalf("rewrite: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(res); !strings.Contains(string(b), "aceitos como limite 0; menores: sem registro\n") {
		t.Errorf("result:\n%s", b)
	}
	if _, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "1", "--majors", "0", "--no-push", "--dir", projDir); err == nil || !strings.Contains(err.Error(), "missing [minors]") {
		t.Errorf("record again without --minors: %v", err)
	}
	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "2", "--majors", "0", "--minors", "3",
		"--minor-fixed", provedFix, "--minor-refuted", "x.go:3", "--minor-limit", "teto", "--no-push", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := "; menores: 3 em 1 passada (r2 3), sem registro em r1 — corrigidos 1 (r2: " + provedFix + "); refutados 1 (r2: x.go:3); aceitos como limite 1 (r2: teto)\n"
	if b, _ := os.ReadFile(res); !strings.Contains(string(b), want) {
		t.Errorf("result lacks %q:\n%s", want, b)
	}
}

func TestGauntletLogMinors(t *testing.T) { // F-0788 crit. 8
	projDir, repoDir := gauntletFixture(t)
	recordPass(t, projDir, "uma\n")
	recordPass(t, projDir, "duas\n")
	minors := 3
	for _, p := range []gauntlet.CriticPass{
		{N: 1, Majors: 1, Fixed: []string{provedFix}},
		{N: 2, Minors: &minors, MinorFixed: []string{provedFix}, MinorLimits: []string{"a", "b"}},
	} {
		if _, err := app.RecordCriticPass(repoDir, projDir, "F-0001", p); err != nil {
			t.Fatal(err)
		}
	}
	out, err := execCerne(t, "gauntlet", "log", "F-0001", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"  critic: 1 major (1 fixed, 0 refuted, 0 limits); minors: no record\n",
		"  critic: 0 majors (0 fixed, 0 refuted, 0 limits); 3 minors (1 fixed, 0 refuted, 2 limits)\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	out, err = execCerne(t, "gauntlet", "log", "F-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var doc struct {
		Passes []struct {
			Critic map[string]any `json:"critic"`
		} `json:"passes"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || len(doc.Passes) != 2 {
		t.Fatalf("%v\n%s", err, out)
	}
	for i, want := range []map[string]any{
		{"minors": nil, "minor_fixed": nil, "minor_refuted": nil, "minor_limits": nil},
		{"minors": 3.0, "minor_fixed": 1.0, "minor_refuted": 0.0, "minor_limits": 2.0},
	} {
		for k, v := range want {
			if got, ok := doc.Passes[i].Critic[k]; !ok || got != v {
				t.Errorf("pass %d %s = %v (present %v), want %v", i+1, k, got, ok, v)
			}
		}
	}
}

// With no 'gauntlet pass' note the log lists nothing, and must not read as if
// the critic's record were lost.
func TestGauntletLogCriticWithoutNotes(t *testing.T) { // F-0788 crit. 8
	projDir, repoDir := gauntletFixture(t)
	log := func() string {
		out, err := execCerne(t, "gauntlet", "log", "F-0001", "--dir", projDir)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	const none = "F-0001 has no pass of 'cerne gauntlet pass' recorded and no round in its result"
	if out := log(); !strings.Contains(out, none+"\n") {
		t.Errorf("no pass at all: %s", out)
	}
	for _, n := range []int{1, 2} {
		if _, err := app.RecordCriticPass(repoDir, projDir, "F-0001", gauntlet.CriticPass{N: n}); err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("%s; 'cerne gauntlet critic' recorded %d, listed here only with the notes of 'cerne gauntlet pass'\n", none, n)
		if out := log(); !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
}
