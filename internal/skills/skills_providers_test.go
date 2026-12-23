package skills

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/hooks"
)

func authoring(t *testing.T) string {
	t.Helper()
	for _, s := range All() {
		if s.Name == "cerne-authoring" {
			return s.Content
		}
	}
	t.Fatal("cerne-authoring missing")
	return ""
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestSkillInstall_Providers (F-0362 crit. 3): one case per agent — the same
// SKILL.md lands where that agent reads skills; Codex and Gemini also get the
// one-line managed pointer, Cursor needs none.
func TestSkillInstall_Providers(t *testing.T) {
	cases := []struct {
		p        hooks.Provider
		dir      string
		pointer  string
		wantPath string
	}{
		{hooks.ProviderCursor, ".cursor/skills", "", ""},
		{hooks.ProviderCodex, ".agents/skills", "AGENTS.md", ".agents/skills/cerne-authoring/SKILL.md"},
		{hooks.ProviderGemini, ".gemini/skills", "GEMINI.md", ".gemini/skills/cerne-authoring/SKILL.md"},
		{hooks.ProviderDroid, ".agents/skills", "AGENTS.md", ".agents/skills/cerne-authoring/SKILL.md"}, // F-0569 crit. 4
	}
	for _, c := range cases {
		t.Run(string(c.p), func(t *testing.T) {
			dir := t.TempDir()
			rs, err := Install(dir, c.p)
			if err != nil {
				t.Fatal(err)
			}
			got := read(t, filepath.Join(dir, filepath.FromSlash(c.dir), "cerne-authoring", "SKILL.md"))
			if got != authoring(t) {
				t.Fatal("installed SKILL.md differs from the canonical one")
			}
			selfLearn := filepath.Join(dir, filepath.FromSlash(c.dir), "cerne-self-learning")
			_, hasSelf := os.Stat(selfLearn)
			if c.p == hooks.ProviderCursor {
				if hasSelf != nil {
					t.Fatal("Cursor install must deliver cerne-self-learning (F-0527)")
				}
			} else if hasSelf == nil {
				t.Fatal("only Cursor gets cerne-self-learning on non-Claude providers")
			}
			var saw bool
			for _, r := range rs {
				if r.Path == c.dir+"/cerne-authoring" && r.Status == StatusCreated {
					saw = true
				}
			}
			if !saw {
				t.Fatalf("no created result for %s: %+v", c.dir, rs)
			}
			if c.pointer == "" {
				for _, f := range []string{"AGENTS.md", "GEMINI.md"} {
					if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
						t.Fatalf("%s must not be written for %s", f, c.p)
					}
				}
				return
			}
			doc := read(t, filepath.Join(dir, c.pointer))
			if !strings.Contains(doc, c.wantPath) || strings.Count(doc, pointerBegin) != 1 || strings.Count(doc, pointerEnd) != 1 {
				t.Fatalf("pointer block wrong in %s:\n%s", c.pointer, doc)
			}
			if len(doc) > 1024 {
				t.Fatalf("pointer file is %d bytes — the guide must not be inlined", len(doc))
			}
		})
	}
}

func TestSkillInstall_ClaudeUnchangedWithoutProviders(t *testing.T) {
	dir := t.TempDir()
	rs, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || rs[0].Path != ".claude/skills/cerne-authoring" {
		t.Fatalf("results = %+v", rs)
	}
	for _, f := range []string{".agents", ".cursor", ".gemini", "AGENTS.md", "GEMINI.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Fatalf("%s written without a provider", f)
		}
	}
}

func TestSkillInstall_PointerIdempotentAndOnlyOwnBlock(t *testing.T) {
	dir := t.TempDir()
	agents := filepath.Join(dir, "AGENTS.md")
	user := "# My project\n\nHand-written rules.\n"
	if err := os.WriteFile(agents, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	first := read(t, agents)
	if !strings.HasPrefix(first, user) {
		t.Fatalf("user content was not preserved verbatim:\n%s", first)
	}
	rs, err := Install(dir, hooks.ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, agents) != first {
		t.Fatal("second run changed AGENTS.md")
	}
	for _, r := range rs {
		if r.Path == "AGENTS.md" && r.Status != StatusUnchanged {
			t.Fatalf("pointer status on rerun = %s", r.Status)
		}
	}
	// A hand-edited managed block is restored; text around it stays.
	tampered := strings.Replace(first, ".agents/skills", "elsewhere", 1) + "\nTrailing user note.\n"
	if err := os.WriteFile(agents, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	want := first + "\nTrailing user note.\n"
	if got := read(t, agents); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSkillInstall_PointerSymlinkNotFollowed(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.md")
	if err := os.WriteFile(target, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "GEMINI.md")); err != nil {
		t.Skip("symlinks unavailable: ", err)
	}
	rs, err := Install(dir, hooks.ProviderGemini)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, target) != "keep\n" {
		t.Fatal("wrote through a symlink")
	}
	var skipped bool
	for _, r := range rs {
		if r.Path == "GEMINI.md" && r.Status == StatusSkipped && strings.Contains(r.Note, "symlink") {
			skipped = true
		}
	}
	if !skipped {
		t.Fatalf("no skipped/symlink warning: %+v", rs)
	}
}

func TestSkillInstall_PointerMirrorsCRLF(t *testing.T) {
	dir := t.TempDir()
	agents := filepath.Join(dir, "AGENTS.md")
	user := "# Rules\r\n\r\nWindows file.\r\n"
	if err := os.WriteFile(agents, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(agents)
	if !bytes.HasPrefix(b, []byte(user)) {
		t.Fatal("user bytes changed")
	}
	if bytes.Contains(bytes.ReplaceAll(b, []byte("\r\n"), nil), []byte("\n")) {
		t.Fatalf("bare LF in a CRLF file:\n%q", b)
	}
	before := string(b)
	if _, err := Install(dir, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	if read(t, agents) != before {
		t.Fatal("CRLF rerun not idempotent")
	}
}

func TestSkillInstall_UnbalancedMarkerSkipped(t *testing.T) {
	dir := t.TempDir()
	agents := filepath.Join(dir, "AGENTS.md")
	body := "x\n" + pointerBegin + "\nno end marker\n"
	if err := os.WriteFile(agents, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := Install(dir, hooks.ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, agents) != body {
		t.Fatal("touched a file with an unbalanced marker")
	}
	var skipped bool
	for _, r := range rs {
		skipped = skipped || (r.Path == "AGENTS.md" && r.Status == StatusSkipped && r.Note != "")
	}
	if !skipped {
		t.Fatalf("expected skipped: %+v", rs)
	}
}

// A provider failure degrades to skipped (with the manual step); it never
// fails the install.
func TestSkillInstall_ProviderFailureIsSkipped(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".cursor"), []byte("not a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	rs, err := Install(dir, hooks.ProviderCursor)
	if err != nil {
		t.Fatalf("must not fail: %v", err)
	}
	var skipped bool
	for _, r := range rs {
		skipped = skipped || (r.Path == ".cursor/skills/cerne-authoring" && r.Status == StatusSkipped && r.Note != "")
	}
	if !skipped {
		t.Fatalf("expected skipped: %+v", rs)
	}
}

func block(skill string) string {
	return pointerBegin + "\n" + skillLine(skill) + "\n" +
		"- Start with `cerne next`; open a card with `cerne context <id>`.\n" +
		"- Before you decide or debug something, run `cerne search \"<topic>\"`: it may be settled already.\n" +
		"- Register the work before you start it: a card (`cerne feature new`, `cerne bug new`) when the project keeps cards, else `cerne work start`.\n" +
		"- Record what the code does not tell with `cerne note new`, not in this file.\n" +
		"- Anything else: `cerne guide \"<question>\"`.\n" +
		pointerEnd
}

func skillLine(skill string) string {
	return "cerne authoring guide: before creating or managing cerne features, decisions or references, read `" + skill + "`."
}

// F-0722 crit. 6: the block says how to use cerne, in at most 6 lines.
func TestSkillInstall_PointerSaysHowToUseCerne(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir, hooks.ProviderCodex, hooks.ProviderGemini); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"AGENTS.md", "GEMINI.md"} {
		lines := strings.Split(strings.TrimRight(read(t, filepath.Join(dir, name)), "\n"), "\n")
		if len(lines) < 4 {
			t.Fatalf("%s: %q", name, lines)
		}
		inner := lines[1 : len(lines)-1]
		if !strings.HasPrefix(inner[0], "cerne authoring guide:") {
			t.Errorf("%s: the skill line is gone: %q", name, inner[0])
		}
		usage := strings.Join(inner[1:], "\n")
		if n := len(inner) - 1; n > 6 {
			t.Errorf("%s: %d usage lines, want <= 6", name, n)
		}
		for _, want := range []string{"cerne next", "cerne context", "cerne search", "cerne feature new", "cerne note new", "cerne guide"} {
			if !strings.Contains(usage, want) {
				t.Errorf("%s: the block lacks %q:\n%s", name, want, usage)
			}
		}
	}
}

// F-0722 crit. 7: the previous version's block is swapped, and every byte
// outside the markers stays.
func TestSkillInstall_PointerReplacesThePreviousBlock(t *testing.T) {
	const skill = ".agents/skills/cerne-authoring/SKILL.md"
	for name, nl := range map[string]string{"lf": "\n", "crlf": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			eol := func(s string) string { return strings.ReplaceAll(s, "\n", nl) }
			before := eol("# Mine\n\nrules   \n\n")
			after := eol("\n\n## After\n\n\ttail without newline")
			old := eol(pointerBegin + "\n" + skillLine(skill) + "\n" + pointerEnd)
			dir := t.TempDir()
			agents := filepath.Join(dir, "AGENTS.md")
			if err := os.WriteFile(agents, []byte(before+old+after), 0o644); err != nil {
				t.Fatal(err)
			}
			want := before + eol(block(skill)) + after
			for range 2 {
				if _, err := Install(dir, hooks.ProviderCodex); err != nil {
					t.Fatal(err)
				}
				if got := read(t, agents); got != want {
					t.Fatalf("got:\n%q\nwant:\n%q", got, want)
				}
			}
		})
	}
}

// Markers quoted inside a user's code fence are text, not our block: the file
// stays intact and a real block is appended.
func TestSkillInstall_PointerIgnoresMarkersInFence(t *testing.T) {
	dir := t.TempDir()
	agents := filepath.Join(dir, "AGENTS.md")
	user := "# Doc\n\n```md\n" + pointerBegin + "\nuser example\n" + pointerEnd + "\n```\n"
	os.WriteFile(agents, []byte(user), 0o644)
	if _, err := Install(dir, hooks.ProviderCodex); err != nil {
		t.Fatal(err)
	}
	want := user + "\n" + block(".agents/skills/cerne-authoring/SKILL.md") + "\n"
	if got := read(t, agents); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	// A marker mid-line is not a marker either.
	os.WriteFile(agents, []byte("see "+pointerBegin+" inline\n"), 0o644)
	Install(dir, hooks.ProviderCodex)
	if got := read(t, agents); !strings.HasPrefix(got, "see "+pointerBegin+" inline\n\n") || !strings.HasSuffix(got, block(".agents/skills/cerne-authoring/SKILL.md")+"\n") {
		t.Fatalf("inline marker mishandled:\n%s", got)
	}
}

func TestSkillInstall_PointerDuplicatedMarkersSkipped(t *testing.T) {
	dir := t.TempDir()
	agents := filepath.Join(dir, "AGENTS.md")
	body := block("a") + "\nmid\n" + block("b") + "\n"
	os.WriteFile(agents, []byte(body), 0o644)
	rs, err := Install(dir, hooks.ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if read(t, agents) != body {
		t.Fatal("rewrote a file with duplicated blocks")
	}
	var skipped bool
	for _, r := range rs {
		skipped = skipped || (r.Path == "AGENTS.md" && r.Status == StatusSkipped)
	}
	if !skipped {
		t.Fatalf("%+v", rs)
	}
}

func TestSkillInstall_PointerEdgeFiles(t *testing.T) {
	skill := ".agents/skills/cerne-authoring/SKILL.md"
	for name, c := range map[string]struct{ in, want string }{
		"empty":          {"", block(skill) + "\n"},
		"no trailing nl": {"abc", "abc\n\n" + block(skill) + "\n"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			agents := filepath.Join(dir, "AGENTS.md")
			os.WriteFile(agents, []byte(c.in), 0o644)
			Install(dir, hooks.ProviderCodex)
			if got := read(t, agents); got != c.want {
				t.Fatalf("got %q want %q", got, c.want)
			}
		})
	}
}

func TestSkillInstall_PointerSkipsNonUTF8AndUTF16(t *testing.T) {
	for name, in := range map[string][]byte{
		"utf16le": {0xFF, 0xFE, 'a', 0},
		"utf16be": {0xFE, 0xFF, 0, 'a'},
		"latin1":  []byte("caf\xe9\n"),
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			agents := filepath.Join(dir, "AGENTS.md")
			os.WriteFile(agents, in, 0o644)
			rs, _ := Install(dir, hooks.ProviderCodex)
			b, _ := os.ReadFile(agents)
			if !bytes.Equal(b, in) {
				t.Fatal("touched an unsupported encoding")
			}
			var skipped bool
			for _, r := range rs {
				skipped = skipped || (r.Path == "AGENTS.md" && r.Status == StatusSkipped)
			}
			if !skipped {
				t.Fatalf("%+v", rs)
			}
		})
	}
}

func TestSkillInstall_MixedEndingsUsePredominant(t *testing.T) {
	dir := t.TempDir()
	agents := filepath.Join(dir, "AGENTS.md")
	os.WriteFile(agents, []byte("a\nb\nc\nd\r\n"), 0o640)
	Install(dir, hooks.ProviderCodex)
	b, _ := os.ReadFile(agents)
	if bytes.Contains(b[len("a\nb\nc\nd\r\n"):], []byte("\r")) {
		t.Fatalf("mostly-LF file got CRLF block: %q", b)
	}
	if fi, _ := os.Stat(agents); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode not preserved: %v", fi.Mode())
	}
}

// TestInstallCursorDeliversAllCanonicalSkills (F-0527 crit. 3): every skill in
// All() lands under .cursor/skills/ idempotently.
func TestInstallCursorDeliversAllCanonicalSkills(t *testing.T) {
	// F-0527 crit. 3
	dir := t.TempDir()
	rs, err := Install(dir, hooks.ProviderCursor)
	if err != nil {
		t.Fatal(err)
	}
	created := map[string]bool{}
	for _, s := range All() {
		path := filepath.Join(dir, ".cursor", "skills", s.Name, "SKILL.md")
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s missing: %v", s.Name, err)
		}
	}
	for _, r := range rs {
		if r.Agent == hooks.ProviderCursor && strings.HasPrefix(r.Path, ".cursor/skills/") && r.Status == StatusCreated {
			created[r.Skill] = true
		}
	}
	for _, s := range All() {
		if !created[s.Name] {
			t.Fatalf("skill %s: missing created result", s.Name)
		}
	}
	rs2, err := Install(dir, hooks.ProviderCursor)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs2 {
		if r.Agent == hooks.ProviderCursor && r.Path != "" && strings.HasPrefix(r.Path, ".cursor/skills/") {
			if r.Status != StatusUnchanged {
				t.Fatalf("second install %s = %s, want unchanged", r.Skill, r.Status)
			}
		}
	}
}

// Nothing is created or written through a symlink anywhere on the path.
func TestSkillInstall_SymlinkedSkillPathsSkipped(t *testing.T) {
	cases := map[string]func(dir, outside string) string{
		"skills dir": func(dir, outside string) string {
			os.MkdirAll(filepath.Join(dir, ".cursor"), 0o755)
			os.Symlink(outside, filepath.Join(dir, ".cursor", "skills"))
			return ".cursor/skills/cerne-authoring"
		},
		"guide dir": func(dir, outside string) string {
			os.MkdirAll(filepath.Join(dir, ".cursor", "skills"), 0o755)
			os.Symlink(outside, filepath.Join(dir, ".cursor", "skills", "cerne-authoring"))
			return ".cursor/skills/cerne-authoring"
		},
		"SKILL.md": func(dir, outside string) string {
			d := filepath.Join(dir, ".cursor", "skills", "cerne-authoring")
			os.MkdirAll(d, 0o755)
			os.WriteFile(filepath.Join(outside, "f"), []byte("keep"), 0o644)
			os.Symlink(filepath.Join(outside, "f"), filepath.Join(d, "SKILL.md"))
			return ".cursor/skills/cerne-authoring"
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir, outside := t.TempDir(), t.TempDir()
			path := setup(dir, outside)
			rs, err := Install(dir, hooks.ProviderCursor)
			if err != nil {
				t.Fatal(err)
			}
			ents, _ := os.ReadDir(outside)
			for _, e := range ents {
				if e.Name() != "f" {
					t.Fatalf("wrote %s through a symlink", e.Name())
				}
			}
			if b, err := os.ReadFile(filepath.Join(outside, "f")); err == nil && string(b) != "keep" {
				t.Fatal("overwrote symlink target")
			}
			var skipped bool
			for _, r := range rs {
				skipped = skipped || (r.Path == path && r.Status == StatusSkipped && strings.Contains(r.Note, "symlink"))
			}
			if !skipped {
				t.Fatalf("%+v", rs)
			}
		})
	}
}

// The parity table's "Authoring guide" cells and the installer's targets are
// one fact: changing either alone fails here.
func TestParityRowMatchesTargets(t *testing.T) {
	var row *hooks.ParityRow
	for _, r := range hooks.ParityRows() {
		if r.Capability == "Authoring guide" {
			r := r
			row = &r
		}
	}
	if row == nil {
		t.Fatal("no Authoring guide row")
	}
	if !strings.Contains(row.For(hooks.ProviderClaude), ".claude/skills/"+guideName) {
		t.Errorf("claude cell: %q", row.For(hooks.ProviderClaude))
	}
	for p, tg := range targets {
		cell := row.For(p)
		switch p {
		case hooks.ProviderCursor:
			if !strings.Contains(cell, tg.skillsDir+"/") || !strings.Contains(cell, "cerne-authoring") || !strings.Contains(cell, "cerne-self-learning") {
				t.Errorf("%s cell %q lacks both canonical skills under %s", p, cell, tg.skillsDir)
			}
		default:
			if !strings.Contains(cell, tg.skillsDir+"/"+guideName+"/") {
				t.Errorf("%s cell %q lacks %s", p, cell, tg.skillsDir)
			}
		}
		for _, f := range []string{"AGENTS.md", "GEMINI.md"} {
			if strings.Contains(cell, f) != (tg.pointer == f) {
				t.Errorf("%s cell %q disagrees with pointer %q", p, cell, tg.pointer)
			}
		}
	}
}

// F-0362 round 2: one case per agent for the condition text, and the
// not-detected line; a skipped delivery keeps its reason.
func TestAgentLines(t *testing.T) {
	dir := t.TempDir()
	all := []hooks.Provider{hooks.ProviderCursor, hooks.ProviderCodex, hooks.ProviderGemini}
	rs, _ := Install(dir, all...)
	lines := strings.Join(AgentLines(dir, rs, all), "\n")
	for p, want := range map[hooks.Provider]string{
		hooks.ProviderCursor: "cursor: guide delivered to .cursor/skills/cerne-authoring/SKILL.md — Cursor documents project skills as loaded automatically",
		hooks.ProviderCodex:  "codex: guide delivered to .agents/skills/cerne-authoring/SKILL.md — Codex documents automatic detection of .agents/skills; no setting documented, restart Codex",
		hooks.ProviderGemini: "gemini: guide delivered to .gemini/skills/cerne-authoring/SKILL.md — Gemini CLI discovers it at session start only while the skill is enabled (check /skills list, /skills enable cerne-authoring) and asks your consent",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("%s: missing %q in:\n%s", p, want, lines)
		}
		if hooks.GuideCondition(p) == "" || !strings.Contains(lines, "cerne cannot verify") {
			t.Errorf("%s: no condition / verify disclaimer", p)
		}
	}
	for _, p := range all {
		none := strings.Join(AgentLines(dir, nil, nil), "\n")
		want := string(p) + ": not detected (no " + hooks.ConfigDir(p) + "/) — run 'cerne hook install --provider " + string(p) + "' first, then 'cerne skill install'"
		if !strings.Contains(none, want) {
			t.Errorf("not-detected line for %s missing:\n%s", p, none)
		}
	}
}

func TestAgentLinesKeepSkipReason(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".cursor"), []byte("x"), 0o644)
	rs, _ := Install(dir, hooks.ProviderCursor)
	l := strings.Join(AgentLines(dir, rs, []hooks.Provider{hooks.ProviderCursor}), "\n")
	if !strings.Contains(l, "cursor: skipped (.cursor/skills/cerne-authoring) — could not write") || strings.Contains(l, "guide delivered to .cursor") {
		t.Fatalf("%s", l)
	}
}

// F-0630 crit. 3: the summary reads the agents init connected, not a fixed
// Claude Code: connected are the agents given minus the skipped ones, missing
// the known agents left out.
func TestAgentSummary(t *testing.T) { // F-0630 crit. 3
	skip := func(p hooks.Provider) []Result {
		return []Result{{Skill: guideName, Agent: p, Status: StatusSkipped}}
	}
	tests := []struct {
		name               string
		agents             []hooks.Provider
		results            []Result
		connected, missing string
	}{
		{"claude alone", []hooks.Provider{hooks.ProviderClaude}, nil, "claude", "cursor,codex,gemini,copilot,droid"},
		{"claude and copilot", []hooks.Provider{hooks.ProviderClaude, hooks.ProviderCopilot}, nil, "claude,copilot", "cursor,codex,gemini,droid"},
		{"copilot alone", []hooks.Provider{hooks.ProviderCopilot}, nil, "copilot", "claude,cursor,codex,gemini,droid"},
		{"given out of order", []hooks.Provider{hooks.ProviderCodex, hooks.ProviderClaude}, nil, "claude,codex", "cursor,gemini,copilot,droid"},
		{"a skipped delivery is in neither", []hooks.Provider{hooks.ProviderClaude, hooks.ProviderCursor}, skip(hooks.ProviderCursor), "claude", "codex,gemini,copilot,droid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			connected, missing := AgentSummary(tt.results, tt.agents)
			if got := strings.Join(connected, ","); got != tt.connected {
				t.Errorf("connected = %q, want %q", got, tt.connected)
			}
			if got := strings.Join(missing, ","); got != tt.missing {
				t.Errorf("missing = %q, want %q", got, tt.missing)
			}
		})
	}
}

func TestAgentSummarySkippedIsNeither(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".cursor"), []byte("x"), 0o644)
	det := []hooks.Provider{hooks.ProviderCursor}
	rs, _ := Install(dir, det...)
	connected, missing := AgentSummary(rs, append([]hooks.Provider{hooks.ProviderClaude}, det...))
	if strings.Contains(strings.Join(connected, ","), "cursor") || strings.Contains(strings.Join(missing, ","), "cursor") {
		t.Fatalf("skipped cursor listed: connected=%v missing=%v", connected, missing)
	}
}

// F-0630 crit. 3: the Claude line says delivered only when Claude Code got
// the guide, and the Copilot line carries the folder it reads.
func TestAgentLinesClaudeAndCopilot(t *testing.T) { // F-0630 crit. 3
	dir := t.TempDir()
	rs, _ := Install(dir, hooks.ProviderCopilot)
	lines := strings.Join(AgentLines(dir, rs, []hooks.Provider{hooks.ProviderCopilot}), "\n")
	for _, want := range []string{
		"claude: guide delivered to .claude/skills/cerne-authoring/SKILL.md",
		"copilot: guide delivered to .claude/skills/cerne-authoring/SKILL.md",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("missing %q in:\n%s", want, lines)
		}
	}

	only := t.TempDir()
	rs, _ = InstallProviders(only, hooks.ProviderCopilot)
	lines = strings.Join(AgentLines(only, rs, []hooks.Provider{hooks.ProviderCopilot}), "\n")
	for _, want := range []string{
		"claude: not connected (no .claude/) — run 'cerne hook install --provider claude' first, then 'cerne skill install'",
		"copilot: guide delivered to .github/skills/cerne-authoring/SKILL.md",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("missing %q in:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, "claude: guide delivered") {
		t.Errorf("claude delivered claimed with no Claude result:\n%s", lines)
	}
}

func TestParityCellsCarryTheCondition(t *testing.T) {
	for _, r := range hooks.ParityRows() {
		if r.Capability != "Authoring guide" {
			continue
		}
		for _, p := range []hooks.Provider{hooks.ProviderClaude, hooks.ProviderCursor, hooks.ProviderCodex, hooks.ProviderGemini} {
			if !strings.Contains(r.For(p), "delivered") || !strings.Contains(r.For(p), hooks.GuideCondition(p)) {
				t.Errorf("%s cell %q lacks delivered/condition", p, r.For(p))
			}
		}
	}
}

// TestStaleCursorOnly (F-0527 crit. 4): in a project whose skills live in
// .cursor/skills alone, Stale checks those copies, not the absent
// .claude/skills, so a whole Cursor install is not reported stale.
func TestStaleCursorOnly(t *testing.T) { // F-0527 crit. 4
	proj := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proj, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallProviders(proj, hooks.ProviderCursor); err != nil {
		t.Fatal(err)
	}
	if got := Stale(proj); len(got) != 0 {
		t.Fatalf("Stale after a whole Cursor install = %v, want none", got)
	}
	if err := os.WriteFile(filepath.Join(proj, ".cursor", "skills", "cerne-self-learning", "SKILL.md"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Stale(proj); len(got) != 1 || got[0] != "cerne-self-learning" {
		t.Fatalf("Stale with an old Cursor copy = %v, want [cerne-self-learning]", got)
	}
}

// F-0569 crit. 4: Codex and Droid read the same .agents/skills and AGENTS.md,
// so with both in the project there is one copy of the guide and one pointer.
func TestSkillInstall_CodexAndDroidShareOneCopy(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir, hooks.ProviderCodex, hooks.ProviderDroid); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, ".agents", "skills", "cerne-authoring", "SKILL.md")); got != authoring(t) {
		t.Fatal("shared SKILL.md differs from the canonical one")
	}
	if n := strings.Count(read(t, filepath.Join(dir, "AGENTS.md")), pointerBegin); n != 1 {
		t.Fatalf("AGENTS.md has %d pointer blocks, want 1", n)
	}
	entries, err := os.ReadDir(filepath.Join(dir, ".agents", "skills"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf(".agents/skills holds %d entries, want the one guide", len(entries))
	}
	if _, err := os.Stat(filepath.Join(dir, ".factory", "skills")); err == nil {
		t.Fatal("a second copy went to .factory/skills")
	}
	rs, err := Install(dir, hooks.ProviderCodex, hooks.ProviderDroid)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rs {
		if r.Agent != "" && r.Status != StatusUnchanged {
			t.Errorf("second install %s (%s) = %s, want unchanged", r.Path, r.Agent, r.Status)
		}
	}
}
