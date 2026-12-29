package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

// F-0791 crit. 12: the screen gets the reason as a code with its values.
func TestPromoteRoutesRefuseALineTheMarkTakesPastTheCap(t *testing.T) {
	h, repoDir, _, _ := promoteServer(t)
	n, err := store.LoadNote(repoDir, "N-0001")
	if err != nil {
		t.Fatal(err)
	}
	n.Gist = "N-0001 " + strings.Repeat("x", 153)
	if err := store.SaveNote(repoDir, n); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
	rec := doJSON(t, h, http.MethodPost, "/api/notes/promote/table", `{"to":"plat","notes":[{"id":"N-0001"}]}`, &map[string]any{})
	if got := rec.Body.String(); !strings.Contains(got, `"gist_too_long"`) || !strings.Contains(got, `"167"`) {
		t.Fatalf("table = %s", got)
	}
}
