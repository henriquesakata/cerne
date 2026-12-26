package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// F-0749 crit. 5, 13: with no direction written, cerne next has the person
// told how to write it, and the guide answers what the line asks it.
func TestNextAsksForTheDirection(t *testing.T) {
	projDir, _, _ := setupProject(t)
	next := func() string {
		t.Helper()
		out, err := execCerne(t, "next", "--dir", projDir)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	const line = "No decision says where the project goes"
	if out := next(); !strings.Contains(out, line) || !strings.Contains(out, "Tell the person") {
		t.Fatalf("next says nothing of the missing direction:\n%s", out)
	}
	body := filepath.Join(t.TempDir(), "b.md")
	if err := os.WriteFile(body, []byte("## Decisão\n\nNorte.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := execCerne(t, "decision", "new", "Para onde vamos", "--file", body, "--component", "direction", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out := next(); strings.Contains(out, line) {
		t.Fatalf("next still asks for it:\n%s", out)
	}
	for q, want := range map[string]string{
		"how do I write the direction of the project": "--component direction",
		"o que é o rumo do projeto":                   "--component direction",
		"onde vejo o que foi abandonado":              "cerne feature list --state rejected",
		"where do I see what was already tried":       "cerne feature list --state rejected",
	} {
		out, err := execCerne(t, "guide", q)
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("guide %q lacks %q (%v):\n%.800s", q, want, err, out)
		}
	}
}
