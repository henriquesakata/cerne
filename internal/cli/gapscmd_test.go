package cli

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/app"
)

// gapsFixture is a project whose query log holds a gap asked twice, one
// filled afterwards and one old miss.
func gapsFixture(t *testing.T) (projDir string) {
	t.Helper()
	projDir, _, repoDir := setupProject(t)
	cache := filepath.Dir(repoDir)
	now := time.Now()
	app.RecordQuery(cache, now.Add(-30*24*time.Hour), "search", "cli", "human", "ancient", 0, nil)
	app.RecordQuery(cache, now.Add(-3*time.Hour), "search", "mcp", "agent", "Kubernetes", 0, nil)
	app.RecordQuery(cache, now.Add(-2*time.Hour), "ask", "mcp", "agent", "kubernetes", 0, nil)
	app.RecordQuery(cache, now.Add(-2*time.Hour), "search", "mcp", "agent", "redis", 0, nil)
	app.RecordQuery(cache, now.Add(-1*time.Hour), "search", "mcp", "agent", "redis", 3, nil)
	return projDir
}

// F-0604 crit. 1, 2, 4, 5: the list, what left it, the scope line, the next step.
func TestGapsText(t *testing.T) {
	proj := gapsFixture(t)
	out, err := execCerne(t, "gaps", "--dir", proj)
	if err != nil {
		t.Fatalf("gaps: %v\n%s", err, out)
	}
	for _, want := range []string{
		// crit. 1: normalized and counted
		"1 query left the list",  // crit. 2
		"this machine",           // crit. 4
		"other machines",         // crit. 4
		"since ",                 // crit. 4: first line of the log
		`cerne search "<query>"`, // crit. 5
		"cerne note new",         // crit. 5
		"note_new",               // crit. 5
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	const hour = `\d{4}-\d\d-\d\d \d\d:\d\d`
	if !regexp.MustCompile(`2x  kubernetes  \(first ` + hour + `, last ` + hour + `\)`).MatchString(out) { // crit. 1: the hours
		t.Errorf("no first/last hours on the kubernetes line:\n%s", out)
	}
	if strings.Contains(out, "redis") && !strings.Contains(out, "left the list") {
		t.Errorf("filled query listed:\n%s", out)
	}
	if strings.Contains(out, "ancient") {
		t.Errorf("a miss outside the window listed:\n%s", out)
	}
}

// F-0604 crit. 3: N from 1 to 365; another value is refused with the range.
func TestGapsDaysRange(t *testing.T) {
	proj, _, _ := setupProject(t)
	for _, d := range []string{"0", "366", "-1", "x"} {
		out, err := execCerne(t, "gaps", "--days", d, "--dir", proj)
		if err == nil || !strings.Contains(err.Error()+out, "1 to 365") {
			t.Errorf("--days %s: err = %v, out = %q", d, err, out)
		}
	}
	for _, d := range []string{"1", "365"} {
		if out, err := execCerne(t, "gaps", "--days", d, "--dir", proj); err != nil {
			t.Errorf("--days %s: %v\n%s", d, err, out)
		}
	}
}

// F-0604 crit. 4: with no log it says so and exits zero.
func TestGapsNoLog(t *testing.T) {
	proj, _, _ := setupProject(t)
	out, err := execCerne(t, "gaps", "--dir", proj)
	if err != nil || !strings.Contains(out, "No queries recorded on this machine yet") {
		t.Errorf("err = %v, out = %q", err, out)
	}
}

// F-0604 crit. 6: --json carries the list, the filled count, the window and the log's first hour.
func TestGapsJSON(t *testing.T) {
	proj := gapsFixture(t)
	out, _, err := execCerneSplit(t, "gaps", "--json", "--dir", proj)
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Days     int              `json:"days"`
		Gaps     []map[string]any `json:"gaps"`
		Filled   int              `json:"filled"`
		LogSince *time.Time       `json:"log_since"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if r.Days != 7 || len(r.Gaps) != 1 || r.Gaps[0]["query"] != "kubernetes" || r.Filled != 1 || r.LogSince == nil {
		t.Errorf("report = %+v\n%s", r, out)
	}
	empty, _, _ := setupProject(t)
	out, _, _ = execCerneSplit(t, "gaps", "--json", "--dir", empty)
	if !strings.Contains(out, `"log_since": null`) || !strings.Contains(out, `"gaps": []`) {
		t.Errorf("no log:\n%s", out)
	}
}
