package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestParityMatrixGolden (F-0174 crit. 6, F-0527 crit. 5): the committed doc is exactly what
// the in-code table renders — the published matrix cannot drift from the
// installer. Regenerate with: go test ./internal/hooks/ -run TestParityMatrixGolden -update
func TestParityMatrixGolden(t *testing.T) {
	// F-0527 crit. 5
	if *update {
		if err := os.WriteFile("../../docs/provider-parity.md", []byte(ParityMatrix()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile("../../docs/provider-parity.md")
	if err != nil {
		t.Fatalf("golden missing (generate it from ParityMatrix()): %v", err)
	}
	// autocrlf materializes the file with CRLF on Windows checkouts (F-0185);
	// only EOL is normalized — any content byte still fails the compare.
	want := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if got := ParityMatrix(); got != want {
		t.Fatalf("docs/provider-parity.md drifted from the code table — regenerate it from ParityMatrix().\n--- got ---\n%s", got)
	}
}

// TestParityMatrixCoversProviders: every provider column and the degraded
// marker are present — a row cannot silently omit a provider.
func TestParityMatrixCoversProviders(t *testing.T) {
	m := ParityMatrix()
	for _, want := range []string{"Claude Code", "Cursor", "Codex CLI", "Gemini CLI", "degraded"} {
		if !strings.Contains(m, want) {
			t.Fatalf("matrix missing %q", want)
		}
	}
}

// TestParityMatrixShowsCopilotBySurface (F-0631 crit. 7): the rendered matrix
// carries the measured Copilot state per surface, with each run's version and date.
func TestParityMatrixShowsCopilotBySurface(t *testing.T) {
	// F-0631 crit. 7
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatal(err)
	}
	m := ParityMatrix()
	if !strings.Contains(m, "Copilot by surface") {
		t.Fatal("matrix lacks the Copilot by surface section")
	}
	for s, p := range LatestBySurface(ps) {
		v, _, _ := strings.Cut(p.SurfaceVersion, "+")
		if !strings.Contains(m, s+" "+v+" ("+p.Date+")") {
			t.Errorf("section lacks the %s run header", s)
		}
	}
}

// TestParityCopilotColumn (F-0444 crit. 4): every row states the real Copilot
// state, the degraded ones carry their reason, and the guide condition exists.
func TestParityCopilotColumn(t *testing.T) {
	for _, r := range ParityRows() {
		if r.For(ProviderCopilot) == "" {
			t.Errorf("row %q has no Copilot cell", r.Capability)
		}
		if d, reason := r.Degraded(ProviderCopilot); d {
			if reason == "" {
				t.Errorf("row %q: degraded without a reason", r.Capability)
			}
		}
	}
	if GuideCondition(ProviderCopilot) == "" {
		t.Error("no guide condition for copilot")
	}
	if !strings.Contains(ParityMatrix(), "GitHub Copilot") {
		t.Error("matrix lacks the Copilot column")
	}
}

// TestParityCopilotStatesTheProbedLimits (F-0444, F-0625 crit. 14): the five
// cells F-0625 wired are no longer degraded and each names the live probe that
// verified it; the actor marker stays CLI-only.
func TestParityCopilotStatesTheProbedLimits(t *testing.T) {
	// F-0625 crit. 14
	byCap := map[string]ParityRow{}
	for _, r := range ParityRows() {
		byCap[r.Capability] = r
	}
	for _, c := range []string{"Stop closeout", "Handoff code through compaction", "Notes matching the prompt (B-0020)", "Subagents with live board", "Double execution with the .claude hooks"} {
		cell := byCap[c].For(ProviderCopilot)
		if d, _ := byCap[c].Degraded(ProviderCopilot); d || !strings.Contains(cell, "Copilot CLI 1.0.128") || !strings.Contains(cell, "2026-12-16") {
			t.Errorf("%s: Copilot cell = %q, want wired and dated by the live probe", c, cell)
		}
	}
	actor := byCap["CERNE_ACTOR=agent (human gates)"].For(ProviderCopilot)
	for _, want := range []string{"Copilot CLI 1.0.128", "VS Code 1.151.0", "app 1.8.0", "cloud agent"} {
		if !strings.Contains(actor, want) {
			t.Errorf("actor cell lacks %q: %s", want, actor)
		}
	}
}

// TestCopilotPromptNotesAgreesWithMatrix (F-0625 crit. 10): cerne.json wires
// userPromptSubmitted if and only if the matrix says the prompt notes reach
// Copilot.
func TestCopilotPromptNotesAgreesWithMatrix(t *testing.T) {
	// F-0625 crit. 10
	raw, err := copilotHooksBytes()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	_, wired := doc.Hooks["userPromptSubmitted"]
	for _, r := range ParityRows() {
		if r.Capability != "Notes matching the prompt (B-0020)" {
			continue
		}
		if d, _ := r.Degraded(ProviderCopilot); wired == d {
			t.Fatalf("install wires userPromptSubmitted = %v, matrix degraded = %v: %s", wired, d, r.Copilot)
		}
		return
	}
	t.Fatal("no prompt-notes row in the parity matrix")
}

// TestParityWakeRow (F-0491 crit. 7): the matrix says which harness wakes an
// idle session — Claude Code, with the bypass caveat — and every other one is
// degraded with its reason; the Codex channel and prompt-notes rows include
// the prompt hook.
func TestParityWakeRow(t *testing.T) {
	var wake, channel, notes ParityRow
	for _, r := range ParityRows() {
		switch r.Capability {
		case "Wake an idle session (F-0491)":
			wake = r
		case "Project channel mid-session (F-0325, B-0054)":
			channel = r
		case "Notes matching the prompt (B-0020)":
			notes = r
		}
	}
	// The Codex prompt hook carries the prompt notes too (a deliberate side
	// effect): that row must not still say it is not wired.
	if d, _ := notes.Degraded(ProviderCodex); d || !strings.Contains(notes.Codex, "UserPromptSubmit") {
		t.Errorf("Codex prompt-notes cell = %q, want the wired UserPromptSubmit hook", notes.Codex)
	}
	if wake.Capability == "" {
		t.Fatal("no wake row in the parity matrix")
	}
	if d, _ := wake.Degraded(ProviderClaude); d || !strings.Contains(wake.Claude, "bypassPermissions") || !strings.Contains(wake.Claude, "next contact point") {
		t.Errorf("Claude Code cell = %q, want the inbox wake with the bypass caveat", wake.Claude)
	}
	for _, p := range []Provider{ProviderCursor, ProviderCodex, ProviderGemini} {
		if d, reason := wake.Degraded(p); !d || reason == "" {
			t.Errorf("%s cell = %q, want degraded with a reason", p, wake.For(p))
		}
	}
	// F-0640 crit. 8: Copilot wakes through cerne's extension, with its gates.
	if d, _ := wake.Degraded(ProviderCopilot); d {
		t.Errorf("Copilot wake cell is degraded: %q", wake.Copilot)
	}
	for _, w := range []string{"extension.mjs", "experimental", "trusted folder", `Yes, and always allow`, "app", "allow-all"} {
		if !strings.Contains(wake.Copilot, w) {
			t.Errorf("Copilot wake cell lacks %q: %q", w, wake.Copilot)
		}
	}
	if !strings.Contains(channel.Codex, "UserPromptSubmit") {
		t.Errorf("Codex channel cell = %q, want the prompt hook", channel.Codex)
	}
}

// F-0512 crit. 6: the matrix states the Cursor sandbox file, what --network
// does there, and the Cursor MCP file — none of them degraded.
func TestParityCursorSandboxNetworkAndMCP(t *testing.T) {
	want := map[string][]string{
		"sandbox": {".cursor/sandbox.json", "additionalReadwritePaths", "~/.cursor/sandbox.json"},
		"network": {"--network", "networkPolicy.allow", "deny"},
		"mcp":     {".cursor/mcp.json", "cerne mcp"},
	}
	found := map[string]bool{}
	for _, r := range ParityRows() {
		c := strings.ToLower(r.Capability)
		for key, needles := range want {
			if !strings.Contains(c, key) {
				continue
			}
			found[key] = true
			if d, _ := r.Degraded(ProviderCursor); d {
				t.Errorf("row %q: Cursor cell degraded", r.Capability)
			}
			for _, n := range needles {
				if !strings.Contains(r.Cursor, n) {
					t.Errorf("row %q: Cursor cell lacks %q: %s", r.Capability, n, r.Cursor)
				}
			}
		}
	}
	for key := range want {
		if !found[key] {
			t.Errorf("no %s row in the parity matrix", key)
		}
	}
}

// F-0512 crit. 6 (review #6): a provider whose install writes no sandbox or
// MCP file gets n/a in those rows, so cerne harness reports no "missing" gap
// whose fix would write nothing.
func TestParitySandboxAndMCPRowsAreNotApplicableWhereNothingIsWritten(t *testing.T) {
	na := map[string][]Provider{
		"Agent sandbox":    {ProviderClaude, ProviderGemini, ProviderCopilot},
		"Network for pull": {ProviderClaude, ProviderGemini, ProviderCopilot},
		"MCP server":       {ProviderClaude},
	}
	for _, r := range ParityRows() {
		for prefix, ps := range na {
			if !strings.HasPrefix(r.Capability, prefix) {
				continue
			}
			for _, p := range ps {
				if r.For(p) != NotApplicable {
					t.Errorf("row %q, %s = %q, want %q", r.Capability, p, r.For(p), NotApplicable)
				}
			}
		}
	}
}

// TestParityCursorCompactionHandoff (F-0525 crit. 6): Cursor's compaction
// handoff row is wired, not degraded.
func TestParityCursorCompactionHandoff(t *testing.T) {
	var handoff ParityRow
	for _, r := range ParityRows() {
		if r.Capability == "Handoff code through compaction" {
			handoff = r
		}
	}
	if d, _ := handoff.Degraded(ProviderCursor); d {
		t.Fatalf("Cursor compaction still degraded: %q", handoff.Cursor)
	}
	for _, want := range []string{"preCompact", "postToolUse", "additional_context"} {
		if !strings.Contains(handoff.Cursor, want) {
			t.Errorf("Cursor cell lacks %q: %s", want, handoff.Cursor)
		}
	}
	row := ParityRow{}
	for _, r := range ParityRows() {
		if r.Capability == "Document author (CERNE_PROVIDER, F-0375)" {
			row = r
		}
	}
	if !strings.Contains(row.Cursor, "CURSOR_CONVERSATION_ID") {
		t.Fatalf("document author cell lacks CURSOR_CONVERSATION_ID: %q", row.Cursor)
	}
}

// TestParityCursorDocumentAuthor (F-0513 crit. 5): Cursor's document author
// is no longer degraded — the cell says the model comes from the hook payload,
// as provider cursor, and that ambiguity leaves it empty — and the Cursor
// install reports no skipped CERNE_PROVIDER line.
func TestParityCursorDocumentAuthor(t *testing.T) {
	var author ParityRow
	for _, r := range ParityRows() {
		if r.Capability == "Document author (CERNE_PROVIDER, F-0375)" {
			author = r
		}
	}
	if d, _ := author.Degraded(ProviderCursor); d {
		t.Fatalf("Cursor document author still degraded: %q", author.Cursor)
	}
	for _, want := range []string{"hook payload", "provider cursor", "no model"} {
		if !strings.Contains(author.Cursor, want) {
			t.Errorf("Cursor cell lacks %q: %s", want, author.Cursor)
		}
	}
	results, err := Install(t.TempDir(), ProviderCursor)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Asset == "cursor: CERNE_PROVIDER" {
			t.Fatalf("Cursor install still reports %s as %s: %s", r.Asset, r.Status, r.Note)
		}
	}
}

// F-0569 crit. 6: every row states the real Droid state, the degraded ones
// carry their reason, the guide condition exists and the doc has the column.
// Every agent of AgentProviders gets a cell, so the next one cannot be missed.
func TestParityDroidColumn(t *testing.T) {
	deg := 0
	for _, r := range ParityRows() {
		for _, p := range append([]Provider{ProviderClaude}, AgentProviders()...) {
			if r.For(p) == "" {
				t.Errorf("row %q has no %s cell", r.Capability, p)
			}
		}
		if d, reason := r.Degraded(ProviderDroid); d {
			deg++
			if reason == "" {
				t.Errorf("row %q: degraded without a reason", r.Capability)
			}
		}
	}
	if deg == 0 {
		t.Error("expected degraded Droid rows (subagents, wake)")
	}
	if GuideCondition(ProviderDroid) == "" {
		t.Error("no guide condition for droid")
	}
	if !strings.Contains(ParityMatrix(), "| Droid (Factory) |") {
		t.Error("matrix lacks the Droid column")
	}
}

// parityProviders are the agent columns of the matrix header, in order.
func parityProviders(t *testing.T) []string {
	t.Helper()
	for _, l := range strings.Split(ParityMatrix(), "\n") {
		if strings.HasPrefix(l, "| Capability |") {
			var names []string
			for _, c := range strings.Split(strings.Trim(l, "| "), "|")[1:] {
				names = append(names, strings.TrimSpace(c))
			}
			return names
		}
	}
	t.Fatal("matrix has no header row")
	return nil
}

// shortName is how prose names an agent: "GitHub Copilot" → "Copilot",
// "Codex CLI" → "Codex", "Droid (Factory)" → "Droid".
func shortName(n string) string {
	n, _, _ = strings.Cut(n, " (")
	return strings.TrimSuffix(strings.TrimPrefix(n, "GitHub "), " CLI")
}

func readDocFile(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile("../../" + rel)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// F-0582 crit. 3: every agent with a matrix column is named in the pages
// that list the agents, and the count in status-and-limitations matches.
func TestDocsNameEveryParityProvider(t *testing.T) {
	names := parityProviders(t)
	integrations := readDocFile(t, "docs/reference/agent-integrations.md")
	opening := ""
	for _, para := range strings.Split(integrations, "\n\n") {
		if p := strings.TrimSpace(para); p != "" && !strings.HasPrefix(p, "#") && !strings.HasPrefix(p, "[") {
			opening = p
			break
		}
	}
	for _, n := range names {
		rows := 0
		for _, l := range strings.Split(integrations, "\n") {
			if cells := strings.Split(l, "|"); len(cells) > 2 && strings.Trim(strings.TrimSpace(cells[1]), "*") == n {
				rows++
			}
		}
		if rows != 2 {
			t.Errorf("agent-integrations.md: %q has %d table rows, want one in each of its two tables", n, rows)
		}
		if !strings.Contains(opening, shortName(n)) {
			t.Errorf("agent-integrations.md opening does not name %s: %q", shortName(n), opening)
		}
		if !strings.Contains(readDocFile(t, "docs/reference/what-you-need.md"), shortName(n)) {
			t.Errorf("what-you-need.md does not name %s", shortName(n))
		}
	}
	onPath := ""
	for _, l := range strings.Split(readDocFile(t, "docs/first-week.md"), "\n") {
		if strings.Contains(l, "CLI is on your `PATH`") {
			onPath = l
		}
	}
	for _, n := range names[1:] { // Claude Code is the one init connects on its own
		if !strings.Contains(onPath, shortName(n)) {
			t.Errorf("first-week.md: the agents found on the PATH do not include %s: %q", shortName(n), onPath)
		}
	}
	words := map[int]string{5: "five", 6: "six", 7: "seven", 8: "eight", 9: "nine"}
	if want := words[len(names)] + " supported"; !strings.Contains(readDocFile(t, "docs/reference/status-and-limitations.md"), want) {
		t.Errorf("status-and-limitations.md does not say %q (the matrix has %d agents)", want, len(names))
	}
}

// F-0582 crit. 10: the generated matrix opens with the map link, says what
// its internal ids are, and ends with the pages to go to next.
func TestParityMatrixHasExits(t *testing.T) {
	m := ParityMatrix()
	for _, want := range []string{
		"[Documentation map](../README.md#where-to-start)",
		"](how-to/connect-agents.md)",
		"](reference/agent-integrations.md)",
		"which is not public",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("ParityMatrix() lacks %q", want)
		}
	}
}

// F-0638 crit. 7: the Copilot trust cell says cerne checks trustedFolders in
// the three places that warn.
func TestParityCopilotTrustCellChecksTrustedFolders(t *testing.T) {
	for _, r := range ParityRows() {
		if r.Capability != "Trust prerequisite" {
			continue
		}
		cell := r.For(ProviderCopilot)
		for _, want := range []string{"trustedFolders", "install", "harness", "agent shell"} {
			if !strings.Contains(cell, want) {
				t.Errorf("Copilot trust cell lacks %q: %s", want, cell)
			}
		}
		return
	}
	t.Fatal("no Trust prerequisite row")
}

// F-0634 crit. 10: the matrix has the end-of-turn incomplete-card reminder
// right after the Stop closeout, with a cell per provider.
func TestParityIncompleteCardRow(t *testing.T) {
	rows := ParityRows()
	at := -1
	for i, r := range rows {
		if r.Capability == "Incomplete card reminder (end of turn)" {
			at = i
		}
	}
	if at < 1 || rows[at-1].Capability != "Stop closeout" {
		t.Fatalf("the row must follow the Stop closeout row (found at %d)", at)
	}
	r := rows[at]
	for _, p := range []Provider{ProviderClaude, ProviderCursor, ProviderCodex, ProviderGemini, ProviderCopilot, ProviderDroid} {
		if r.For(p) == "" {
			t.Errorf("%s cell is empty", p)
		}
	}
	if !strings.Contains(r.Cursor, "followup_message") || !strings.Contains(r.Copilot, "decision") {
		t.Errorf("Cursor = %q, Copilot = %q: want followup_message and the decision block", r.Cursor, r.Copilot)
	}
}

// TestParityCopilotDocumentAuthor (F-0628 crit. 14): the Copilot document
// author is no longer degraded, says where the session and the model come
// from, and the install stops reporting CERNE_PROVIDER as skipped.
func TestParityCopilotDocumentAuthor(t *testing.T) {
	// F-0628 crit. 14
	var author ParityRow
	for _, r := range ParityRows() {
		if r.Capability == "Document author (CERNE_PROVIDER, F-0375)" {
			author = r
		}
	}
	if d, _ := author.Degraded(ProviderCopilot); d {
		t.Fatalf("Copilot document author still degraded: %q", author.Copilot)
	}
	for _, want := range []string{"COPILOT_AGENT_SESSION_ID", "events.jsonl"} {
		if !strings.Contains(author.Copilot, want) {
			t.Errorf("Copilot cell lacks %q: %s", want, author.Copilot)
		}
	}
	results, err := Install(t.TempDir(), ProviderCopilot)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Asset == "copilot: CERNE_PROVIDER" {
			t.Fatalf("Copilot install still reports %s as %s: %s", r.Asset, r.Status, r.Note)
		}
	}
}

// TestParityPluginRow (F-0626 crit. 12): the Plugin row names the plugin each
// agent gets, none is degraded, and the Copilot install reports two skipped lines (three
// before the wake line left them).
func TestParityPluginRow(t *testing.T) { // F-0626 crit. 12
	var row *ParityRow
	for i := range parityTable {
		if parityTable[i].Capability == "Plugin" {
			row = &parityTable[i]
		}
	}
	if row == nil {
		t.Fatal("no Plugin row in the parity matrix")
	}
	const none = "no plugin shipped"
	want := ParityRow{
		Capability: "Plugin",
		Claude:     ".claude-plugin/ (claude plugin install cerne@cerne)",
		Cursor:     none, Codex: none, Gemini: none, Droid: none,
		Copilot: "root plugin.json, Agent Plugins 1.0 (copilot plugin marketplace add henriquesakata/cerne + copilot plugin install cerne@cerne) — verified on Copilot CLI 1.0.128 (2026-12-16); not run on VS Code 1.151.0 or app 1.8.0",
	}
	if *row != want {
		t.Errorf("Plugin row = %+v, want %+v", *row, want)
	}
	for _, p := range []Provider{ProviderClaude, ProviderCursor, ProviderCodex, ProviderGemini, ProviderCopilot, ProviderDroid} {
		if deg, _ := row.Degraded(p); deg {
			t.Errorf("%s is marked degraded on the Plugin row", p)
		}
	}
	skipped := 0
	for _, r := range installCopilot(t.TempDir()) {
		if r.Status == StatusSkipped {
			skipped++
		}
	}
	if skipped != 2 { // F-0640 crit. 8: the wake line left skipped; F-0648 crit. 7: the end-of-turn reminders, verified live, report none
		t.Errorf("installCopilot reports %d skipped lines, want 2", skipped)
	}
}

// TestParityCloudAgentRow (F-0627 crit. 13): the Cloud agent environment row
// names the workflow the Copilot gets, no agent is degraded on it, and the
// Copilot MCP cell points at --cloud.
func TestParityCloudAgentRow(t *testing.T) { // F-0627 crit. 13
	var row, mcp *ParityRow
	for i := range parityTable {
		switch parityTable[i].Capability {
		case "Cloud agent environment":
			row = &parityTable[i]
		case "MCP server (cerne mcp)":
			mcp = &parityTable[i]
		}
	}
	if row == nil || mcp == nil {
		t.Fatal("rows missing from the parity matrix")
	}
	want := ParityRow{
		Capability: "Cloud agent environment",
		Claude:     NotApplicable, Cursor: NotApplicable, Codex: NotApplicable, Gemini: NotApplicable, Droid: NotApplicable,
		Copilot: ".github/workflows/copilot-setup-steps.yml from cerne hook install --cloud (Actions sessions only; the cloud sandbox runs no setup steps)",
	}
	if *row != want {
		t.Errorf("row = %+v, want %+v", *row, want)
	}
	for _, p := range []Provider{ProviderClaude, ProviderCursor, ProviderCodex, ProviderGemini, ProviderCopilot, ProviderDroid} {
		if deg, _ := row.Degraded(p); deg {
			t.Errorf("%s is marked degraded on the Cloud agent environment row", p)
		}
	}
	if !strings.Contains(mcp.Copilot, "--cloud") {
		t.Errorf("Copilot MCP cell does not cite --cloud: %q", mcp.Copilot)
	}
}

// F-0630 crit. 4: the matrix says Copilot's whole skill set goes to one
// folder, and the condition names the three folders Copilot reads (R-0231).
func TestParityCopilotGuideCell(t *testing.T) {
	var cell string
	for _, r := range ParityRows() {
		if r.Capability == "Authoring guide" {
			cell = r.For(ProviderCopilot)
		}
	}
	for _, want := range []string{
		"whole skill set",
		".claude/skills/cerne-authoring/ when Claude Code is connected",
		".github/skills/cerne-authoring/ when it is not",
		".github/instructions/cerne.instructions.md",
	} {
		if !strings.Contains(cell, want) {
			t.Errorf("Copilot guide cell lacks %q:\n%s", want, cell)
		}
	}
	for _, folder := range []string{".github/skills", ".claude/skills", ".agents/skills"} {
		if !strings.Contains(GuideCondition(ProviderCopilot), folder) {
			t.Errorf("GuideCondition(copilot) lacks %q", folder)
		}
	}
}

// TestParityStaticRulesCopilotReview: F-0639 crit. 7
func TestParityStaticRulesCopilotReview(t *testing.T) {
	for _, r := range ParityRows() {
		if r.Capability != "Static registration rules (floor)" {
			continue
		}
		if d, _ := r.Degraded(ProviderCopilot); d {
			t.Errorf("Copilot cell is degraded: %q", r.Copilot)
		}
		for _, w := range []string{`excludeAgent: "code-review"`, "code review", "cerne-review.instructions.md"} {
			if !strings.Contains(r.Copilot, w) {
				t.Errorf("Copilot cell lacks %q: %q", w, r.Copilot)
			}
		}
		return
	}
	t.Fatal("no static rules row")
}

// copilotCitation matches "Copilot CLI 1.0.128", "app (1.8.0, 2026-12-16)", "VS Code 1.151.0":
// a surface name, its version, and the date when one follows.
var copilotCitation = regexp.MustCompile(`(Copilot CLI|app|VS Code)\**\)? \(?(\d+\.\d+\.\d+)(?:\)?,? (\d{4}-\d{2}-\d{2}))?`)

// checkCopilotCitations returns what is wrong with the Copilot citations in
// text: a version (and date, when cited) that no current cell of that surface
// was proven on.
func checkCopilotCitations(name, text string, current map[string]map[string]CellAt) []string {
	surface := map[string]string{"Copilot CLI": "cli", "app": "app", "VS Code": "vscode"}
	var out []string
	for _, m := range copilotCitation.FindAllStringSubmatch(text, -1) {
		ok := false
		for _, c := range current[surface[m[1]]] {
			ok = ok || (c.Version == m[2] && (m[3] == "" || c.Date == m[3]))
		}
		if !ok {
			out = append(out, name+" cites "+m[0]+": no current "+surface[m[1]]+" cell was proven then")
		}
	}
	return out
}

// TestCopilotDocsMatchProbes (F-0631 crit. 9, 10, 11; F-0654 crit. 3): a Copilot version or date the docs, the
// parity cells and the FAQ cite is the version and date of the run of some current cell of that surface.
func TestCopilotDocsMatchProbes(t *testing.T) {
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatal(err)
	}
	current := currentCells(ps)
	texts := map[string]string{"ParityRows": ""}
	for _, r := range ParityRows() {
		texts["ParityRows"] += r.Copilot + "\n"
	}
	for _, f := range []string{"docs/reference/agent-integrations.md", "docs/reference/what-you-need.md", "internal/guide/faq.md"} {
		raw, err := os.ReadFile("../../" + f)
		if err != nil {
			t.Fatal(err)
		}
		texts[f] = string(raw)
	}
	for name, text := range texts {
		for _, msg := range checkCopilotCitations(name, text, current) {
			t.Error(msg)
		}
	}
}

// F-0654 crit. 3: the check accepts the run of any current cell and refuses an invented one.
func TestCheckCopilotCitations(t *testing.T) {
	full := ProbeRun{Surface: "cli", SurfaceVersion: "1.0.128+win", Date: "2026-12-16", Cells: map[string]ProbeCell{"A": {State: "verified"}, "B": {State: "verified"}}}
	part := ProbeRun{Surface: "cli", SurfaceVersion: "1.0.127", Date: "2026-12-18", Partial: true, Cells: map[string]ProbeCell{"B": {State: "verified"}}}
	old := ProbeRun{Surface: "cli", SurfaceVersion: "1.0.126", Date: "2026-12-10", Cells: map[string]ProbeCell{"A": {State: "verified"}, "B": {State: "verified"}}}
	cur := currentCells([]ProbeRun{old, full, part})
	for _, ok := range []string{"on Copilot CLI 1.0.127, 2026-12-18", "Copilot CLI 1.0.128, 2026-12-16", "Copilot CLI 1.0.128"} {
		if got := checkCopilotCitations("t", ok, cur); len(got) != 0 {
			t.Errorf("%q refused: %v", ok, got)
		}
	}
	for _, bad := range []string{"Copilot CLI 1.0.99, 2026-12-18", "Copilot CLI 1.0.127, 2026-12-16", "Copilot CLI 1.0.9", "Copilot CLI 1.0.126, 2026-12-10", "Copilot CLI 1.0.126"} {
		if got := checkCopilotCitations("t", bad, cur); len(got) != 1 {
			t.Errorf("%q accepted", bad)
		}
	}
}

// F-0648 crit. 7: the three end-of-turn reminders have a row each, after the
// incomplete-card one; Copilot delivers them by the agentStop block and says
// where the turn is read from.
func TestParityEndOfTurnReminderRows(t *testing.T) {
	rows := ParityRows()
	at := slices.IndexFunc(rows, func(r ParityRow) bool { return r.Capability == "Incomplete card reminder (end of turn)" })
	if at < 0 {
		t.Fatal("no Incomplete card reminder row")
	}
	for i, name := range []string{"Work reminder (end of turn)", "Research reminder (end of turn)", "Findings reminder (end of turn)"} {
		r := rows[at+1+i]
		if r.Capability != name {
			t.Fatalf("row %d after the incomplete-card one = %q, want %q", i+1, r.Capability, name)
		}
		for _, p := range []Provider{ProviderClaude, ProviderCursor, ProviderCodex, ProviderGemini, ProviderCopilot, ProviderDroid} {
			if r.For(p) == "" {
				t.Errorf("%s: %s cell is empty", name, p)
			}
		}
		// F-0707 crit. 8: Codex delivers the three, probed without a model.
		if d, _ := r.Degraded(ProviderCodex); d || !strings.Contains(r.Codex, "rollout") || !strings.Contains(r.Codex, "codex-cli 0.169.0 exec and app-server; the TUI is not driven") {
			t.Errorf("%s Codex = %q: want it delivered, read from the rollout, probed on exec and app-server", name, r.Codex)
		}
		probes, err := CodexProbes()
		if err != nil {
			t.Fatal(err)
		}
		for surface, want := range map[string]string{"exec": "verified", "app-server": "verified", "cli": "not_run"} {
			if st := currentCells(probes)[surface][name].Cell.State; st != want {
				t.Errorf("%s on %s = %s, want %s", name, surface, st, want)
			}
		}
		if !strings.Contains(r.Copilot, "agentStop") || !strings.Contains(r.Copilot, "events.jsonl") {
			t.Errorf("%s Copilot = %q: want the agentStop block and events.jsonl", name, r.Copilot)
		}
		// F-0648 crit. 7: the live round verified the three on the CLI and the app.
		if d, _ := r.Degraded(ProviderCopilot); d || !strings.Contains(r.Copilot, "verified live on Copilot CLI 1.0.127, 2026-12-18 and app 1.8.0") {
			t.Errorf("%s Copilot = %q: want it not degraded, verified live with versions and date", name, r.Copilot)
		}
	}
}

// F-0707 crit. 10: the wiring of the other harnesses is unchanged.
// F-0648 crit. 9: the end-of-turn wiring of the other harnesses is what the
// parity cells say: Codex and Droid run `cerne hook stop-check` (default
// format) on Stop, Gemini wires no end-of-turn hook, Cursor's stop is its own.
func TestEndOfTurnWiringOfTheOtherHarnessesUnchanged(t *testing.T) {
	for _, c := range []struct {
		p    Provider
		file string
		want bool
	}{
		{ProviderCodex, ".codex/hooks.json", true},
		{ProviderDroid, ".factory/settings.json", true},
		{ProviderGemini, ".gemini/settings.json", false},
	} {
		dir := t.TempDir()
		if _, err := Install(dir, c.p); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, c.file))
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(raw), "hook stop-check"); got != c.want {
			t.Errorf("%s: stop-check wired = %v, want %v\n%s", c.p, got, c.want, raw)
		}
	}
}

// F-0654 crit. 5: a cell proven in a run other than the surface's own shows
// that run's version and date; the header stays the full run's.
func TestCopilotBySurfaceShowsTheCellRun(t *testing.T) {
	full := ProbeRun{Surface: "cli", SurfaceVersion: "1.0.128+win", Date: "2026-12-16", Cells: map[string]ProbeCell{"Work reminder (end of turn)": {State: "not_run"}, "Findings reminder (end of turn)": {State: "degraded"}}}
	part := ProbeRun{Surface: "cli", SurfaceVersion: "1.0.127", Date: "2026-12-18", Partial: true, Cells: map[string]ProbeCell{"Work reminder (end of turn)": {State: "verified"}}}
	got := renderBySurface(ProviderCopilot, "Copilot", copilotIntro, []ProbeRun{full, part})
	for _, want := range []string{"| cli 1.0.128 (2026-12-16) |", "| verified (1.0.127, 2026-12-18) |", "| degraded |"} {
		if !strings.Contains(got, want) {
			t.Errorf("table lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "degraded (") {
		t.Errorf("a cell of the surface's own run carries a version:\n%s", got)
	}
}

// F-0654 crit. 4: the three end-of-turn reminders on the CLI come from the
// partial 1.0.127 run of 2026-12-18; the surface's own run stays 1.0.128.
func TestEndOfTurnRemindersComeFromThePartialRun(t *testing.T) {
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatal(err)
	}
	if got := LatestBySurface(ps)["cli"]; got.SurfaceVersion != "1.0.128" || got.Partial {
		t.Errorf("cli surface run = %s partial=%v, want the full 1.0.128 run", got.SurfaceVersion, got.Partial)
	}
	for _, k := range []string{"Work reminder (end of turn)", "Research reminder (end of turn)", "Findings reminder (end of turn)"} {
		c := currentCells(ps)["cli"][k]
		if c.Version != "1.0.127" || c.Date != "2026-12-18" || c.Cell.State != "verified" || !strings.Contains(c.Cell.Evidence, "effects-f0648.json#"+k) {
			t.Errorf("%s = %+v, want verified by the partial 1.0.127 run", k, c)
		}
	}
}

// F-0654 crit. 4: the app cells of the F-0648 round come from a partial run of
// 2026-12-18; the surface's own run stays the full one of 2026-12-16.
func TestAppCellsOfTheF0648RoundComeFromThePartialRun(t *testing.T) {
	ps, err := CopilotProbes()
	if err != nil {
		t.Fatal(err)
	}
	if got := LatestBySurface(ps)["app"]; got.Partial || got.Date != "2026-12-16" {
		t.Errorf("app surface run = %s %s partial=%v, want the full run of 2026-12-16", got.SurfaceVersion, got.Date, got.Partial)
	}
	for _, k := range []string{"Stop closeout", "Work reminder (end of turn)", "Research reminder (end of turn)", "Findings reminder (end of turn)"} {
		c := currentCells(ps)["app"][k]
		if c.Version != "1.8.0" || c.Date != "2026-12-18" || c.Cell.State != "verified" || !strings.Contains(c.Cell.Evidence, "effects-f0648.json#"+k) {
			t.Errorf("%s = %+v, want verified by the partial app run of 2026-12-18", k, c)
		}
	}
}

// F-0659 crit. 4: the rendered matrix carries the measured Codex state per
// surface, with each run's version and date, and says no model was called.
func TestParityMatrixShowsCodexBySurface(t *testing.T) {
	ps, err := CodexProbes()
	if err != nil {
		t.Fatal(err)
	}
	m := ParityMatrix()
	if !strings.Contains(m, "## Codex by surface") {
		t.Fatal("matrix lacks the Codex by surface section")
	}
	latest := LatestBySurface(ps)
	for _, s := range []string{"cli", "exec", "app-server"} {
		p, ok := latest[s]
		if !ok {
			t.Errorf("no current Codex run for %s", s)
			continue
		}
		if !strings.Contains(m, s+" "+p.SurfaceVersion+" ("+p.Date+")") {
			t.Errorf("section lacks the %s run header", s)
		}
	}
	for _, want := range []string{"scripted local endpoint", "no model", "TUI is not driven"} {
		if !strings.Contains(m, want) {
			t.Errorf("the Codex section does not say %q", want)
		}
	}
}

// F-0659 crit. 4: the integration reference and the FAQ cite the version and
// date of a current Codex run and point at the evidence folder; the Codex row
// no longer says "Early testing".
func TestCodexDocsMatchProbes(t *testing.T) {
	ps, err := CodexProbes()
	if err != nil {
		t.Fatal(err)
	}
	run := LatestBySurface(ps)["exec"]
	if run.SurfaceVersion == "" {
		t.Fatal("no current Codex exec run")
	}
	for _, f := range []string{"docs/reference/agent-integrations.md", "internal/guide/faq.md"} {
		raw, err := os.ReadFile("../../" + f)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		for _, want := range []string{run.SurfaceVersion, run.Date, "internal/cli/testdata/codex/", "copilotprobe codex"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not cite %q", f, want)
			}
		}
		if f == "docs/reference/agent-integrations.md" {
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(line, "| **Codex CLI**") && strings.Contains(line, "Early testing") {
					t.Errorf("the Codex row still says Early testing: %s", line)
				}
			}
		}
	}
}

// reviewedDelivered are the negatively worded cells that were reviewed as no
// miss; an entry ending in a space is a prefix.
var reviewedDelivered = []string{
	"none", // trust prerequisite: there is none
	"none documented: Droid reads its hooks from .factory/ (R-0184)", // nothing to run twice
	"no declaration — ", // the model reaches cerne by another path
}

// negation matches a lower-cased cell that opens, after spaces or brackets, with
// a negative word.
var negation = regexp.MustCompile(`^[\s(\[]*(no|not|none|never|without|unavailable|unsupported|degraded|n/?a|cannot|can't|skipped|deferred|missing|pending|absent)([\s_:;,.)\]/-]|$)`)

// unclassifiedMiss reports a cell of a supported capability that is worded as a
// miss and was not reviewed.
func unclassifiedMiss(cell string) bool {
	low := strings.ToLower(strings.TrimSpace(cell))
	if cell == NotApplicable || !negation.MatchString(low) && !strings.Contains(low, "not delivered") {
		return false
	}
	return !slices.ContainsFunc(reviewedDelivered, func(d string) bool {
		return cell == d || strings.HasSuffix(d, " ") && strings.HasPrefix(cell, d)
	})
}

// TestParityUnclassifiedMissWordings: the wordings the check catches. B-0151
func TestParityUnclassifiedMissWordings(t *testing.T) {
	for _, cell := range []string{
		"N/A", "NA", "Not delivered: x", "not_delivered: x", "cannot: x", "can't x", "skipped: x",
		"deferred: x", "missing: x", "pending validation", " not delivered: x", "(not delivered) x",
		"[skipped] x", "absent: x", "the reminder is not delivered",
	} {
		if !unclassifiedMiss(cell) {
			t.Errorf("%q passes as supported", cell)
		}
	}
	for _, cell := range []string{"native AGENTS.md chain", "after the tool: PostToolUse", NotApplicable, "none", "no declaration — read from the transcript"} {
		if unclassifiedMiss(cell) {
			t.Errorf("%q is taken for a miss", cell)
		}
	}
}

// TestParityUnsupportedClassifiesEveryNegation: a supported cell that opens with
// one of the words of the negation pattern, or says "not delivered" anywhere
// (in any case), has to be listed in reviewedDelivered. A miss worded otherwise is
// not caught. B-0151
func TestParityUnsupportedClassifiesEveryNegation(t *testing.T) {
	for _, r := range ParityRows() {
		for _, p := range append([]Provider{ProviderClaude}, AgentProviders()...) {
			missed, reason := r.Unsupported(p)
			switch {
			case missed && reason == "":
				t.Errorf("%s: %q is unsupported without a reason", p, r.Capability)
			case !missed && unclassifiedMiss(r.For(p)):
				t.Errorf("%s: %q = %q reads as a miss and is not classified", p, r.Capability, r.For(p))
			}
		}
	}
}
