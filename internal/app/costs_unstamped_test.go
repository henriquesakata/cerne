package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// TestCostsUnstamped: the period's deliveries with no stamped cost are listed
// by id and title, whatever the filters; epics and other periods stay out.
func TestCostsUnstamped(t *testing.T) { // F-0703 crit. 13
	repo := t.TempDir()
	day := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	seed := func(id, parent string, at time.Time, stamped bool) {
		f := store.Feature{ID: id, Title: "Title " + id, Parent: parent, State: domain.StateImplemented, CreatedAt: at, UpdatedAt: at}
		if err := store.SaveFeature(repo, f); err != nil {
			t.Fatal(err)
		}
		if err := store.AppendEvent(repo, domain.Event{ID: "c" + id, EntityID: id, Type: "feature.completed", At: at}); err != nil {
			t.Fatal(err)
		}
		if !stamped {
			return
		}
		r := cost.Report{ID: id, Counters: cost.Counters{Input: 5}, Messages: 1, Sessions: 1, ByModel: map[string]cost.Counters{"claude-opus-5-5": {Input: 5}}}
		body, err := cost.Stamp("# "+id+"\n\n## Resultado\n\nOk.\n", r)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(repo, "content", "features", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "result.md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seed("E-0001", "", day, false) // an epic: it has a child
	seed("T-0001", "E-0001", day, true)
	seed("F-0001", "", day, false)
	seed("F-0002", "", day.AddDate(0, 0, -30), false) // outside the period
	q := CostsQuery{Since: day, Until: day, Model: "gpt-5"}
	rep, err := Costs(repo, q, day)
	if err != nil {
		t.Fatal(err)
	}
	if want := []CostUnstamped{{ID: "F-0001", Title: "Title F-0001"}}; !reflect.DeepEqual(rep.Unstamped, want) {
		t.Fatalf("unstamped = %+v, want %+v", rep.Unstamped, want)
	}
	if c := rep.Coverage; len(rep.Unstamped) != c.Delivered-c.Epics-c.Stamped {
		t.Fatalf("coverage = %+v does not add up with %d unstamped", c, len(rep.Unstamped))
	}

	seed("F-0001", "", day, true)
	rep, err = Costs(repo, CostsQuery{Since: day, Until: day}, day)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"unstamped":[]`) {
		t.Fatalf("with none, the report must say [], got %+v", rep.Unstamped)
	}
}
