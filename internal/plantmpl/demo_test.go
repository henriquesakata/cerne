package plantmpl

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
)

// F-0803 crit. 19: the demo project's five plans follow the new model.
func TestDemoPlansFollowTheModel(t *testing.T) {
	plans, err := filepath.Glob("../../examples/demo/content/features/*/plan.md")
	if err != nil || len(plans) != 5 {
		t.Fatalf("demo plans = %d (%v), want 5", len(plans), err)
	}
	for _, p := range plans {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !doccheck.HasRealContent(data) {
			t.Errorf("%s reads as empty", p)
		}
		for _, h := range headings(string(data)) {
			if !slices.Contains(doclang.Sections(doclang.Plan, doclang.EN), h) {
				t.Errorf("%s: section %q is not of the model", p, h)
			}
		}
	}
}
