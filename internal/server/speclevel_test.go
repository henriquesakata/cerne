package server

import (
	"net/http"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0812 crit. 2, 3, 4
func TestFeatureDetailCarriesTheSpecLevel(t *testing.T) {
	repoDir, projDir := newBackend(t)
	seedFeature(t, repoDir, "F-0001", "F-0001", domain.StateApproved)
	h := New(repoDir, projDir, "")
	// Each case rewrites the spec of the same card: the endpoint reads the
	// current one.
	for _, c := range []struct{ line, want string }{
		{"**Level:** light", "leve"},
		{"**Nível:** padrão", "padrão"},
		{"**Level:** advanced", "avançado"},
		{"", ""},
		{"**Level:** light | standard | advanced", ""},
		{"**Nível:** desconhecido", ""},
		{"**Level:** huge", ""},
	} {
		writeDoc(t, repoDir, "F-0001", "spec.md", realDoc("F-0001", "Problema real.\n\n"+c.line))
		var got map[string]any
		rec := doJSON(t, h, http.MethodGet, "/api/features/F-0001", "", &got)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		level, ok := got["level"]
		if c.want == "" && ok {
			t.Errorf("%q: level = %v, want the field absent", c.line, level)
		}
		if c.want != "" && level != c.want {
			t.Errorf("%q: level = %v, want %q", c.line, level, c.want)
		}
	}
}
