package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/guide"
)

// T-0009 (E-0004 criteria 1, 2, 3, 10): init ends with at most three steps,
// the connected agents, one line for the others and the first-week guide; the
// per-file install detail needs the global --verbose. A new backend adds the
// interview step and its line (F-0580, the owner's answer on the ceiling).

// F-0580 crit. 1
func TestInitClosingFitsFourteenLinesWithFourSteps(t *testing.T) {
	gitignoreEnv(t)
	localBackendEnv(t)
	out, err := execInit(t, "--name", "close", "--dir", gitRepoDir(t))
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	// 12 plus the docs.lock pin line a repository with a branch gets (F-0546)
	// plus the interview step of a new backend (F-0580).
	if len(lines) > 14 {
		t.Fatalf("%d lines, want <= 14:\n%s", len(lines), out)
	}
	for _, want := range []string{
		"1. Open the dashboard: cerne ui  (http://localhost:7717)",
		`2. Ask your agent: "` + guide.InterviewAsk + `"`,
		`3. Ask your agent: "` + guide.FirstFeatureAsk + `"`,
		"4. Approve the spec on the dashboard, if a critic agent has not approved it yet.", // B-0196
		"Agents connected: claude.",
		"cursor, codex, gemini, copilot, droid: cerne hook install --provider <name>, then cerne skill install", // F-0569 crit. 7
		"Commit .cernerc, docs.lock, .gitattributes and .gitignore",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if got, want := lines[len(lines)-1], "First week: "+guide.FirstWeekURL; got != want {
		t.Errorf("last line = %q, want %q", got, want)
	}
	if strings.Contains(out, "settings.json: created") || strings.Contains(out, "cerne-authoring: created") {
		t.Errorf("per-file detail leaked without --verbose:\n%s", out)
	}
}

// B-0072: the init closing the first-week guide quotes is the one init prints,
// line for line, so the guide cannot drift from a new line again.
// cerne:enforces N-0182 (ci)
func TestFirstWeekInitSampleIsWhatInitPrints(t *testing.T) {
	raw, err := os.ReadFile("../../docs/first-week.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	start := strings.Index(doc, "```text\n")
	if start < 0 {
		t.Fatal("first-week.md has no text block")
	}
	sample := doc[start+len("```text\n"):]
	sample = sample[:strings.Index(sample, "```")]

	gitignoreEnv(t)
	localBackendEnv(t)
	out, err := execInit(t, "--name", "sample", "--dir", gitRepoDir(t))
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	// The closing starts after the .gitignore line; what comes before carries
	// machine paths and install counts the guide does not quote.
	const anchor = "Added .docs/ to .gitignore"
	i := strings.Index(out, anchor)
	if i < 0 {
		t.Fatalf("init did not print %q:\n%s", anchor, out)
	}
	closing := out[i:]
	closing = closing[strings.Index(closing, "\n")+1:]
	if closing != sample {
		t.Errorf("the init sample of docs/first-week.md differs from what init prints: copy the init text below into it; why: cerne show N-0182\nguide:\n%s\ninit:\n%s", sample, closing)
	}
}

// B-0200: the approve checks the first-week guide quotes are what the check
// prints, before and after the steps the guide gives. A quoted line may end in
// " ..." where the guide cuts it.
func TestFirstWeekCheckSamplesAreWhatTheCheckPrints(t *testing.T) {
	raw, err := os.ReadFile("../../docs/first-week.md")
	if err != nil {
		t.Fatal(err)
	}
	const open = "```text\n$ cerne feature approve F-0001 --check\n"
	parts := strings.Split(string(raw), open)
	if len(parts) != 3 {
		t.Fatalf("first-week.md quotes %d checks of F-0001, want 2", len(parts)-1)
	}
	steps := parts[1]
	const retag, level = "cerne feature retag F-0001 --facet code --component auth", "**Level:** light"
	for _, want := range []string{retag, "cerne pull", level, "cerne push"} {
		if !strings.Contains(steps, want) {
			t.Errorf("the guide does not give %q between the two checks", want)
		}
	}

	gitignoreEnv(t)
	dir := gitRepoDir(t)
	if out, err := execInit(t, "--name", "sample", "--dir", dir); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := execCerne(t, append(args, "--dir", dir)...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	check := func(sample string, passes bool) {
		t.Helper()
		sample, _, _ = strings.Cut(sample, "```")
		out, err := execCerne(t, "feature", "approve", "F-0001", "--check", "--dir", dir)
		if (err == nil) != passes {
			t.Errorf("check passes = %v, want %v:\n%s", err == nil, passes, out)
		}
		for _, l := range strings.Split(strings.TrimSpace(sample), "\n") {
			if !strings.Contains(out, strings.TrimSuffix(l, " ...")) {
				t.Errorf("the guide quotes a line the check does not print: %q\n%s", l, out)
			}
		}
		if got, want := strings.Count(out, "\n  - "), strings.Count(sample, "\n  - "); got != want {
			t.Errorf("the check lists %d impediments, the guide %d:\n%s", got, want, out)
		}
	}
	run("feature", "new", "Sign in with Google", "--context", "Users asked for social login.")
	check(parts[1], false)

	run(strings.Fields(retag)[1:]...)
	run("pull")
	spec, err := filepath.Glob(filepath.Join(dir, ".docs", "current", "features", "F-0001-*", "spec.md"))
	if err != nil || len(spec) != 1 {
		t.Fatalf("spec of F-0001: %v, %v", spec, err)
	}
	body, err := os.ReadFile(spec[0])
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(body), "\n## Problem\n", "\n"+level+"\n\n## Problem\n", 1)
	if err := os.WriteFile(spec[0], []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	run("push")
	check(parts[2], true)
}

func TestInitClosingOnJoin(t *testing.T) {
	gitignoreEnv(t)
	first, origin, _ := setupProject(t)
	newFeature(t, first, "Feature existente", 1)
	t.Setenv("CERNE_CACHE_DIR", t.TempDir())
	out, err := execInit(t, "--name", "demo", "--backend", origin, "--dir", gitRepoDir(t))
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	for _, want := range []string{"Joined existing backend", "3. Approve the spec on the dashboard, if a critic agent has not approved it yet.", "Agents connected: claude.", "First week: " + guide.FirstWeekURL} {
		if !strings.Contains(out, want) {
			t.Errorf("join: missing %q in:\n%s", want, out)
		}
	}
}

func TestInitVerboseBringsPerFileDetailBack(t *testing.T) {
	gitignoreEnv(t)
	localBackendEnv(t)
	out, err := execInit(t, "--verbose", "--name", "verb", "--dir", gitRepoDir(t))
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	for _, want := range []string{
		"cerne-authoring: created in .claude/skills/cerne-authoring",
		"settings.json: created",
		"codex: not detected",
		"First week: " + guide.FirstWeekURL,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestInitAgentsConnectedListsOnlyWhatInitWires(t *testing.T) {
	gitignoreEnv(t)
	localBackendEnv(t)
	proj := gitRepoDir(t)
	if err := os.MkdirAll(filepath.Join(proj, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	// F-0630: without --agents init connects the .codex/ it finds; naming
	// claude keeps the sense: Codex gets nothing init did not wire.
	out, err := execInit(t, "--name", "cdx", "--dir", proj, "--agents", "claude")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Agents connected: claude.") || strings.Contains(out, "Agents connected: claude, codex") {
		t.Errorf("codex got only the guide, not hooks; it must not be connected:\n%s", out)
	}
	if !strings.Contains(out, "To connect cursor, codex, gemini, copilot, droid: cerne hook install --provider <name>") {
		t.Errorf("others line wrong:\n%s", out)
	}
}

// Review round 1: a skipped delivery is a warning, not detail, and claude is
// connected only after its install succeeded.
func TestInitAgentsSkippedDeliveryIsNotSilent(t *testing.T) {
	gitignoreEnv(t)
	localBackendEnv(t)
	proj := gitRepoDir(t)
	if err := os.MkdirAll(filepath.Join(proj, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "agents.md")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(proj, "AGENTS.md")); err != nil {
		t.Skip("symlinks unavailable: ", err)
	}
	out, err := execInit(t, "--name", "skp", "--dir", proj)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "skipped (AGENTS.md)") || !strings.Contains(out, "symlink") {
		t.Errorf("skip not reported in the default output:\n%s", out)
	}
	if strings.Contains(out, "Agents connected: claude, codex") {
		t.Errorf("codex reported connected:\n%s", out)
	}
}

func TestInitAgentsNoneConnectedWhenInstallFails(t *testing.T) {
	gitignoreEnv(t)
	localBackendEnv(t)
	proj := gitRepoDir(t)
	if err := os.WriteFile(filepath.Join(proj, ".claude"), []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := execInit(t, "--name", "fail", "--dir", proj)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Agents connected: none (skills install failed") || strings.Contains(out, "Agents connected: claude") {
		t.Errorf("wrong agents line:\n%s", out)
	}
}
