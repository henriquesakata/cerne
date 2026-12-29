package skills

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
)

// target describes where one agent reads skills and which project doc, if any,
// carries the pointer to the installed guide.
type target struct {
	skillsDir string // project-relative, slash-separated
	pointer   string // AGENTS.md / GEMINI.md, "" when the agent needs none
	// instructions is cerne's own instructions file, written whole instead of a
	// pointer block in a project doc ("" when the agent has none; F-0444).
	instructions string
}

// targets are the project-level skills paths confirmed in each agent's
// official docs (F-0362): Codex scans .agents/skills (R-0064), Gemini CLI reads
// .gemini/skills (R-0065), Cursor reads .cursor/skills (R-0066).
var targets = map[hooks.Provider]target{
	hooks.ProviderCursor: {skillsDir: ".cursor/skills"},
	hooks.ProviderCodex:  {skillsDir: ".agents/skills", pointer: "AGENTS.md"},
	hooks.ProviderGemini: {skillsDir: ".gemini/skills", pointer: "GEMINI.md"},
	// Copilot's three surfaces read .github/skills and .github/instructions
	// (F-0444); the team's copilot-instructions.md is never touched.
	hooks.ProviderCopilot: {skillsDir: ".github/skills", instructions: ".github/instructions/cerne.instructions.md"},
	// Droid reads .agents/skills and AGENTS.md too (R-0185): Codex's copy and
	// pointer serve both, never a second one (F-0569).
	hooks.ProviderDroid: {skillsDir: ".agents/skills", pointer: "AGENTS.md"},
}

const (
	pointerBegin = "<!-- cerne:authoring-guide:begin (managed by `cerne skill install`; do not edit) -->"
	pointerEnd   = "<!-- cerne:authoring-guide:end -->"
	guideName    = "cerne-authoring"
)

// claudeConnected reports whether Claude Code is connected to the project:
// .claude/skills exists, or the committed settings wire a cerne hook (a new
// worktree has the second but not the first; F-0630).
func claudeConnected(projDir string) bool {
	if _, err := os.Stat(filepath.Join(projDir, ".claude", "skills")); err == nil {
		return true
	}
	return hooks.ClaudeWired(projDir)
}

// copilotRelDir is CopilotDir, project-relative and slash-separated.
func copilotRelDir(projDir string) string {
	if claudeConnected(projDir) {
		return ".claude/skills"
	}
	return targets[hooks.ProviderCopilot].skillsDir
}

// CopilotDir is the one folder cerne delivers Copilot's skills to: Copilot
// reads .claude/skills as well as .github/skills and loads the first copy it
// finds, so a second copy only shadows the first (F-0630, R-0226).
func CopilotDir(projDir string) string {
	return filepath.Join(projDir, filepath.FromSlash(copilotRelDir(projDir)))
}

// GuideDir is the folder agent p reads its skills from; the empty provider is
// Claude Code.
func GuideDir(projDir string, p hooks.Provider) string {
	switch p {
	case hooks.ProviderClaude, "":
		return filepath.Join(projDir, ".claude", "skills")
	case hooks.ProviderCopilot:
		return CopilotDir(projDir)
	}
	return filepath.Join(projDir, filepath.FromSlash(targets[p].skillsDir))
}

// installProvider delivers agent p's skills. primaryWritten says the caller
// has just written .claude/skills, so Copilot's delivery there is done; the
// skill folders in skip are left as they are (B-0174).
func installProvider(projDir string, p hooks.Provider, primaryWritten bool, skip []string) []Result {
	t, ok := targets[p]
	if !ok { // Claude Code is always installed above; unknown names are ignored
		return nil
	}
	if p == hooks.ProviderCursor {
		return installCursorSkills(projDir, t, skip)
	}
	if p == hooks.ProviderCopilot {
		return installCopilotSkills(projDir, t, primaryWritten, skip)
	}
	rel := t.skillsDir + "/" + guideName
	res := Result{Skill: guideName, Path: rel, Agent: p, Status: StatusUnchanged}
	dst := filepath.Join(projDir, filepath.FromSlash(rel), "SKILL.md")
	if slices.Contains(skip, rel) {
		// left as it is; the pointer below still names it
	} else if link := symlinkOnPath(projDir, rel+"/SKILL.md"); link != "" {
		res.Status, res.Note = StatusSkipped, link+" is a symlink — not written through; copy .claude/skills/"+guideName+"/SKILL.md to "+rel+"/SKILL.md by hand"
		return []Result{res}
	} else if st, err := writeSkillFiles(dst, authoringSkill()); err != nil {
		res.Status, res.Note = StatusSkipped, "could not write "+rel+"/SKILL.md ("+err.Error()+") — copy .claude/skills/"+guideName+"/SKILL.md there by hand"
		return []Result{res}
	} else {
		res.Status = st
	}
	out := []Result{res}
	if t.pointer != "" {
		pr := writePointer(projDir, t.pointer, rel+"/SKILL.md", false)
		pr.Agent = p
		out = append(out, pr)
	}
	if t.instructions != "" {
		for _, ir := range writeInstructions(projDir, t.instructions, rel+"/SKILL.md", skip) {
			ir.Agent = p
			out = append(out, ir)
		}
	}
	return out
}

// installCursorSkills delivers every canonical skill to .cursor/skills/ (F-0527).
func installCursorSkills(projDir string, t target, skip []string) []Result {
	out := make([]Result, 0, len(All()))
	for _, s := range All() {
		rel := t.skillsDir + "/" + s.Name
		if slices.Contains(skip, rel) {
			continue
		}
		res := Result{Skill: s.Name, Path: rel, Agent: hooks.ProviderCursor}
		dst := filepath.Join(projDir, filepath.FromSlash(rel), "SKILL.md")
		if link := symlinkOnPath(projDir, rel+"/SKILL.md"); link != "" {
			res.Status, res.Note = StatusSkipped, link+" is a symlink — not written through; replace it with a folder and run `cerne skill install --provider cursor` again"
			out = append(out, res)
			continue
		}
		st, err := writeSkillFiles(dst, s)
		if err != nil {
			res.Status, res.Note = StatusSkipped, "could not write "+rel+"/SKILL.md ("+err.Error()+") — fix the folder and run `cerne skill install --provider cursor` again"
		} else {
			res.Status = st
		}
		out = append(out, res)
	}
	return out
}

// installCopilotSkills delivers the whole skill set to CopilotDir and points
// the instructions file at it (F-0630). In .claude/skills it creates only
// what is absent: another agent's copy is never rewritten (F-0477).
func installCopilotSkills(projDir string, t target, primaryWritten bool, skip []string) []Result {
	rel := copilotRelDir(projDir)
	shared := rel == ".claude/skills"
	var out []Result
	for _, s := range installed(projDir) {
		if shared && primaryWritten {
			break
		}
		skillRel := rel + "/" + s.Name
		if slices.Contains(skip, skillRel) {
			continue
		}
		res := Result{Skill: s.Name, Path: skillRel, Agent: hooks.ProviderCopilot}
		dst := filepath.Join(projDir, filepath.FromSlash(skillRel), "SKILL.md")
		if link := symlinkOnPath(projDir, skillRel+"/SKILL.md"); link != "" {
			res.Status, res.Note = StatusSkipped, link+" is a symlink — not written through; replace it with a folder and run `cerne skill install --provider copilot` again"
		} else if _, err := os.Stat(dst); shared && err == nil {
			res.Status = StatusUnchanged
		} else if st, err := writeSkillFiles(dst, s); err != nil {
			res.Status, res.Note = StatusSkipped, "could not write "+skillRel+"/SKILL.md ("+err.Error()+") — fix the folder and run `cerne skill install --provider copilot` again"
		} else {
			res.Status = st
		}
		out = append(out, res)
	}
	for _, ir := range writeInstructions(projDir, t.instructions, rel+"/"+guideName+"/SKILL.md", skip) {
		ir.Agent = hooks.ProviderCopilot
		out = append(out, ir)
	}
	if shared {
		out = append(out, pruneCopilotDuplicates(projDir)...)
	}
	return out
}

// installOptional delivers the optional skills to agent p's skills folder
// when the project chose them (F-0542); a write it cannot make is skipped.
func installOptional(projDir string, p hooks.Provider, skip []string) []Result {
	t, ok := targets[p]
	if !ok || t.skillsDir == "" || p == hooks.ProviderCopilot || !project.SuperpowersSkills(projDir) { // "" would be the project root; Copilot's set already has them (F-0630)
		return nil
	}
	var out []Result
	for _, s := range Optional() {
		rel := t.skillsDir + "/" + s.Name
		if slices.Contains(skip, rel) {
			continue
		}
		res := Result{Skill: s.Name, Path: rel, Agent: p}
		if link := symlinkOnPath(projDir, rel+"/SKILL.md"); link != "" {
			res.Status, res.Note = StatusSkipped, link+" is a symlink — not written through; replace it with a folder and run `cerne skill install` again"
		} else if st, err := writeSkillFiles(filepath.Join(projDir, filepath.FromSlash(rel), "SKILL.md"), s); err != nil {
			res.Status, res.Note = StatusSkipped, "could not write "+rel+" ("+err.Error()+") — fix the folder and run `cerne skill install` again"
		} else {
			res.Status = st
		}
		out = append(out, res)
	}
	return out
}

// copilotInstructions renders the always-applied instructions file.
func copilotInstructions(skillPath string) string {
	return "---\ndescription: cerne project rules — work registration discipline\napplyTo: \"**\"\nexcludeAgent: \"code-review\"\n---\n\n" +
		hooks.RegisterRules + "\n\ncerne authoring guide: before creating or managing cerne features, decisions or references, read `" + skillPath + "`.\n"
}

// copilotReviewFile is the instructions file only Copilot code review reads.
const copilotReviewFile = ".github/instructions/cerne-review.instructions.md"

// reviewRules is the body of the review file (F-0639).
const reviewRules = `These instructions are for reviewing a pull request. In any other task, ignore them.

1. Find the pull request's card: an id such as F-0123, B-0123 or T-0123, looked up in the title first, then the branch name, then the description. Ignore ids that appear only in the changed code or its comments. When one place names several ids, check each card.
2. Read the card's numbered acceptance criteria from its current spec. When the cerne MCP server is available, call its ` + "`show`" + ` tool with that id and use only the numbered criteria of the spec, not the plan, the result or older revisions. When the server is missing, the call fails, or it returns no numbered criteria, read the "Acceptance criteria" section of the pull request description instead.
3. For each criterion the diff itself fails or contradicts, comment on the lines involved and cite it as "criterion N". Skip a criterion you cannot judge from the diff, such as one met by code the pull request does not touch: do not report it as unmet.
4. Do not comment on cerne's documentation process: cards, specs, ` + "`docs.lock`, `.docs/`" + ` or work registration, unless a numbered criterion is about it.

If neither source gives you acceptance criteria, review as usual and say once, in the review summary, that you found no acceptance criteria.
`

// copilotReviewInstructions renders the file that tells Copilot code review to
// check the diff against the card's criteria; the cloud agent skips it.
func copilotReviewInstructions() string {
	return "---\ndescription: cerne code review — check the pull request against its card's acceptance criteria\napplyTo: \"**\"\nexcludeAgent: \"cloud-agent\"\n---\n\n" + reviewRules
}

// writeInstructions writes cerne's own instructions files: the registration
// floor plus the pointer to the skill, and the code-review file. Never through
// a symlink, and not the files in skip.
func writeInstructions(projDir, rel, skillPath string, skip []string) []Result {
	var out []Result
	if !slices.Contains(skip, rel) {
		out = append(out, writeManaged(projDir, rel, guideName+" instructions", copilotInstructions(skillPath), "the registration rules"))
	}
	if !slices.Contains(skip, copilotReviewFile) {
		out = append(out, writeManaged(projDir, copilotReviewFile, guideName+" review instructions", copilotReviewInstructions(), "the review instructions"))
	}
	return out
}

func writeManaged(projDir, rel, name, content, what string) Result {
	res := Result{Skill: name, Path: rel}
	if link := symlinkOnPath(projDir, rel); link != "" {
		res.Status, res.Note = StatusSkipped, link+" is a symlink — not written through; copy "+what+" there by hand"
		return res
	}
	st, err := writeSkill(filepath.Join(projDir, filepath.FromSlash(rel)), content)
	if err != nil {
		res.Status, res.Note = StatusSkipped, "could not write "+rel+" ("+err.Error()+")"
		return res
	}
	res.Status = st
	return res
}

func authoringSkill() Skill {
	for _, s := range All() {
		if s.Name == guideName {
			return s
		}
	}
	panic("skills: " + guideName + " not embedded")
}

// symlinkOnPath is hooks.SymlinkOnPath: the first symlink on a managed path.
var symlinkOnPath = hooks.SymlinkOnPath

// scanBlock finds the managed block by line-anchored markers outside ``` / ~~~
// fences. It returns the byte range [start,end) of the block (end excludes the
// final EOL), or found=false when there is none, or ok=false when the markers
// are duplicated or out of order.
func scanBlock(raw []byte) (start, end int, found, ok bool) {
	var begins, ends [][2]int
	fence := ""
	off := 0
	for _, line := range bytes.SplitAfter(raw, []byte("\n")) {
		text := strings.TrimRight(string(line), "\r\n")
		trim := strings.TrimLeft(text, " ")
		switch {
		case fence != "":
			if strings.HasPrefix(trim, fence) {
				fence = ""
			}
		case strings.HasPrefix(trim, "```"):
			fence = "```"
		case strings.HasPrefix(trim, "~~~"):
			fence = "~~~"
		case text == pointerBegin:
			begins = append(begins, [2]int{off, off + len(text)})
		case text == pointerEnd:
			ends = append(ends, [2]int{off, off + len(text)})
		}
		off += len(line)
	}
	switch {
	case len(begins) == 0 && len(ends) == 0:
		return 0, 0, false, true
	case len(begins) != 1 || len(ends) != 1 || ends[0][0] < begins[0][1]:
		return 0, 0, false, false
	}
	return begins[0][0], ends[0][1], true, true
}

// StripManagedBlock returns raw without cerne's managed block. Without a block,
// or with duplicated or out-of-order markers, it returns raw intact.
func StripManagedBlock(raw []byte) []byte {
	start, end, found, ok := scanBlock(raw)
	if !found || !ok {
		return raw
	}
	out := append(append([]byte{}, raw[:start]...), raw[end:]...)
	if out = bytes.TrimRight(out, "\r\n"); len(out) > 0 {
		out = append(out, '\n')
	}
	return out
}

// pointerUsage is how to use cerne, for the agents that read the block and may
// have no session hook (F-0722): at most 6 lines, it enters every session.
const pointerUsage = "- Start with `cerne next`; open a card with `cerne context <id>`.\n" +
	"- Before you decide or debug something, run `cerne search \"<topic>\"`: it may be settled already.\n" +
	"- Register the work before you start it: a card (`cerne feature new`, `cerne bug new`) when the project keeps cards, else `cerne work start`.\n" +
	"- Record what the code does not tell with `cerne note new`, not in this file.\n" +
	"- Anything else: `cerne guide \"<question>\"`."

// writePointer adds or refreshes the single managed block in a user-owned doc.
// It never rewrites anything outside the markers, never writes through a
// symlink, mirrors the file's predominant line ending, writes atomically, and
// leaves the file byte-identical when the block is already current.
func writePointer(projDir, name, skillPath string, dry bool) Result {
	res := Result{Skill: guideName + " pointer", Path: name}
	skip := func(note string) Result {
		res.Status, res.Note = StatusSkipped, note
		return res
	}
	path := filepath.Join(projDir, name)
	fi, err := os.Lstat(path)
	exists := err == nil
	if err != nil && !os.IsNotExist(err) {
		return skip("cannot inspect " + name + ": " + err.Error())
	}
	line := "read " + skillPath + " before creating or managing cerne features"
	if exists && fi.Mode()&os.ModeSymlink != 0 {
		return skip(name + " is a symlink — not written through; add this line to its target by hand: " + line)
	}
	var raw []byte
	if exists {
		if raw, err = os.ReadFile(path); err != nil {
			return skip("cannot read " + name + ": " + err.Error())
		}
		if !utf8.Valid(raw) || bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) || bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
			return skip(name + " is not UTF-8 — left untouched; add this line by hand: " + line)
		}
	}
	nl := "\n"
	if crlf := bytes.Count(raw, []byte("\r\n")); crlf > bytes.Count(raw, []byte("\n"))-crlf {
		nl = "\r\n"
	}
	block := pointerBegin + nl +
		"cerne authoring guide: before creating or managing cerne features, decisions or references, read `" + skillPath + "`." + nl +
		strings.ReplaceAll(pointerUsage, "\n", nl) + nl +
		pointerEnd

	start, end, found, ok := scanBlock(raw)
	if !ok {
		return skip("the cerne markers in " + name + " are duplicated or unbalanced — fix or remove them by hand, then rerun")
	}
	var out []byte
	if found {
		out = append(append(append([]byte{}, raw[:start]...), block...), raw[end:]...)
	} else {
		out = raw
		if len(out) > 0 {
			if !bytes.HasSuffix(out, []byte("\n")) {
				out = append(out, nl...)
			}
			out = append(out, nl...)
		}
		out = append(append(out, block...), nl...)
	}
	if exists && bytes.Equal(out, raw) {
		res.Status = StatusUnchanged
		return res
	}
	if dry {
		return res
	}
	mode := os.FileMode(0o644)
	if exists {
		mode = fi.Mode().Perm()
	}
	if err := writeAtomic(path, out, mode); err != nil {
		return skip("cannot write " + name + ": " + err.Error())
	}
	res.Status = StatusCreated
	if exists {
		res.Status = StatusUpdated
	}
	return res
}

// writeAtomic writes via a temp file in the same directory and a rename, so a
// crash never leaves the user's file half-written.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".cerne-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := firstErr(werr, cerr, os.Chmod(tmp, mode)); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// AgentLines is the per-agent summary `cerne skill install` prints: one line for
// every agent, connected or not. It says "delivered" plus the documented load
// condition — never "loaded", which cerne cannot verify — and keeps the reason
// and manual step of anything skipped. Claude Code is "delivered" only when
// results carry its copy, and each agent's path is the folder it reads (F-0630).
func AgentLines(projDir string, results []Result, detected []hooks.Provider) []string {
	has := map[hooks.Provider]bool{}
	for _, p := range detected {
		has[p] = true
	}
	claude := false
	for _, r := range results {
		claude = claude || (r.Agent == "" && strings.HasPrefix(r.Path, ".claude/skills/"))
	}
	lines := []string{"claude: not connected (no .claude/) — run 'cerne hook install --provider claude' first, then 'cerne skill install'"}
	if claude {
		lines[0] = "claude: guide delivered to .claude/skills/" + guideName + "/SKILL.md — " + hooks.GuideCondition(hooks.ProviderClaude)
	}
	for _, p := range hooks.AgentProviders() {
		dir := hooks.ConfigDir(p)
		if !has[p] {
			if p == hooks.ProviderCopilot {
				dir = ".github/copilot-instructions.md, hooks/, skills/ or agents"
			}
			lines = append(lines, string(p)+": not detected (no "+dir+"/) — run 'cerne hook install --provider "+string(p)+"' first, then 'cerne skill install'")
			continue
		}
		line := string(p) + ": guide delivered to " + GuidePath(projDir, p) + " — " + hooks.GuideCondition(p) + "; cerne cannot verify the agent loads it"
		for _, r := range results {
			if r.Agent == p && r.Status == StatusSkipped {
				line = string(p) + ": skipped (" + r.Path + ") — " + r.Note
				break
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// AgentSummary splits the known agents into the connected ones (agents, minus
// a skipped delivery) and the ones still to connect. A skipped delivery is in
// neither: AgentLines carries its reason. Both come in display order, Claude
// Code first (F-0630).
func AgentSummary(results []Result, agents []hooks.Provider) (connected, missing []string) {
	given := map[hooks.Provider]bool{}
	for _, p := range agents {
		given[p] = true
	}
	skipped := map[hooks.Provider]bool{}
	for _, r := range results {
		if r.Status == StatusSkipped {
			skipped[r.Agent] = true
		}
	}
	for _, p := range append([]hooks.Provider{hooks.ProviderClaude}, hooks.AgentProviders()...) {
		switch {
		case skipped[p]:
		case given[p]:
			connected = append(connected, string(p))
		default:
			missing = append(missing, string(p))
		}
	}
	return connected, missing
}

// GuidePath is the project-relative path of the authoring guide agent p reads.
func GuidePath(projDir string, p hooks.Provider) string {
	rel, _ := filepath.Rel(projDir, GuideDir(projDir, p))
	return filepath.ToSlash(rel) + "/" + guideName + "/SKILL.md"
}

// guideSet is what Codex, Gemini and Droid hold: the guide, plus the optional
// skills the project chose.
func guideSet(projDir string) []Skill {
	set := []Skill{authoringSkill()}
	if project.SuperpowersSkills(projDir) {
		set = append(set, Optional()...)
	}
	return set
}

// skillSet is the skills agent p holds.
func skillSet(projDir string, p hooks.Provider) []Skill {
	switch p {
	case hooks.ProviderClaude, "", hooks.ProviderCopilot, hooks.ProviderCursor:
		return installed(projDir)
	}
	return guideSet(projDir)
}

// InstallGuide writes the skills of agent p that are missing from GuideDir and
// returns the guide's project-relative path (F-0630). It never rewrites a file
// that is there, nor touches a pointer or instructions file: those are often
// committed, and a tracked file is not renewed on its own (B-0099).
func InstallGuide(projDir string, p hooks.Provider) (string, error) {
	rel := GuidePath(projDir, p)
	set := skillSet(projDir, p)
	root := GuideDir(projDir, p)
	rootRel := filepath.ToSlash(filepath.Dir(filepath.Dir(rel)))
	for _, s := range set {
		dst := filepath.Join(root, filepath.FromSlash(s.RelPath))
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if link := symlinkOnPath(projDir, rootRel+"/"+s.RelPath); link != "" {
			return rel, fmt.Errorf("%s is a symlink — not written through", link)
		}
		if _, err := writeSkillFiles(dst, s); err != nil {
			return rel, err
		}
	}
	return rel, nil
}
