package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
)

// F-0775 crit. 7: a list keeps the call class and, over MCP, every line of it:
// the class is the first problem's, and the MCP rewrite does not drop the rest.
func TestRefusalListKeepsClassAndMCPText(t *testing.T) {
	module := errors.New("--module is required")
	list := app.Refused([]error{module, &app.SimilarExistsError{Live: []app.SimilarMatch{{ID: "F-0001"}}}})
	if class, _, _ := classifyCall(nil, list); class != app.CallOther {
		t.Errorf("class = %q, want the first problem's", class)
	}
	got := mcpRefusal(list)
	for _, want := range []string{"--module is required", "cannot pass --force"} {
		if !strings.Contains(got.Error(), want) {
			t.Errorf("MCP text lacks %q:\n%s", want, got)
		}
	}
	if !errors.Is(got, app.ErrSimilarExists) {
		t.Error("errors.Is(ErrSimilarExists) = false")
	}
}
