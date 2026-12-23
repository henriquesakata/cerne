package refresh

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/skills"
)

// F-0722 crit. 7: a project with the block an older release wrote is renewed
// to the new one, the old block being recognized as cerne's own.
func TestOldPointerBlockIsRenewed(t *testing.T) {
	dir := fixtureV0143(t)
	if v := Classify(dir, hooks.ProviderCodex, true); v.State != Renewable {
		t.Fatalf("state = %v (unknown %v), want Renewable", v.State, v.Unknown)
	}
	if _, err := skills.Install(dir, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "cerne next") {
		t.Fatalf("the block was not swapped:\n%s", b)
	}
}
