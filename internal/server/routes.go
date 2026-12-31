package server

import (
	"context"
	"net/http"
	"slices"

	"github.com/henriquesakata/cerne/internal/app"
)

// This file is the single source of truth for the cerne data API routes. The
// three servers — single-project (newMux, used by tests), local multi-project
// (NewUIMulti, `cerne ui`) and remote (NewMultiProject, `cerne serve`) — all
// register the same handlers; only the path prefix and how a request resolves
// to a project differ. Each server injects its own projectBinder and calls
// mountDataRoutes, so adding a route means one entry in dataRoutes().

// scopedHandler is a data-API handler already bound to a resolved project's
// backend locations and id. Every handler in dataRoutes() has this shape.
type scopedHandler func(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string)

// projectBinder turns a scopedHandler into an http.HandlerFunc by resolving the
// project for the request: fixed for the single-project server, by {pid} (from
// a registry, or the cache) for the multi-project and remote servers.
type projectBinder func(scopedHandler) http.HandlerFunc

// dataRoute is one entry in the API table. remote marks the routes the remote
// `cerne serve` exposes — a deliberate subset (case 0022); the local ui and the
// single-project mux expose every route.
type dataRoute struct {
	method  string
	pattern string // suffix after "/api" and the per-server prefix
	remote  bool
	handler scopedHandler
}

// dataRoutes returns the full data API. The remote flag started as the exact
// set `cerne serve` exposed before this table existed; a route joins it when a
// host actually consumes it, one feature at a time (F-0281 added the write
// routes the Studio host calls: chat, chat/register, chat/note, transition).
func dataRoutes() []dataRoute {
	return append([]dataRoute{
		{"GET", "/state", true, func(w http.ResponseWriter, _ *http.Request, repoDir, projDir, _ string) {
			handleState(w, repoDir, projDir)
		}},
		{"GET", "/savings", true, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleSavings(w, repoDir)
		}},
		{"GET", "/stats", true, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleFlowStats(w, repoDir)
		}},
		{"GET", "/process-perf", false, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleProcessPerf(w, repoDir)
		}},
		// The dashboard summary (F-0708): it carries cost, so local like /costs.
		{"GET", "/dashboard", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleDashboard(w, r, repoDir, projDir)
		}},
		// Costs (F-0391): read-only and local, like the process panel it extends.
		{"GET", "/costs", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleCosts(w, r, repoDir)
		}},
		{"GET", "/costs/work", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleWorkCosts(w, r, repoDir)
		}},
		// Experiences (F-0697): what happened in each delivered card, read from the index.
		{"GET", "/experiences", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, projectID string) {
			handleExperiences(w, r, repoDir, projectID)
		}},
		{"GET", "/experiences/{id}", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleExperience(w, repoDir, r.PathValue("id"))
		}},
		{"GET", "/costs/{id}", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleCostDetail(w, repoDir, r.PathValue("id"))
		}},
		{"GET", "/work", true, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleWork(w, repoDir)
		}},
		// Handoffs (F-0386): read-only, same read mode as /work.
		{"GET", "/handoffs", true, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleHandoffs(w, repoDir)
		}},
		{"GET", "/handoffs/{id}", true, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleHandoffDetail(w, repoDir, r.PathValue("id"))
		}},
		{"GET", "/version", true, func(w http.ResponseWriter, _ *http.Request, _, _, _ string) {
			handleVersion(w)
		}},
		// Harness inventory (F-0251): local-only — it reads the host's
		// ~/.claude layer, which a remote `cerne serve` must never expose.
		{"GET", "/harness", false, func(w http.ResponseWriter, _ *http.Request, repoDir, projDir, _ string) {
			handleHarness(w, repoDir, projDir)
		}},
		{"GET", "/features/{id}", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleFeatureDetail(w, repoDir, projDir, r.PathValue("id"))
		}},
		// F-0486: the card's agent sessions — ids, folders, resume commands:
		// this machine's, so never remote.
		{"GET", "/features/{id}/agents", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, projectID string) {
			handleFeatureAgents(w, repoDir, projectID, r.PathValue("id"))
		}},
		{"POST", "/features", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleCreateFeature(w, r, repoDir, projDir)
		}},
		{"POST", "/features/{id}/transition", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleTransition(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/features/{id}/diagram", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleGenerateDiagram(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/features/{id}/roast", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRoast(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"PUT", "/features/{id}/docs/{doc}", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleFeatureDocPut(w, r, repoDir, projDir, r.PathValue("id"), r.PathValue("doc"))
		}},
		// The vault editor's writes (F-0464): local-only, like the feature docs.
		{"PUT", "/decisions/{id}/content", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleEntityContentPut(w, r, repoDir, projDir, "decision", r.PathValue("id"))
		}},
		{"PUT", "/notes/{id}/content", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleEntityContentPut(w, r, repoDir, projDir, "note", r.PathValue("id"))
		}},
		{"PUT", "/runbooks/{id}/content", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleEntityContentPut(w, r, repoDir, projDir, "runbook", r.PathValue("id"))
		}},
		// The dream proposals (F-0618): local ui only; the screen is a person's act.
		{"GET", "/dream/proposals", false, func(w http.ResponseWriter, _ *http.Request, repoDir, projDir, _ string) {
			handleDreamList(w, repoDir, projDir)
		}},
		{"GET", "/dream/decided", false, handleDreamDecided},
		{"GET", "/dream/due", false, handleDreamDue},
		{"POST", "/dream/proposals/{n}/accept", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleDreamAccept(w, r, repoDir, projDir, r.PathValue("n"))
		}},
		{"POST", "/dream/proposals/{n}/reject", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleDreamReject(w, r, repoDir, projDir, r.PathValue("n"))
		}},
		// The person's answers to a lint finding (F-0726): each the operation the
		// CLI runs. Local ui only.
		{"POST", "/notes/{id}/retire", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRetire(w, r, func(reason string) (any, error) {
				return app.TransitionNote(repoDir, projDir, r.PathValue("id"), "", reason)
			})
		}},
		{"POST", "/decisions/{id}/retire", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRetire(w, r, func(reason string) (any, error) {
				return app.RetireDecision(repoDir, projDir, r.PathValue("id"), reason)
			})
		}},
		{"POST", "/references/{id}/retire", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRetire(w, r, func(reason string) (any, error) {
				return app.RetireReference(repoDir, projDir, r.PathValue("id"), reason)
			})
		}},
		{"POST", "/pendings/{id}/resolve", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			p, err := app.ResolvePending(repoDir, projDir, r.PathValue("id"))
			writeAnswer(w, p, err)
		}},
		{"POST", "/pendings/{id}/drop", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRetire(w, r, func(reason string) (any, error) {
				return app.DropPending(repoDir, projDir, r.PathValue("id"), reason)
			})
		}},
		{"POST", "/lint/ack", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleLintAck(w, r, repoDir, projDir)
		}},
		{"POST", "/lint/defer", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleLintDefer(w, r, repoDir)
		}},
		{"POST", "/notes/merge", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleNoteMerge(w, r, repoDir, projDir)
		}},
		// The review stamp (F-0578): the same keep as the CLI, local ui only.
		{"POST", "/notes/{id}/keep", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleKeep(w, repoDir, projDir, "note", r.PathValue("id"))
		}},
		{"POST", "/runbooks/{id}/keep", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleKeep(w, repoDir, projDir, "runbook", r.PathValue("id"))
		}},
		{"POST", "/decisions/{id}/keep", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleKeep(w, repoDir, projDir, "decision", r.PathValue("id"))
		}},
		{"PUT", "/notes/{id}/forbid", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleNoteForbid(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/clarify/{id}/answer", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleClarifyAnswer(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/clarify/{id}/correct", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleClarifyCorrect(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"PUT", "/features/{id}/parent", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleSetParent(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"PUT", "/features/{id}/title", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRenameTitle(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		// The risk gate's learning (F-0518): the owner's writes, local ui only.
		{"POST", "/features/{id}/risk-feedback", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRiskFeedback(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"GET", "/gate/risk", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRiskGate(w, r, repoDir, projDir)
		}},
		{"POST", "/gate/proposals", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleGateProposal(w, r, repoDir, projDir)
		}},
		{"GET", "/artifacts/{featureID}/{name}", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleArtifactGet(w, repoDir, r.PathValue("featureID"), r.PathValue("name"))
		}},
		{"PUT", "/artifacts/{featureID}/{name}", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleArtifactPut(w, r, repoDir, projDir, r.PathValue("featureID"), r.PathValue("name"))
		}},
		// The images of documents (F-0760): local ui only, as an <img> sends no
		// Authorization header to cerne serve.
		{"GET", "/assets/{name}", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleAssetGet(w, repoDir, r.PathValue("name"))
		}},
		{"POST", "/assets", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleAssetPost(w, r, repoDir, projDir)
		}},
		{"GET", "/decisions/{id}", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleDecisionDetail(w, repoDir, projDir, r.PathValue("id"))
		}},
		{"GET", "/references/{id}", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleReferenceDetail(w, repoDir, projDir, r.PathValue("id"))
		}},
		{"GET", "/runbooks/{id}", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRunbookDetail(w, repoDir, projDir, r.PathValue("id"))
		}},
		{"GET", "/notes/{id}", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleNoteDetail(w, repoDir, projDir, r.PathValue("id"))
		}},
		// Research (F-0549): read-only and local — the research screen is the one consumer.
		{"GET", "/research", false, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleResearchList(w, repoDir)
		}},
		{"GET", "/research/{id}", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleResearchDetail(w, repoDir, projDir, r.PathValue("id"))
		}},
		{"GET", "/conventions-export", true, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleConventionsExport(w, repoDir)
		}},
		{"POST", "/references", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleCreateReference(w, r, repoDir, projDir)
		}},
		// Ideas (F-0312): local-only — the Backlog panel is the one consumer.
		{"GET", "/ideas", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleIdeas(w, r, repoDir)
		}},
		{"POST", "/ideas", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleCreateIdea(w, r, repoDir, projDir)
		}},
		{"POST", "/ideas/{id}/drop", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleDropIdea(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/ideas/{id}/edit", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleEditIdea(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/ideas/{id}/restore", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleRestoreIdea(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/ideas/{id}/promote", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handlePromoteIdea(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/ideas/{id}/note", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleIdeaToNote(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"POST", "/ideas/{id}/unpromote", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleUnpromoteIdea(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		// Mirror tab (F-0465): local-only; the check only lists open issues on
		// each tracker, and the sync (F-0487) imports them as ideas.
		{"GET", "/mirror", false, func(w http.ResponseWriter, _ *http.Request, repoDir, projDir, _ string) {
			handleMirror(w, repoDir, projDir)
		}},
		{"POST", "/mirror/check", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleMirrorCheck(w, r, repoDir, projDir)
		}},
		{"POST", "/mirror/sync", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleMirrorSync(w, r, repoDir, projDir)
		}},
		{"GET", "/mirror/commits/{id}", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleMirrorCommits(w, projDir, r.PathValue("id"))
		}},
		// Pendings (F-0334): local-only, like /ideas.
		{"GET", "/pendings", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handlePendings(w, r, repoDir)
		}},
		// Agents usage (F-0590): this machine's query and delivery logs, local ui only.
		{"GET", "/usage", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleUsage(w, r, repoDir)
		}},
		{"GET", "/usage/recent", false, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleRecentQueries(w, repoDir)
		}},
		{"GET", "/search", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
			handleSearch(w, r, repoDir, projDir, projectID)
		}},
		{"POST", "/ask", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
			handleAsk(w, r, repoDir, projDir, projectID)
		}},
		{"POST", "/chat", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
			handleChat(w, r, repoDir, projDir, projectID)
		}},
		{"POST", "/chat/register", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleChatRegister(w, r, repoDir, projDir)
		}},
		{"POST", "/chat/note", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleChatNote(w, r, repoDir, projDir)
		}},
		// Image attachments (F-0520): they write to this machine's cache, so
		// they exist only under the local ui.
		{"POST", "/chat/attachments", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleChatAttachmentUpload(w, r, projectID)
		}},
		{"GET", "/chat/attachments/{conversation}/{id}", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleChatAttachmentGet(w, projectID, r.PathValue("conversation"), r.PathValue("id"))
		}},
		{"DELETE", "/chat/attachments/{conversation}", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleChatAttachmentsDelete(w, r, projectID, r.PathValue("conversation"))
		}},
		// Title summary (F-0310): spends the host's LLM — local ui only, like
		// /wiki/compile.
		{"POST", "/chat/title", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleChatTitle(w, r, projDir)
		}},
		{"GET", "/config/llm", true, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleLLMConfigGet(w, r, projDir)
		}},
		{"PUT", "/config/llm", true, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleLLMConfigPut(w, r, projDir)
		}},
		// F-0414: the connection test spends the host's LLM and the key routes
		// write a host secret — local ui only, never the remote serve.
		{"POST", "/config/llm/test", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleLLMTest(w, r, projDir)
		}},
		{"PUT", "/config/llm/key", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleLLMKey(w, r, projDir)
		}},
		{"DELETE", "/config/llm/key", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleLLMKey(w, r, projDir)
		}},
		// Global, per-user state: the local ui only, never the remote serve.
		{"PUT", "/config/models/provider", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handlePreferredProviderPut(w, r, projDir)
		}},
		// Settings registry (F-0314). The host scope is per-host state: local
		// ui only, never the remote serve.
		{"GET", "/settings", false, func(w http.ResponseWriter, _ *http.Request, _, projDir, _ string) {
			handleSettingsGet(w, projDir)
		}},
		{"PUT", "/settings/{id}", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleSettingsPut(w, r, projDir, r.PathValue("id"))
		}},
		{"DELETE", "/settings/{id}", false, func(w http.ResponseWriter, r *http.Request, _, projDir, _ string) {
			handleSettingsDelete(w, r, projDir, r.PathValue("id"))
		}},
		// Project rename (F-0331): local ui only, like /settings.
		{"PUT", "/project/name", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleProjectNamePut(w, r, repoDir, projDir)
		}},
		{"GET", "/wiki", true, func(w http.ResponseWriter, _ *http.Request, repoDir, projDir, _ string) {
			handleWikiIndex(w, repoDir, projDir)
		}},
		// On-demand recompile (F-0316): spends the host's LLM, local ui only,
		// same-origin only.
		{"POST", "/wiki/compile", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleWikiCompile(w, r, repoDir, projDir)
		}},
		{"GET", "/wiki/{rel...}", true, func(w http.ResponseWriter, r *http.Request, repoDir, _, _ string) {
			handleWikiPage(w, repoDir, r.PathValue("rel"))
		}},
		{"GET", "/lint", true, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
			handleLint(w, r, repoDir, projDir, projectID)
		}},
		{"GET", "/graph", false, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleGraph(w, repoDir)
		}},
		{"GET", "/events", true, func(w http.ResponseWriter, _ *http.Request, repoDir, _, _ string) {
			handleEvents(w, repoDir)
		}},
		// War room (T-0001): operational + local to the running server
		// process — never exposed by `cerne serve` (remote=false).
		{"POST", "/rooms", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomOpen(w, r, projectID)
		}},
		{"GET", "/rooms", false, func(w http.ResponseWriter, _ *http.Request, repoDir, _, projectID string) {
			handleRoomList(w, projectID)
		}},
		{"POST", "/rooms/{id}/join", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomJoin(w, r, projectID, r.PathValue("id"))
		}},
		{"POST", "/rooms/{id}/sessions/resume", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomResume(w, r, projectID, r.PathValue("id"))
		}},
		{"POST", "/rooms/{id}/sessions/leave", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomLeave(w, r, projectID, r.PathValue("id"))
		}},
		{"POST", "/rooms/{id}/messages", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, projectID string) {
			handleRoomSay(w, r, projectID, r.PathValue("id"))
		}},
		{"GET", "/rooms/{id}/messages", false, func(w http.ResponseWriter, r *http.Request, repoDir, _, projectID string) {
			handleRoomRead(w, r, projectID, r.PathValue("id"))
		}},
		{"POST", "/rooms/{id}/close", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomClose(w, r, projectID, r.PathValue("id"))
		}},
		// F-0238: the sala->nota vínculo — the note is created in the
		// backend by the CLI (app.CreateNote), this endpoint just records
		// the link on the room that already knows about its own minutes.
		{"POST", "/rooms/{id}/minutes/note", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomSetMinutesNote(w, r, projectID, r.PathValue("id"))
		}},
		// T-0022: the open room's shared minutes draft.
		{"POST", "/rooms/{id}/minutes/draft", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomMinutesDraft(w, r, projectID, r.PathValue("id"))
		}},
		// Facilitation (F-0228): a room-scoped capability, separate from
		// participant sessions, that gates pending-item triage, resolution
		// and structured close.
		{"POST", "/rooms/{id}/facilitator/handoff", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomFacilitatorHandoff(w, r, projectID, r.PathValue("id"))
		}},
		{"POST", "/rooms/{id}/items", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomCreateItem(w, r, projectID, r.PathValue("id"))
		}},
		{"GET", "/rooms/{id}/items/pending", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomPending(w, r, projectID, r.PathValue("id"))
		}},
		{"POST", "/rooms/{id}/items/{itemID}/resolve", false, func(w http.ResponseWriter, r *http.Request, _, _, projectID string) {
			handleRoomResolveItem(w, r, projectID, r.PathValue("id"), r.PathValue("itemID"))
		}},
	}, slices.Concat(noteFlowRoutes(), baseRoutes(), cardMarkRoutes(), queueRoutes())...)
}

// cardMarkRoutes are the person's marks on one card, local ui only: how its
// delivery is accepted (F-0518) and whether it is held (F-0810).
func cardMarkRoutes() []dataRoute {
	return []dataRoute{
		{"PUT", "/features/{id}/accept-mode", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleAcceptMode(w, r, repoDir, projDir, r.PathValue("id"))
		}},
		{"PUT", "/features/{id}/hold", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleHold(w, r, repoDir, projDir, r.PathValue("id"))
		}},
	}
}

// noteFlowRoutes are the routes that bring notes in and take them to a linked
// base.
func noteFlowRoutes() []dataRoute {
	return []dataRoute{
		// Promoting notes to a linked base (F-0767): local ui only.
		{"POST", "/notes/promote/table", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handlePromoteTable(w, r, repoDir, projDir)
		}},
		{"POST", "/notes/promote", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handlePromote(w, r, repoDir, projDir)
		}},
		// The harvest of the agent's local memory (F-0576): local ui only.
		{"GET", "/notes/harvest", false, func(w http.ResponseWriter, _ *http.Request, repoDir, projDir, _ string) {
			handleHarvestList(w, repoDir, projDir)
		}},
		{"POST", "/notes/harvest", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleHarvestTake(w, r, repoDir, projDir)
		}},
		{"POST", "/notes/harvest/leave", false, func(w http.ResponseWriter, r *http.Request, repoDir, projDir, _ string) {
			handleHarvestLeave(w, r, repoDir, projDir)
		}},
	}
}

// mountDataRoutes registers the data API on mux under prefix ("" for the
// single-project server, "/projects/{pid}" for the scoped servers), binding
// each handler via bind. When remoteOnly, only routes flagged remote are
// mounted — the `cerne serve` subset.
func mountDataRoutes(mux *http.ServeMux, prefix string, bind projectBinder, remoteOnly bool) {
	for _, rt := range dataRoutes() {
		if remoteOnly && !rt.remote {
			continue
		}
		h := bind(instrumented(rt))
		if remoteOnly {
			h = markRemote(h)
		}
		mux.HandleFunc(rt.method+" /api"+prefix+rt.pattern, h)
	}
}

type remoteKey struct{}

// markRemote tags requests served by the remote `cerne serve`, so a handler
// can withhold what only the local ui may do — the chat's execution channel
// (F-0323 C2): a pod must not run the catalog as child processes.
func markRemote(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r.WithContext(context.WithValue(r.Context(), remoteKey{}, true)))
	}
}

func servedRemotely(r *http.Request) bool { return r.Context().Value(remoteKey{}) == true }
