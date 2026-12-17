package harness

import (
	"path/filepath"
	"testing"
)

// F-0624 crit. 8
func TestCopilotInstructionItems(t *testing.T) {
	proj, cp := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(proj, ".github", "copilot-instructions.md"), "team\n")
	writeFile(t, filepath.Join(proj, ".github", "instructions", "go.instructions.md"), "go\n")
	writeFile(t, filepath.Join(proj, ".github", "instructions", "sub", "ui.instructions.md"), "ui\n")
	writeFile(t, filepath.Join(proj, ".github", "instructions", "cerne.instructions.md"), "managed\n")
	// F-0639 crit. 5: managed like cerne.instructions.md, never a context item.
	writeFile(t, filepath.Join(proj, ".github", "instructions", "cerne-review.instructions.md"), "managed review\n")
	writeFile(t, filepath.Join(proj, ".github", "instructions", "notes.md"), "not an instruction\n")
	writeFile(t, filepath.Join(proj, "GEMINI.md"), "gemini\n")
	writeFile(t, filepath.Join(cp, "copilot-instructions.md"), "mine\n")
	writeFile(t, filepath.Join(cp, "instructions", "deep", "x.instructions.md"), "x\n")

	inv := Inspect(Options{ProjDir: proj, CopilotHome: cp})
	want := map[string]struct {
		origin    string
		consumers []string
	}{
		".github/copilot-instructions.md":             {OriginCopilotProject, []string{"copilot"}},
		".github/instructions/go.instructions.md":     {OriginCopilotProject, []string{"copilot"}},
		".github/instructions/sub/ui.instructions.md": {OriginCopilotProject, []string{"copilot"}},
		"GEMINI.md":                                      {OriginProject, []string{"gemini", "copilot"}},
		"~/.copilot/copilot-instructions.md":             {OriginCopilotUser, []string{"copilot"}},
		"~/.copilot/instructions/deep/x.instructions.md": {OriginCopilotUser, []string{"copilot"}},
	}
	var n int
	for _, c := range inv.Classes {
		if c.Name != "context" {
			continue
		}
		for _, it := range c.Items {
			n++
			w, ok := want[it.Name]
			if !ok {
				t.Errorf("unexpected context item %q (managed or non-instruction file listed?)", it.Name)
				continue
			}
			if it.Origin != w.origin || it.State != StateUnmanaged || it.OutsideRepo != (w.origin == OriginCopilotUser) {
				t.Errorf("%s: %+v", it.Name, it)
			}
			if len(it.Consumers) != len(w.consumers) || it.Consumers[0] != w.consumers[0] || it.Consumers[len(it.Consumers)-1] != w.consumers[len(w.consumers)-1] {
				t.Errorf("%s: consumers %v, want %v", it.Name, it.Consumers, w.consumers)
			}
		}
	}
	if n != len(want) {
		t.Errorf("context items = %d, want %d", n, len(want))
	}
}
