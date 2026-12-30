package skills

import (
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/doclang"
)

const (
	superpowersOrigin = "Adapted from obra/superpowers v7.0.2 (commit 22f0b463e7a5), MIT License — see LICENSE."
	mitNotice         = "Permission is hereby granted, free of charge, to any person obtaining a copy"
)

// frontmatter returns the name and description lines of a SKILL.md and the
// body after the closing ---.
func frontmatter(t *testing.T, content string) (name, desc, body string) {
	t.Helper()
	rest, ok := strings.CutPrefix(content, "---\n")
	head, body, ok2 := strings.Cut(rest, "\n---\n")
	if !ok || !ok2 {
		t.Fatalf("no frontmatter in:\n%.200s", content)
	}
	for _, l := range strings.Split(head, "\n") {
		if v, ok := strings.CutPrefix(l, "name: "); ok {
			name = v
		}
		if v, ok := strings.CutPrefix(l, "description: "); ok {
			desc = v
		}
	}
	return name, desc, body
}

// TestSuperpowersSkillsCarryLicenseAndOrigin: each optional skill ships the
// upstream MIT notice in its own folder, and its SKILL.md opens with the
// version and commit it was adapted from.
func TestSuperpowersSkillsCarryLicenseAndOrigin(t *testing.T) { // F-0542 crit. 4
	for _, s := range Optional() {
		var license string
		for _, r := range s.References {
			if r.RelPath == "LICENSE" {
				license = r.Content
			}
		}
		for _, want := range []string{"MIT License", "Copyright (c) 2025 Jesse Vincent", mitNotice} {
			if !strings.Contains(license, want) {
				t.Errorf("%s/LICENSE lacks %q", s.Name, want)
			}
		}
		_, _, body := frontmatter(t, s.Content)
		if first := strings.TrimSpace(strings.SplitN(strings.TrimLeft(body, "\n"), "\n", 2)[0]); first != superpowersOrigin {
			t.Errorf("%s: first line after the frontmatter = %q, want %q", s.Name, first, superpowersOrigin)
		}
	}
}

// TestSuperpowersSkillsReplaceOnlyTheTwoWriters: the two skills keep their
// own names, say which Superpowers skill they stand in for in a cerne
// project, and none of the other 13 upstream skills, nor the brainstorming
// visual companion and scripts, is embedded.
func TestSuperpowersSkillsReplaceOnlyTheTwoWriters(t *testing.T) { // F-0542 crit. 7
	replaces := map[string]string{"cerne-brainstorming": "superpowers:brainstorming", "cerne-writing-plans": "superpowers:writing-plans"}
	for _, s := range Optional() {
		name, desc, _ := frontmatter(t, s.Content)
		if name != s.Name {
			t.Errorf("%s: frontmatter name = %q", s.Name, name)
		}
		if !strings.Contains(desc, "cerne project") || !strings.Contains(desc, "instead of "+replaces[s.Name]) {
			t.Errorf("%s: description does not say it stands in for %s in a cerne project: %s", s.Name, replaces[s.Name], desc)
		}
	}
	others := []string{
		"diagnosing-superpowers", "dispatching-parallel-agents", "executing-plans",
		"finishing-a-development-branch", "receiving-code-review", "requesting-code-review",
		"subagent-driven-development", "systematic-debugging", "test-driven-development",
		"using-git-worktrees", "using-superpowers", "verification-before-completion", "writing-skills",
	}
	if len(others) != 13 {
		t.Fatalf("upstream list has %d other skills, want 13", len(others))
	}
	err := fs.WalkDir(files, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		base := path.Base(p)
		for _, o := range others {
			if base == o || base == "cerne-"+o {
				t.Errorf("upstream skill %s embedded at %s", o, p)
			}
		}
		if base == "visual-companion.md" || (d.IsDir() && base == "scripts") {
			t.Errorf("out-of-scope brainstorming file embedded: %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestSuperpowersSkillsWriteThroughCerne is a floor under criteria 5 and 6,
// which the Gauntlet proves: none of the upstream places a document went is
// left, and the brainstorming skill teaches the provenance rule of N-0164
// with both outlets and without inventing a quote.
func TestSuperpowersSkillsWriteThroughCerne(t *testing.T) { // F-0542 crit. 5, 6
	for _, s := range Optional() {
		for _, banned := range []string{"docs/superpowers/specs/YYYY", "docs/superpowers/plans/YYYY", "docs/superpowers/plans/<filename>"} {
			if strings.Contains(s.Content, banned) {
				t.Errorf("%s still sends documents to %s", s.Name, banned)
			}
		}
	}
	var brainstorming string
	for _, s := range Optional() {
		if s.Name == "cerne-brainstorming" {
			brainstorming = s.Content
		}
	}
	for _, want := range []string{
		`--on-behalf "<the human's literal words>"`,
		"--origin agent",
		"Never invent a quote",
		"`cerne idea new",
		"`cerne feature new \"<title>\" --context",
		"`cerne feature approve <id> --check`",
		"never run `cerne feature approve <id>`",
	} {
		if !strings.Contains(brainstorming, want) {
			t.Errorf("cerne-brainstorming lacks %q", want)
		}
	}
}

// TestSuperpowersSkillsHandOffAndCloseWork pins the critic's findings of the
// F-0542 Gauntlet: brainstorming opens no work item, the candidate being the
// record; writing-plans opens one with --ref only and closes it when the
// session stops before the start, starts once the method is chosen and only
// then, and turns every test the plan names into a step.
func TestSuperpowersSkillsHandOffAndCloseWork(t *testing.T) { // F-0542 crit. 6
	text := map[string]string{}
	for _, s := range Optional() {
		text[s.Name] = s.Content
	}
	if strings.Contains(text["cerne-brainstorming"], "cerne work start") {
		t.Error("cerne-brainstorming opens a work item; the candidate is the record")
	}
	if !strings.Contains(text["cerne-brainstorming"], "the candidate itself is the record") {
		t.Error("cerne-brainstorming does not say the candidate is the record")
	}
	for _, want := range []string{
		"`cerne work start \"<id>: <what> — planning\" --ref <id>`",
		"`cerne work done W-… --note \"<where it stopped>\"`",
		"Once the human has chosen the execution method, run `cerne feature start <id>`",
		"If the human says to stop before execution, do not start",
		"must appear as a step in the task that owns it, or be removed from the text",
	} {
		if !strings.Contains(text["cerne-writing-plans"], want) {
			t.Errorf("cerne-writing-plans lacks %q", want)
		}
	}
}

// TestSuperpowersSkillsTakeTheLanguageFromTheStub pins the Gauntlet finding
// of F-0542: in a pt-BR project with no DOCS LANGUAGE line, an agent sent to
// `cerne guide` for the section names read the guide's English and wrote an
// English spec and plan. The brainstorming skill writes on the stub cerne
// materializes, whose headings set the language, bar line included; the
// writing-plans one replaces the plan's stub and takes docs_language (F-0803,
// TestWritingPlansNamesItsSections). Neither asks the project-agnostic guide.
func TestSuperpowersSkillsTakeTheLanguageFromTheStub(t *testing.T) { // F-0542 crit. 5, 6
	for _, s := range Optional() {
		wants := []string{
			"the stub's headings set the language",
			"`cerne guide` does not know the project's language",
			"`Barra:` in a pt-BR stub",
			"`Bar:` in an English one",
		}
		if s.Name == "cerne-writing-plans" {
			wants = wants[1:2]
		}
		for _, want := range wants {
			if !strings.Contains(s.Content, want) {
				t.Errorf("%s lacks %q", s.Name, want)
			}
		}
		if strings.Contains(s.Content, "`cerne guide \"") {
			t.Errorf("%s still sends the agent to a `cerne guide \"…\"` answer for the project's forms", s.Name)
		}
	}
}

// F-0803 crit. 17: the writing-plans skill keeps its detailed plan: it writes
// the six sections itself, named in both languages, in the project's
// docs_language.
func TestWritingPlansNamesItsSections(t *testing.T) {
	var text string
	for _, s := range Optional() {
		if s.Name == "cerne-writing-plans" {
			text = s.Content
		}
	}
	for _, l := range doclang.Langs() {
		for _, h := range doclang.LegacyPlanSections(l) {
			if !strings.Contains(text, h) {
				t.Errorf("%s: skill lacks the heading %q", l, h)
			}
		}
	}
	for _, want := range []string{"`docs_language`", "replace the whole template"} {
		if !strings.Contains(text, want) {
			t.Errorf("skill lacks %q", want)
		}
	}
	if strings.Contains(text, "the stub's headings set the language") {
		t.Error("skill still takes the language from the stub")
	}
}
