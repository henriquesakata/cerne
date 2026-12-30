package guide

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// F-0803 crit. 6, 16: the guide answers what goes in a plan, which card needs
// one and when to write one that is not required.
func TestGuideExplainsThePlan(t *testing.T) {
	for _, q := range []string{"what goes in a plan", "which card needs a plan", "o que vai no plano"} {
		got := Search(Corpus(&cobra.Command{Use: "cerne"}), q, 1)
		if len(got) == 0 || !strings.HasPrefix(got[0].Title, "What goes in a plan") {
			t.Fatalf("%q: rank 1 is not the entry: %+v", q, got)
		}
		for _, want := range []string{
			"Rules that apply here", "Regras que valem aqui", "Traps", "Armadilhas", "Order", "Ordem",
			"one line", "only when there is a rule, a trap or an order",
			"| Epic (`E-`)", "| Advanced feature", "| Standard feature", "| Light feature", "| Bug (`B-`)", "| Task (`T-`)",
			"cerne plan draft",
		} {
			if !strings.Contains(got[0].Text, want) {
				t.Errorf("%q: answer lacks %q", q, want)
			}
		}
	}
}
