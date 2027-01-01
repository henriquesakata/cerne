package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
)

// F-0826 crit. 3: the server keeps no list from one close to the next: the work
// another process opened between the two stops the second.
func TestTransitionCompleteSeesWhatArrivedSinceTheLastOne(t *testing.T) {
	repoDir, projDir, _ := newGitBackend(t)
	for _, id := range []string{"F-0001", "F-0002"} {
		seedFeature(t, repoDir, id, "Feature "+id, domain.StateInDevelopment)
		writeDoc(t, repoDir, id, "result.md", "---\ncerne_id: "+id+"\n---\n\n# Título\n\nEntregue.\n\n## Gauntlet\n\nBarra: fixture de teste — referência nomeada\nRodada 1 — vitória: \"fixture\"\n")
	}
	commitBackend(t, repoDir)
	srv := New(repoDir, projDir, "")
	complete := func(id string) (int, string) {
		var got map[string]any
		rec := doJSON(t, srv, http.MethodPost, "/api/features/"+id+"/transition", `{"action":"complete"}`, &got)
		return rec.Code, rec.Body.String()
	}
	if code, body := complete("F-0001"); code != http.StatusOK {
		t.Fatalf("first close: %d %s", code, body)
	}
	rel := filepath.Join("entities", "works", "W-0100.json")
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repoDir, rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, rel), []byte(`{"id":"W-0100","title":"theirs","state":"active","actor":"someone@else","refs":["F-0002"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", rel}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "aside"}, {"push", "-q", "origin", "HEAD"}} {
		if out, err := exec.Command("git", append([]string{"-C", repoDir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if code, body := complete("F-0002"); code == http.StatusOK || !strings.Contains(body, "another session is already working") {
		t.Fatalf("second close: %d %s", code, body)
	}
}
