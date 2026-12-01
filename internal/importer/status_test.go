package importer

import "testing"

// statusCases pairs a spec status line with the state both importers must give
// it when nothing else (plan, result) speaks.
var statusCases = []struct {
	line, want string
}{
	{"Status: done", "implemented"},
	{"**Status:** implemented", "implemented"},
	{"Status: Complete", "implemented"},
	{"Status: shipped", "implemented"},
	{"Status: merged", "implemented"},
	{"Status: released in v2", "implemented"},
	{"Status: concluído", "implemented"},
	{"Status: incomplete", "candidate"},
	{"Status: not implemented", "candidate"},
	{"Status: unimplemented", "candidate"},
	{"Status: not merged yet", "candidate"},
	{"Status: não concluído", "candidate"},
	{"Status: in progress", "candidate"},
	{"Status: superseded by X", "superseded"},
	{"Status: abandoned", "superseded"},
	{"Status: cancelled", "superseded"},
	{"Status: canceled", "superseded"},
	{"Status: rejected", "superseded"},
	{"Status: dropped", "superseded"},
	{"Status: cancelada", "superseded"},
	{"The status: done is only prose mid-line", "candidate"},
}

func TestFeatureStateStatusLine(t *testing.T) {
	// F-0541 crit. 3
	for _, tc := range statusCases {
		if got := featureState([]byte("# T\n\n"+tc.line+"\n"), false, false); got != tc.want {
			t.Errorf("case importer %q: %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestSuperpowersStateStatusLine(t *testing.T) {
	// F-0541 crit. 3
	for _, tc := range statusCases {
		if got := superpowersState([]byte("# T\n\n"+tc.line+"\n"), nil, false); got != tc.want {
			t.Errorf("superpowers %q: %q, want %q", tc.line, got, tc.want)
		}
	}
	for line, want := range map[string]string{
		"Status: approved":     "approved",
		"**Status:** Aprovado": "approved",
		"Status: not approved": "candidate",
		"Status: unapproved":   "candidate",
	} {
		if got := superpowersState([]byte("# T\n\n"+line+"\n"), nil, false); got != want {
			t.Errorf("superpowers %q: %q, want %q", line, got, want)
		}
	}
	// With a plan, the plan's checkboxes decide an approved spec.
	if got := superpowersState([]byte("Status: approved\n"), []byte("- [x] a\n- [ ] b\n"), true); got != "in_development" {
		t.Errorf("approved spec with a half-ticked plan: %q", got)
	}
}
