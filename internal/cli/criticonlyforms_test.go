package cli

import (
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
)

// The check teaches the critic-only form in each language, and what it teaches
// reads as that form once its reason is written.
// F-0772 crit. 1
func TestApproveCheckTeachesCriticOnly(t *testing.T) {
	for l, line := range map[doclang.Lang]string{
		doclang.PT: "  Barra: só o crítico (<motivo>)\n",
		doclang.EN: "  Bar: critic only (<reason>)\n",
	} {
		if !strings.Contains(barForms[l], line) {
			t.Errorf("forms of %v lack %q:\n%s", l, line, barForms[l])
		}
		written := strings.NewReplacer("<motivo>", "regra de gate", "<reason>", "a gate rule").Replace(line)
		if !doccheck.BarCriticOnly([]byte(strings.TrimSpace(written) + "\n")) {
			t.Errorf("%q does not read as critic only", written)
		}
	}
}
