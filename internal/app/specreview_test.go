package app

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const reviewSpec = "# Card\n\n**Level:** standard\n"

// reviewFixture is a bare backend and project: one spec, the given round
// files (a "" body makes an unreadable directory) and [gates] text.
func reviewFixture(t *testing.T, gates, spec string, rounds map[string]string) (repoDir, projDir string) {
	t.Helper()
	t.Setenv("CERNE_CONFIG_DIR", t.TempDir())
	repoDir, projDir = t.TempDir(), t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(projDir, ".cernerc"), []byte("[gates]\n"+gates+"\n"), 0o644))
	must(os.MkdirAll(filepath.Dir(FeatureDocPath(repoDir, "F-0001", "spec.md")), 0o755))
	must(os.WriteFile(FeatureDocPath(repoDir, "F-0001", "spec.md"), []byte(spec), 0o644))
	dir := filepath.Join(repoDir, "content", "artifacts", "F-0001")
	must(os.MkdirAll(dir, 0o755))
	for name, body := range rounds {
		if body == "" {
			must(os.Mkdir(filepath.Join(dir, name), 0o755))
			continue
		}
		must(os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644))
	}
	return repoDir, projDir
}

func reviewSHA(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))[:8] }

// F-0785 crit. 5
func TestSpecReviewState(t *testing.T) {
	same, old := reviewSHA(reviewSpec), "0badc0de"
	agent := func(at, sha, tail, findings string) string {
		return "# Spec review: T (F-0001)\n\npreamble\n\nRodada: " + at + " · spec sha256:" + sha + tail + "\n\n---\n\n" + findings + "\n"
	}
	screen := "# Roast\n\nRodada: 2026-12-28T18:02:00Z · spec sha256:" + same + " — x\n\n## C\n\nfine\n"
	for _, c := range []struct {
		name   string
		rounds map[string]string
		want   string // state|date|verdict|screen
	}{
		{"none", nil, "none|||false"},
		{"same", map[string]string{"spec-review-a.md": agent("2026-12-28T18:02:00Z", same, " · verdict:approve", "ok")}, "same|2026-12-28T18:02|approve|false"},
		{"changed", map[string]string{"spec-review-a.md": agent("2026-12-28T18:02:00Z", old, " · verdict:request-changes", "no")}, "changed|2026-12-28T18:02|request-changes|false"},
		{"earlier text", map[string]string{"spec-review-a.md": agent("2026-12-28T18:02:00Z", same, " · verdict:approve · text:earlier", "ok")}, "changed|2026-12-28T18:02|approve|false"},
		{"screen", map[string]string{"roast-a.md": screen}, "same|2026-12-28T18:02||true"},
		{"legacy stampless", map[string]string{"roast.md": "# Roast\n\nno stamp\n"}, "unknown|||true"},
		{"unreadable ignored", map[string]string{"spec-review-z.md": ""}, "none|||false"},
		{"no verdict", map[string]string{"spec-review-a.md": agent("2026-12-28T18:02:00Z", same, " · verdict:maybe", "x")}, "same|2026-12-28T18:02||false"},
		{"sha in findings", map[string]string{"spec-review-a.md": "# Spec review\n\nhand written\n\n---\n\nRodada: 2026-12-28T18:02:00Z · spec sha256:" + old + " · verdict:approve\n"}, "unknown|||false"},
		{"latest wins, undated last", map[string]string{
			"roast.md":         "# Roast\n\nno stamp\n",
			"roast-a.md":       screen,
			"spec-review-a.md": agent("2026-12-29T09:00:00Z", old, " · verdict:request-changes", "no"),
		}, "changed|2026-12-29T09:00|request-changes|false"},
	} {
		repoDir, projDir := reviewFixture(t, "", reviewSpec, c.rounds)
		r := SpecReviewOf(repoDir, projDir, "F-0001")
		if r == nil {
			t.Errorf("%s: no state", c.name)
			continue
		}
		at := ""
		if r.At != nil {
			at = r.At.UTC().Format("2006-01-02T15:04")
		}
		if got := fmt.Sprintf("%s|%s|%s|%v", r.State, at, r.Verdict, r.Screen); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// F-0785 crit. 6
func TestSpecReviewOmitted(t *testing.T) {
	for _, c := range []struct{ name, gates, spec string }{
		{"light", `approve = "human"`, "# Card\n\n**Level:** light\n"},
		{"no level line", `approve = "human"`, "# Card\n\ntext\n"},
		{"key off", `spec_review = "off"`, reviewSpec},
	} {
		repoDir, projDir := reviewFixture(t, c.gates, c.spec, nil)
		if r := SpecReviewOf(repoDir, projDir, "F-0001"); r != nil {
			t.Errorf("%s: state = %+v, want none", c.name, r)
		}
	}
	// F-0810 crit. 2: under review every level owes a round, so the line shows.
	light, lightProj := reviewFixture(t, "", "# Card\n\n**Level:** light\n", nil)
	if r := SpecReviewOf(light, lightProj, "F-0001"); r == nil || r.State != ReviewNone {
		t.Errorf("light under review: %+v", r)
	}
	repoDir, projDir := reviewFixture(t, `spec_review = "required"`, "# Card\n\n**Nível:** avançado\n", nil)
	if r := SpecReviewOf(repoDir, projDir, "F-0001"); r == nil || r.State != "none" {
		t.Errorf("required, advanced: %+v", r)
	}
}

// F-0785 crit. 7: the tracker's approval refuses over the same list.
func TestTrackerApproveBlockedBySpecReview(t *testing.T) {
	repoDir, projDir := reviewFixture(t, `spec_review = "required"`, reviewSpec, nil)
	if err := store.SaveFeature(repoDir, store.Feature{ID: "F-0001", Title: "x", State: domain.StateCandidate}); err != nil {
		t.Fatal(err)
	}
	if got := trackerApproveBlocked(repoDir, projDir, "F-0001"); !strings.Contains(got, "spec-unreviewed: ") {
		t.Errorf("blocked = %q", got)
	}
}
