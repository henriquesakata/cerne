package cost

import (
	"strings"
	"testing"
)

// F-0770 crit. 5: the cost block ends at its anchor line, so what a person
// writes after it survives the next stamp.
func TestStampKeepsTextAfterTheBlock(t *testing.T) {
	r := Report{ID: "F-0001", Messages: 2}
	stamped, err := Stamp("# R\n\nText.\n", r)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := Stamp(stamped, r); again != stamped {
		t.Fatalf("a repeat changed a result that ends with the block:\n%q", again)
	}
	for _, after := range []string{"\nAdded by hand.\n", "\n### follow-up\n\nLater.\n", "\n## Depois\n\nx\n"} {
		in := stamped + after
		out, err := Stamp(in, r)
		if err != nil {
			t.Fatal(err)
		}
		if out != in {
			t.Errorf("after %q: got\n%q\nwant\n%q", after, out, in)
		}
		if twice, _ := Stamp(out, r); twice != out {
			t.Errorf("after %q: not stable:\n%q", after, twice)
		}
	}
	if out, _ := Stamp(stamped+"Glued.\n", r); !strings.Contains(out, "Glued.") {
		t.Errorf("text right under the anchor lost:\n%q", out)
	}
}
