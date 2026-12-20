package stats

import (
	"testing"
	"time"
)

func rw(spec, plan, reverts, renewed int, level string, facets ...string) *Rework {
	return &Rework{Amendments: map[string]int{"spec": spec, "plan": plan}, Reverts: reverts, Renewed: renewed, Level: level, Facets: facets}
}

var reworkNow = time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC) // a Monday

func rdel(id string, daysAgo int, w *Rework) ProcessSample {
	return ProcessSample{ID: id, CompletedAt: reworkNow.AddDate(0, 0, -daysAgo), Excluded: "no_cost", Rework: w}
}

// F-0690 crit. 2: weekly median rework and share with any rework.
func TestReworkWeekly(t *testing.T) {
	r := ComputeProcess([]ProcessSample{
		rdel("F-0001", 7, rw(0, 0, 0, 0, "")), // week of Apr 27
		rdel("F-0002", 7, rw(1, 1, 0, 0, "")),
		rdel("F-0003", 7, rw(0, 0, 1, 2, "")),
		rdel("F-0004", 0, rw(0, 0, 0, 0, "")),
	}, nil, reworkNow).Rework
	if len(r.Weeks) != 2 || r.Weeks[0].N != 3 || r.Weeks[0].Median != 2 || r.Weeks[0].Share != 2.0/3 || r.Weeks[1].Median != 0 || r.Weeks[1].Share != 0 {
		t.Fatalf("weeks = %+v", r.Weeks)
	}
	if r.N != 4 {
		t.Fatalf("n = %d, want 4", r.N)
	}
}

// F-0690 crit. 3: cuts by level and by facet; two facets count in both.
func TestReworkCuts(t *testing.T) {
	r := ComputeProcess([]ProcessSample{
		rdel("F-0001", 1, rw(2, 0, 0, 0, "leve", "ui")),
		rdel("F-0002", 1, rw(0, 0, 0, 0, "padrão", "ui", "process")),
		rdel("F-0003", 1, rw(0, 0, 4, 0, "padrão")),
		rdel("F-0004", 1, rw(0, 0, 0, 0, "")),
	}, nil, reworkNow).Rework
	level := map[string]ReworkCut{}
	for _, c := range r.Levels {
		level[c.Key] = c
	}
	if level["leve"].Median != 2 || level["padrão"].N != 2 || level["padrão"].Median != 2 || level["padrão"].Share != 0.5 || level["none"].N != 1 {
		t.Fatalf("levels = %+v", r.Levels)
	}
	if len(r.Facets) != 3 || r.Facets[0].Key != "process" || r.Facets[1].Key != "ui" || r.Facets[1].N != 2 || r.Facets[2].Key != "none" || r.Facets[2].N != 2 {
		t.Fatalf("facets = %+v", r.Facets)
	}
}

// F-0690 crit. 4: top 10 of the last 8 weeks, by rework then id, with counters.
func TestReworkTop(t *testing.T) {
	ss := []ProcessSample{rdel("F-0900", 70, rw(9, 0, 0, 0, "")), rdel("F-0901", 1, rw(0, 0, 0, 0, ""))} // outside window; no rework
	for i := 0; i < 11; i++ {
		ss = append(ss, rdel("F-01"+string(rune('0'+i/10))+string(rune('0'+i%10)), 3, rw(1, 0, 0, 0, "")))
	}
	ss = append(ss, rdel("F-0500", 2, rw(1, 1, 1, 1, "")))
	r := ComputeProcess(ss, nil, reworkNow).Rework
	if len(r.Top) != 10 || r.Top[0].ID != "F-0500" || r.Top[0].Total != 4 || r.Top[0].Reverts != 1 || r.Top[0].Renewed != 1 || r.Top[0].Amendments["plan"] != 1 {
		t.Fatalf("top = %+v", r.Top)
	}
	if r.Top[1].ID != "F-0100" || r.Top[9].ID != "F-0108" {
		t.Fatalf("tie order = %s .. %s", r.Top[1].ID, r.Top[9].ID)
	}
}

// F-0690 crit. 1, 4: an epic's amendments are real cycle rework — it is in the
// series and in the top, though out of the cost sample.
func TestReworkCountsEpics(t *testing.T) {
	e := rdel("E-0005", 2, rw(2, 0, 0, 0, ""))
	e.Excluded = "epic"
	r := ComputeProcess([]ProcessSample{e}, nil, reworkNow).Rework
	if r.N != 1 || len(r.Weeks) != 1 || r.Weeks[0].N != 1 || len(r.Top) != 1 || r.Top[0].ID != "E-0005" || r.ExcludedNoCycle != 0 {
		t.Fatalf("rework = %+v, want the epic in n, week and top", r)
	}
}

// F-0690 crit. 3: the cuts cover the top's window; the weekly series is the whole history.
func TestReworkCutsUseTopWindow(t *testing.T) {
	r := ComputeProcess([]ProcessSample{
		rdel("F-0001", 140, rw(3, 0, 0, 0, "leve", "ui")), // 20 weeks old
		rdel("F-0002", 2, rw(1, 0, 0, 0, "padrão", "ui")),
	}, nil, reworkNow).Rework
	if len(r.Weeks) != 2 || len(r.Levels) != 1 || r.Levels[0].Key != "padrão" || r.Facets[0].N != 1 {
		t.Fatalf("weeks %d levels %+v facets %+v, want 2 weeks and only the recent delivery in the cuts", len(r.Weeks), r.Levels, r.Facets)
	}
}

// F-0690 crit. 5: no cycle events is out of the series and counted.
func TestReworkNoCycleCounted(t *testing.T) {
	r := ComputeProcess([]ProcessSample{
		{ID: "F-0001", CompletedAt: reworkNow, Excluded: "no_cost"},
		rdel("F-0003", 1, rw(0, 0, 0, 0, "")),
	}, nil, reworkNow).Rework
	if r.N != 1 || r.ExcludedNoCycle != 1 {
		t.Fatalf("rework = %+v, want n 1, excluded_no_cycle 1", r)
	}
}
