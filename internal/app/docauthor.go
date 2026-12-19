package app

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// DocAuthor is who wrote a feature document (F-0375): the provider and model,
// and the source of the value — transcript, declared, llm-config, human or
// unknown. Model is empty for a human and for unknown; it rides on the
// feature.doc_edited payload, never in the document body.
type DocAuthor struct {
	Provider string
	Model    string
	Effort   string // F-0670: the reasoning effort, read from a Claude Code transcript only
	Source   string
}

// transcriptProvider is the provider of a model read from a Claude Code
// transcript: Claude Code speaks to Anthropic's API.
const transcriptProvider = "anthropic"

// HumanAuthor is a human writing a document (the UI editor, a CLI without an
// agent CERNE_ACTOR): no provider, no model.
func HumanAuthor() DocAuthor { return DocAuthor{Source: "human"} }

// LLMAuthor is the [llm] config c of a call cerne itself made (a draft, the
// Backlog chat). claude-cli is never passed --model, so it names no model.
func LLMAuthor(c project.LLMConfig) DocAuthor { return LLMAuthorAnswered(c, "") }

// LLMAuthorAnswered is LLMAuthor for a call whose CLI reported the model that
// really ran (copilot-cli under "auto" picks its own): that model replaces the
// configured one, which is what documents then credit.
func LLMAuthorAnswered(c project.LLMConfig, answered string) DocAuthor {
	if llm.ResolveMode(c.Mode) == llm.ModeClaudeCLI {
		return DocAuthor{Provider: llm.ModeClaudeCLI, Source: "llm-config"}
	}
	// The other subscription CLIs answer as themselves (F-0440), with the model
	// the call named unless a byo-key provider's model sits in the config.
	if mode := llm.ResolveMode(c.Mode); mode == llm.ModeCodexCLI || mode == llm.ModeGeminiCLI || mode == llm.ModeCursorCLI || mode == llm.ModeCopilotCLI {
		if c.Provider != "" {
			c.Model = ""
		}
		if mode == llm.ModeCopilotCLI && answered != "" {
			c.Model = answered
		}
		return DocAuthor{Provider: mode, Model: c.Model, Source: "llm-config"}
	}
	c = c.WithDefaults()
	return DocAuthor{Provider: c.Provider, Model: c.Model, Source: "llm-config"}
}

// docAuthor resolves who is writing from this process's environment, in the
// order of F-0375's criteria: a chat tool call (CERNE_ORIGIN=chat) is the
// project's [llm] with the call's CERNE_MODEL; no agent CERNE_ACTOR is a
// human; the Claude Code session (ClaudeSession, F-0588) with a readable
// transcript gives its model (ambiguous: unknown); in a Cursor agent shell,
// the one model its hooks recorded (F-0513), then the declaration, then
// cursor with no model; in a Copilot agent shell, the model its session's
// events.jsonl gives the writer (F-0628), then the declaration, then copilot
// with no model; elsewhere CERNE_PROVIDER/CERNE_MODEL as declared;
// else unknown — never inferred.
func docAuthor(projDir string) DocAuthor {
	unknown := DocAuthor{Source: "unknown"}
	if os.Getenv("CERNE_ORIGIN") == "chat" {
		cfg, _, err := project.LoadConfig(projDir)
		if err != nil {
			return unknown
		}
		cfg.LLM = llm.ForProvider(cfg.LLM, strings.TrimSpace(os.Getenv("CERNE_PROVIDER"))) // F-0440
		// The call's model replaces the config's, as chatAuthor does; LLMAuthor
		// still drops it for claude-cli, which is never passed --model.
		if m := strings.TrimSpace(os.Getenv("CERNE_MODEL")); m != "" {
			cfg.LLM.Model = m
		}
		return LLMAuthor(cfg.LLM)
	}
	if !isAgentActor(EventActor()) {
		return HumanAuthor()
	}
	if n := MissingSessionNotice(); n != "" && SessionNotice != nil { // F-0588
		SessionNotice(n)
	}
	if sess := ClaudeSession(); sess != "" { // F-0588: CLAUDE_CODE_SESSION_ID when the hook exported nothing
		if model, effort, found := cost.AuthorModel(CostRoots(), sess, os.Args[min(1, len(os.Args)):]); found {
			if model == "" {
				return unknown
			}
			return DocAuthor{Provider: transcriptProvider, Model: model, Effort: effort, Source: "transcript"}
		}
	}
	p, m := strings.TrimSpace(os.Getenv("CERNE_PROVIDER")), strings.TrimSpace(os.Getenv("CERNE_MODEL"))
	declared := p != "" || m != ""
	if cursorShell() {
		// The writing session's model (its pending command, criterion 6) or the
		// hooks' unambiguous model beats a declaration, as the transcript
		// does (F-0513, the owner's call of 2026-11-26); without one, the
		// declaration; without both, cursor with no model.
		a := DocAuthor{Provider: "cursor", Source: "hook"}
		if cfg, _, err := project.LoadConfig(projDir); err == nil {
			if cacheDir, err := project.CacheDir(cfg.ProjectID); err == nil {
				a = cursorAuthor(cacheDir, os.Args[min(1, len(os.Args)):])
			}
		}
		if a.Model == "" && declared {
			return DocAuthor{Provider: p, Model: m, Source: "declared"}
		}
		return a
	}
	if copilotShell() {
		// As on Cursor: what the session recorded beats a declaration, which
		// beats the provider alone. Pending calls in two models give "" (the
		// declaration then speaks): never a guess.
		if model, _ := cost.CopilotAuthorModel(cost.CopilotRoots(), copilotPlace(), os.Args[min(1, len(os.Args)):]); cleanModel(model) != "" {
			return DocAuthor{Provider: "copilot", Model: cleanModel(model), Source: "transcript"}
		}
		if declared {
			return DocAuthor{Provider: p, Model: m, Source: "declared"}
		}
		return DocAuthor{Provider: "copilot", Source: "env"}
	}
	if declared {
		return DocAuthor{Provider: p, Model: m, Source: "declared"}
	}
	return unknown
}

// cursorShell reports a Cursor agent shell with no Claude Code session in it
// (F-0513): the writer is a Cursor session its hooks recorded.
func cursorShell() bool {
	return os.Getenv("CURSOR_AGENT") == "1" && ClaudeSession() == ""
}

// payload is the author's part of a write event (F-0621): provider, model and
// source, plus session — the agent session that wrote (CurrentSession), left
// out for a human and for the chat, which name none. It rides on the event,
// never in a document body.
func (a DocAuthor) payload() map[string]string {
	p := map[string]string{"provider": a.Provider, "model": a.Model, "source": a.Source}
	if a.Effort != "" {
		p["effort"] = a.Effort
	}
	if s := CurrentSession(); s != "" && a.Source != "human" && os.Getenv("CERNE_ORIGIN") != "chat" {
		p["session"] = s
	}
	return p
}

// withAuthor is a write event's payload p plus the author's fields (F-0621).
// The zero DocAuthor (no author resolved) adds nothing.
func withAuthor(p map[string]string, a DocAuthor) map[string]string {
	if a != (DocAuthor{}) {
		maps.Copy(p, a.payload())
	}
	return p
}

var writerKinds = map[string]bool{"N": true, "RB": true, "D": true, "Q": true}

// kindHasWriter reports an id of a kind whose writes record their author
// (F-0621, F-0670): note, runbook, decision, research.
func kindHasWriter(id string) bool {
	prefix, _, _ := strings.Cut(id, "-")
	return writerKinds[prefix]
}

// docEdited is the feature.doc_edited event of a write of doc by a: the
// document, the feature's state at write time, the author, plus extra (an
// amend's reason and rev).
func (a DocAuthor) docEdited(id, doc string, state domain.FeatureState, extra map[string]string) domain.Event {
	p := a.payload()
	p["doc"], p["state"] = doc, string(state)
	maps.Copy(p, extra)
	return domain.NewEvent(id, "feature.doc_edited", p, EventActor())
}

// recordDocEdited appends the feature.doc_edited event of a write of doc by a
// and, for an agent session's write, marks the session as the doc's writer on
// this machine (F-0486: the agent that wrote the spec is often not the one
// that wrote the plan or the result). The mark is local and best-effort: a
// write never fails on it.
func (a DocAuthor) recordDocEdited(repoDir, id, doc string, state domain.FeatureState, extra map[string]string) error {
	if err := store.AppendEvent(repoDir, a.docEdited(id, doc, state, extra)); err != nil {
		return err
	}
	if a.Source == "human" || os.Getenv("CERNE_ORIGIN") == "chat" {
		return nil
	}
	cacheDir, sess, agent, harness := filepath.Dir(repoDir), ClaudeSession(), "", cost.CurrentHarness()
	if cursorShell() { // F-0513: the shell names no session; its pending command, or the sole one in play, does
		sess, harness = cursorWriterSession(cacheDir, os.Args[min(1, len(os.Args)):]), "cursor"
	}
	if copilotShell() { // F-0628: the session folder, and a subagent's agentId
		p := copilotPlace()
		sess, agent = p.Folder, p.Agent
	}
	if safeSessionID(sess) == nil {
		_ = RecordMark(cacheDir, sess, agent, harness, id, doc)
	}
	return nil
}

// planSpecDigest is what a write of feature id's doc adds to its
// feature.doc_edited payload (F-0377): for a plan (body) with real content,
// spec_digest — lint.SpecDigest of the spec it was written against: spec when
// the same write carries one, else the backend's. No spec, no field; nil for
// any other doc or a stub plan.
func planSpecDigest(repoDir, id, doc string, body, spec []byte) map[string]string {
	if doc != "plan" || !doccheck.HasRealContent(body) {
		return nil
	}
	if spec == nil {
		var err error
		if spec, err = os.ReadFile(FeatureDocPath(repoDir, id, "spec.md")); err != nil {
			return nil
		}
	}
	return map[string]string{"spec_digest": lint.SpecDigest(spec)}
}

// RecordDocWrite appends the feature.doc_edited event of a write of feature
// id's doc (spec|plan|result) by a, inside the caller's critical section: the
// record of a write that does not go through SaveFeatureDoc (a draft).
func RecordDocWrite(repoDir, id, doc string, a DocAuthor) error {
	f, err := store.LoadFeature(repoDir, id)
	if err != nil {
		return err
	}
	body, _ := os.ReadFile(FeatureDocPath(repoDir, id, featureDocFilenames[doc]))
	return a.recordDocEdited(repoDir, id, doc, f.State, planSpecDigest(repoDir, id, doc, body, nil))
}

// pushedFeatureDoc maps a pushed path to its feature and lifecycle document
// (spec|plan|result); ok is false for any other path.
func pushedFeatureDoc(ch FileChange) (id, doc string, ok bool) {
	rest, isFeature := strings.CutPrefix(ch.Path, "content/features/")
	id, file, _ := strings.Cut(rest, "/")
	doc = strings.TrimSuffix(file, ".md")
	return id, doc, isFeature && !ch.Deleted && featureDocFilenames[doc] == file
}

// pushedWriterDoc maps a pushed path to the note, runbook or decision whose
// body it carries (F-0621): the id and the event type of its edit.
func pushedWriterDoc(ch FileChange) (id, evType string, ok bool) {
	if ch.Deleted {
		return "", "", false
	}
	for dir, kind := range map[string]string{"notes": "note", "runbooks": "runbook", "decisions": "decision"} {
		if f, found := strings.CutPrefix(ch.Path, "content/"+dir+"/"); found && !strings.Contains(f, "/") && strings.HasSuffix(f, ".md") {
			id = strings.TrimSuffix(f, ".md")
			return id, kind + ".edited", kindHasWriter(id)
		}
	}
	return "", "", false
}

// PushAuthor is who writes a push's feature documents, resolved before the
// push takes the backend lock — the transcript read stays outside it. The
// zero DocAuthor when changes hold no feature lifecycle document: nothing
// to record, nothing read.
func PushAuthor(projDir string, changes []FileChange) DocAuthor {
	for _, ch := range changes {
		_, _, isFeature := pushedFeatureDoc(ch)
		if _, _, isWriter := pushedWriterDoc(ch); isFeature || isWriter {
			return docAuthor(projDir)
		}
	}
	return DocAuthor{}
}

// RecordPushedDocs (F-0621: also <kind>.edited for a note, runbook or decision) appends, inside the push's critical section (the mutate of
// ReconcileCommitPushMutate), one feature.doc_edited per feature lifecycle
// document among changes, by by (PushAuthor) — with no rev, so it never reads
// as an amend. A zero by records nothing; so does a document equal to the
// tree the mutate runs on, or of a feature the backend does not have.
func RecordPushedDocs(repoDir string, changes []FileChange, by DocAuthor) error {
	if by == (DocAuthor{}) {
		return nil
	}
	for _, ch := range changes {
		if id, evType, ok := pushedWriterDoc(ch); ok { // F-0621: only an existing document is an edit
			if cur, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(ch.Path))); err == nil && !bytes.Equal(cur, ch.Content) {
				if err := store.AppendEvent(repoDir, domain.NewEvent(id, evType, withAuthor(map[string]string{}, by), EventActor())); err != nil {
					return err
				}
			}
			continue
		}
		id, doc, ok := pushedFeatureDoc(ch)
		if !ok {
			continue
		}
		if cur, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(ch.Path))); err == nil && bytes.Equal(cur, ch.Content) {
			continue
		}
		f, err := store.LoadFeature(repoDir, id)
		if err != nil {
			continue
		}
		if err := by.recordDocEdited(repoDir, id, doc, f.State, planSpecDigest(repoDir, id, doc, ch.Content, pushedSpec(changes, id))); err != nil {
			return err
		}
	}
	return nil
}

// pushedSpec is the spec of feature id among a push's changes, nil when the
// push does not carry it.
func pushedSpec(changes []FileChange, id string) []byte {
	for _, ch := range changes {
		if fid, doc, ok := pushedFeatureDoc(ch); ok && fid == id && doc == "spec" {
			return ch.Content
		}
	}
	return nil
}

// DocWrite is one recorded write of a feature document (F-0375).
type DocWrite struct {
	Doc      string    `json:"doc,omitempty"` // empty for a note, runbook or decision: it has one body
	Provider string    `json:"provider"`
	Model    string    `json:"model"`
	Effort   string    `json:"effort,omitempty"` // F-0670
	Source   string    `json:"source"`
	Session  string    `json:"session,omitempty"` // F-0621: the agent session; none for a human or the chat
	At       time.Time `json:"at"`
}

// Who is how a write names its writer: provider/model (effort level), the provider alone,
// or the source (human, unknown) when neither is known.
func (w DocWrite) Who() string {
	model := w.Model
	if model != "" && w.Effort != "" { // F-0670
		model += " (effort " + w.Effort + ")"
	}
	switch {
	case w.Model != "" && w.Provider != "":
		return w.Provider + "/" + model
	case w.Model != "":
		return model
	case w.Provider != "":
		return w.Provider
	}
	return w.Source
}

// DocWrites lists the recorded writes of feature id's documents, oldest
// first, at in UTC (every surface prints the same date): its
// feature.doc_edited events that carry a source. One from before F-0375
// carries none and is left out — no writer is invented for it.
func DocWrites(repoDir, id string) ([]DocWrite, error) {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	var out []DocWrite
	for _, ev := range evs {
		if p := ev.Payload; ev.EntityID == id && ev.Type == "feature.doc_edited" && p["source"] != "" {
			out = append(out, DocWrite{p["doc"], p["provider"], p["model"], p["effort"], p["source"], p["session"], ev.At.UTC()})
		}
	}
	slices.SortStableFunc(out, func(a, b DocWrite) int { return a.At.Compare(b.At) })
	return out, nil
}

// EntityWrites lists the recorded writes of a note, runbook or decision
// (F-0621), oldest first, at in UTC: its created, edited and errata.added
// events that carry a source. An entity from before the stamp has none, and no
// writer is invented for it.
func EntityWrites(repoDir, id string) ([]DocWrite, error) {
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		return nil, err
	}
	out := []DocWrite{}
	for _, ev := range evs {
		p := ev.Payload
		if ev.EntityID != id || p["source"] == "" {
			continue
		}
		if t := ev.Type; strings.HasSuffix(t, ".created") || strings.HasSuffix(t, ".edited") || strings.HasSuffix(t, ".content_edited") || t == "errata.added" {
			out = append(out, DocWrite{"", p["provider"], p["model"], p["effort"], p["source"], p["session"], ev.At.UTC()})
		}
	}
	slices.SortStableFunc(out, func(a, b DocWrite) int { return a.At.Compare(b.At) })
	return out, nil
}
