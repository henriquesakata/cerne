package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/guide"
)

// instructionRepo is a git repository holding the named files at the given sizes.
func instructionRepo(t *testing.T, files map[string]int) string {
	t.Helper()
	dir := gitRepoDir(t)
	for name, size := range files {
		writeInstructions(t, dir, name, strings.Repeat("x", size))
	}
	return dir
}

func writeInstructions(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func initOut(t *testing.T, args ...string) string {
	t.Helper()
	out, err := execInit(t, args...)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	return out
}

const slimTopic = `cerne guide "what stays in CLAUDE.md"`

// F-0722 crit. 4
func TestInitAsksToSlimALongInstructionFile(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]int
		want  string
		args  []string
	}{
		{"agents", map[string]int{"AGENTS.md": 43 * 1024}, "AGENTS.md (43 KB)", nil},
		{"claude, just over", map[string]int{"CLAUDE.md": 6*1024 + 1}, "CLAUDE.md (6 KB)", nil},
		{"two over, one under", map[string]int{"CLAUDE.md": 7 * 1024, "AGENTS.md": 100, "GEMINI.md": 9 * 1024},
			"CLAUDE.md (7 KB) and GEMINI.md (9 KB)", nil},
		{"knowledge", map[string]int{"AGENTS.md": 8 * 1024}, "AGENTS.md (8 KB)", []string{"--knowledge"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			gitignoreEnv(t)
			out := initOut(t, append([]string{"--name", "slim", "--dir", instructionRepo(t, c.files)}, c.args...)...)
			next := guide.FirstFeatureAsk
			if c.args != nil {
				next = guide.FirstNoteAsk
			}
			want := "  2. Ask your agent: \"" + guide.InterviewAsk + "\"\n" +
				"  3. Ask your agent: \"" + guide.SlimAsk(c.want) + "\"\n" +
				"  4. Ask your agent: \"" + next + "\"\n"
			if !strings.Contains(out, want) {
				t.Errorf("want the steps:\n%s\ngot:\n%s", want, out)
			}
		})
	}
}

// F-0722 crit. 4: the ask names the files and the guide topic.
func TestSlimAskNamesTheFilesAndTheTopic(t *testing.T) {
	got := guide.SlimAsk("AGENTS.md (43 KB)")
	for _, want := range []string{"AGENTS.md (43 KB)", "wait for my yes before changing anything", slimTopic} {
		if !strings.Contains(got, want) {
			t.Errorf("SlimAsk lacks %q: %q", want, got)
		}
	}
}

// F-0722 crit. 4: one more step, one more line.
func TestInitClosingWithALongFileFitsFifteenLines(t *testing.T) {
	gitignoreEnv(t)
	out := initOut(t, "--name", "long", "--dir", instructionRepo(t, map[string]int{"AGENTS.md": 8 * 1024}))
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 15 || !strings.Contains(out, slimTopic) {
		t.Fatalf("%d lines, want 15 with the slim step:\n%s", len(lines), out)
	}
}

// F-0722 crit. 4: cerne's own block does not count.
func TestInitIgnoresItsOwnBlockInTheSize(t *testing.T) {
	gitignoreEnv(t)
	dir := gitRepoDir(t)
	writeInstructions(t, dir, "AGENTS.md", strings.Repeat("x", 6*1024-10)+
		"\n<!-- cerne:authoring-guide:begin (managed by `cerne skill install`; do not edit) -->\n"+
		strings.Repeat("y", 500)+"\n<!-- cerne:authoring-guide:end -->\n")
	if out := initOut(t, "--name", "blk", "--dir", dir); strings.Contains(out, slimTopic) {
		t.Errorf("the block counted:\n%s", out)
	}
}

// F-0722 crit. 5
func TestInitKeepsTheStepsWithoutALongFile(t *testing.T) {
	for _, c := range []struct {
		name string
		dir  func(t *testing.T) string
	}{
		{"under the limit", func(t *testing.T) string { return instructionRepo(t, map[string]int{"AGENTS.md": 6 * 1024}) }},
		{"no file", func(t *testing.T) string { return gitRepoDir(t) }},
		{"symlink", func(t *testing.T) string {
			dir := instructionRepo(t, map[string]int{"rules.txt": 8 * 1024})
			if err := os.Symlink("rules.txt", filepath.Join(dir, "AGENTS.md")); err != nil {
				t.Skipf("no symlinks: %v", err)
			}
			return dir
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			gitignoreEnv(t)
			out := initOut(t, "--name", "short", "--dir", c.dir(t))
			if strings.Contains(out, slimTopic) || !strings.Contains(out, "3. Ask your agent: \""+guide.FirstFeatureAsk) {
				t.Errorf("steps changed:\n%s", out)
			}
		})
	}
}

// F-0722 crit. 5: joining a backend that exists asks nothing.
func TestInitJoinDoesNotAskToSlim(t *testing.T) {
	gitignoreEnv(t)
	_, origin, _ := setupProject(t)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	dir := instructionRepo(t, map[string]int{"AGENTS.md": 8 * 1024})
	out := initOut(t, "--name", "demo", "--backend", origin, "--dir", dir)
	if !strings.Contains(out, "Joined existing backend") || strings.Contains(out, slimTopic) {
		t.Errorf("join asked to slim:\n%s", out)
	}
}
