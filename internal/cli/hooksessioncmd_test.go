package cli

import (
	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/store"
)

func sessionPayload(sess, cwd, source string) string {
	p := `{"session_id":` + jsonString(sess) + `,"cwd":` + jsonString(cwd)
	if source != "" {
		p += `,"source":` + jsonString(source)
	}
	return p + "}"
}

// TestHookSessionCompactWithHandoff (F-0368 crit. 12): after a compaction, a
// session bound to an active W- gets the W-, its latest HO (id, state, age,
// next step) and `cerne show HO-…`.
func TestHookSessionCompactWithHandoff(t *testing.T) {
	projDir, _, repoDir := boundWork(t, "sess-c")
	saveHO(t, repoDir, "HO-0004", "W-0001", "rodar a suíte", time.Now().UTC().Add(-3*time.Hour))
	called := failingNetTools(t)
	out, err := execCerneStdin(t, sessionPayload("sess-c", projDir, "compact"), "hook", "session-context")
	if err != nil {
		t.Fatalf("session-context: %v\n%s", err, out)
	}
	for _, want := range []string{"W-0001", "HO-0004", "pending", "3h", "rodar a suíte", "cerne show HO-0004"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q:\n%s", want, out)
		}
	}
	if called() {
		t.Fatal("session-context invoked git/ssh")
	}
}

// TestHookSessionCompactWithoutHandoff (crit. 12): no HO for the bound W- →
// the single line telling how to record one.
func TestHookSessionCompactWithoutHandoff(t *testing.T) {
	projDir, _, _ := boundWork(t, "sess-c0")
	out, err := execCerneStdin(t, sessionPayload("sess-c0", projDir, "compact"), "hook", "session-context")
	if err != nil {
		t.Fatalf("session-context: %v\n%s", err, out)
	}
	want := `cerne work handoff W-0001 --next \"…\"` + "` lets the next stretch, or another session, resume by the code."
	if !strings.Contains(out, want) {
		t.Fatalf("output missing %q:\n%s", want, out)
	}
	if strings.Contains(out, "cerne show HO-") {
		t.Fatalf("names an HO that does not exist:\n%s", out)
	}
}

// TestHookSessionCompactUnbound (crit. 12): compact with no binding is the
// plain session context, nothing added.
func TestHookSessionCompactUnbound(t *testing.T) {
	projDir, _, _ := boundWork(t, "sess-other")
	withProjection(t, projDir)
	plain, err := execCerneStdin(t, sessionPayload("sess-free", projDir, "startup"), "hook", "session-context")
	if err != nil {
		t.Fatal(err)
	}
	out, err := execCerneStdin(t, sessionPayload("sess-free", projDir, "compact"), "hook", "session-context")
	if err != nil || out != plain {
		t.Fatalf("unbound compact differs from startup (err=%v):\n%s\nwant:\n%s", err, out, plain)
	}
}

// TestHookSessionOtherSourcesGolden (crit. 12): every non-compact source —
// and a payload with none — is byte for byte the output from before F-0368
// (golden captured then), even for a bound session whose W- has an HO.
func TestHookSessionOtherSourcesGolden(t *testing.T) {
	projDir, _, repoDir := boundWork(t, "sess-g")
	withProjection(t, projDir)
	saveHO(t, repoDir, "HO-0004", "W-0001", "rodar a suíte", time.Now().UTC().Add(-3*time.Hour))
	w, err := store.LoadWork(repoDir, "W-0001")
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "session_context_noncompact.golden")
	for _, source := range []string{"", "startup", "resume", "clear"} {
		out, err := execCerneStdin(t, sessionPayload("sess-g", projDir, source), "hook", "session-context")
		if err != nil {
			t.Fatalf("%q: %v", source, err)
		}
		out = strings.ReplaceAll(out, w.Actor, "<actor>")
		if os.Getenv("CERNE_UPDATE_GOLDEN") != "" {
			if err := os.WriteFile(golden, []byte(out), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(golden)
		if err != nil {
			t.Fatal(err)
		}
		if out != string(want) {
			t.Fatalf("source %q differs from the golden:\n%s\nwant:\n%s", source, out, want)
		}
	}
}

// TestHookSessionCompactFlattensNext (crit. 12, critic round 1): a multi-line
// or overlong next step reaches additionalContext as one capped line.
func TestHookSessionCompactFlattensNext(t *testing.T) {
	projDir, _, repoDir := boundWork(t, "sess-n")
	next := "linha um\n\n  linha dois\t" + strings.Repeat("x", 400)
	saveHO(t, repoDir, "HO-0004", "W-0001", next, time.Now().UTC())
	out, err := execCerneStdin(t, sessionPayload("sess-n", projDir, "compact"), "hook", "session-context")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "next: linha um linha dois x") || strings.Contains(out, strings.Repeat("x", 300)) || !strings.Contains(out, "…") {
		t.Fatalf("next not flattened and capped:\n%s", out)
	}
}

// TestHookSessionCompactMarksShown (F-0525 crit. 4): SessionStart(source=compact)
// that injects the resume block records .shown so a later Cursor post-tool
// does not repeat it.
func TestHookSessionCompactMarksShown(t *testing.T) {
	projDir, cacheDir, repoDir := boundWork(t, "sess-shown")
	saveHO(t, repoDir, "HO-0004", "W-0001", "rodar", time.Now().UTC())
	writeCompactions(t, cacheDir, "sess-shown", time.Now().UTC())

	out, err := execCerneStdin(t, sessionPayload("sess-shown", projDir, "compact"), "hook", "session-context")
	if err != nil || !strings.Contains(out, "AFTER COMPACTION") {
		t.Fatalf("session-context compact: %v\n%s", err, out)
	}
	if _, err := os.Stat(compactionShownPath(cacheDir, "sess-shown")); err != nil {
		t.Fatalf(".shown missing after SessionStart compact: %v", err)
	}
}

// seedCard saves feature id (in_development) with a spec whose out-of-scope
// section lists items, in the project's backend clone.
func seedCompactCard(t *testing.T, repoDir, id, title string, outOfScope ...string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: title, State: domain.StateInDevelopment, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	spec := "# " + title + "\n\n## Fora de escopo\n\n"
	for _, it := range outOfScope {
		spec += "- " + it + "\n"
	}
	p := app.FeatureDocPath(repoDir, id, "spec.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestCodexCompactResumeNamesTaskLimitsNext (F-0660 crit. 2): after a Codex
// compaction the resume names the W-, its card, the card's out-of-scope items,
// the handoff's next step and `cerne context <card>`; a session bound straight
// to the card gets the same, without the work-handoff line.
func TestCodexCompactResumeNamesTaskLimitsNext(t *testing.T) {
	projDir, cacheDir, repoDir := boundWork(t, "sess-w")
	seedCompactCard(t, repoDir, "F-0004", "Demo card", "Persist the full transcript", "Change the sandbox policy")
	w, err := store.LoadWork(repoDir, "W-0001")
	if err != nil {
		t.Fatal(err)
	}
	w.Refs = []string{"F-0004"}
	if err := store.SaveWork(repoDir, w); err != nil {
		t.Fatal(err)
	}
	saveHO(t, repoDir, "HO-0004", "W-0001", "run the suite", time.Now().UTC().Add(-3*time.Hour))
	out, err := execCerneStdin(t, sessionPayload("sess-w", projDir, "compact"), "hook", "session-context", "--format", "codex")
	if err != nil {
		t.Fatalf("session-context: %v\n%s", err, out)
	}
	for _, want := range []string{"W-0001", "Task: F-0004", "Demo card", "Persist the full transcript", "Change the sandbox policy", "run the suite", "cerne show HO-0004", "cerne context F-0004"} {
		if !strings.Contains(out, want) {
			t.Fatalf("W- resume missing %q:\n%s", want, out)
		}
	}

	if err := app.BindSession(cacheDir, "sess-f", "F-0004"); err != nil {
		t.Fatal(err)
	}
	saveHO(t, repoDir, "HO-0005", "F-0004", "ship it", time.Now().UTC().Add(-time.Hour))
	out, err = execCerneStdin(t, sessionPayload("sess-f", projDir, "compact"), "hook", "session-context", "--format", "codex")
	if err != nil {
		t.Fatalf("session-context: %v\n%s", err, out)
	}
	for _, want := range []string{"bound to F-0004", "Task: F-0004", "Persist the full transcript", "ship it", "cerne show HO-0005", "cerne context F-0004"} {
		if !strings.Contains(out, want) {
			t.Fatalf("card resume missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out[strings.Index(out, "AFTER COMPACTION"):], "cerne work handoff") {
		t.Fatalf("card with a handoff must not get the record-one line:\n%s", out)
	}
}

// TestCodexCompactResumeOncePerSession (F-0660 crit. 3): the resume carries
// only its own session's binding, appears only for source=compact, and is not
// repeated by the other hooks of the session.
func TestCodexCompactResumeOncePerSession(t *testing.T) {
	projDir, cacheDir, repoDir := boundWork(t, "sess-a")
	if out, err := execCerne(t, "work", "start", "Other stretch", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	if err := app.BindSession(cacheDir, "sess-b", "W-0002"); err != nil {
		t.Fatal(err)
	}
	saveHO(t, repoDir, "HO-0001", "W-0001", "next of A", time.Now().UTC())
	saveHO(t, repoDir, "HO-0002", "W-0002", "next of B", time.Now().UTC())
	out, err := execCerneStdin(t, sessionPayload("sess-a", projDir, "compact"), "hook", "session-context", "--format", "codex")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(out, "AFTER COMPACTION") != 1 || !strings.Contains(out, "next of A") {
		t.Fatalf("resume of A wrong:\n%s", out)
	}
	block := out[strings.Index(out, "AFTER COMPACTION"):] // the roster above it lists every active W-
	for _, other := range []string{"W-0002", "HO-0002", "next of B"} {
		if strings.Contains(block, other) {
			t.Fatalf("resume of A carries session B state %q:\n%s", other, block)
		}
	}
	out, err = execCerneStdin(t, sessionPayload("sess-a", projDir, "startup"), "hook", "session-context", "--format", "codex")
	if err != nil || strings.Contains(out, "AFTER COMPACTION") {
		t.Fatalf("startup must not resume (err=%v):\n%s", err, out)
	}
	for _, args := range [][]string{{"hook", "prompt-notes"}, {"hook", "tool-notes", "--format", "codex"}, {"hook", "precompact", "--format", "codex"}} {
		out, _ := execCerneStdin(t, sessionPayload("sess-a", projDir, ""), args...)
		if strings.Contains(out, "AFTER COMPACTION") {
			t.Fatalf("%v repeats the resume:\n%s", args, out)
		}
	}
}

// TestCardResumeIgnoresOtherSessionsHandoff (F-0660 crit. 3): a session bound
// straight to a card gets only a handoff of the card itself (or one with no
// work that refs it), never the one of another session's W- that refs it.
func TestCardResumeIgnoresOtherSessionsHandoff(t *testing.T) {
	projDir, cacheDir, repoDir := boundWork(t, "sess-w")
	seedCompactCard(t, repoDir, "F-0004", "Demo card", "Persist the full transcript")
	now := time.Now().UTC()
	if err := store.SaveHandoff(repoDir, store.Handoff{ID: "HO-0002", State: domain.HandoffPending, FromWork: "W-0001", Refs: []string{"F-0004"}, Actor: "a", Next: "next of the other W", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := app.BindSession(cacheDir, "sess-f", "F-0004"); err != nil {
		t.Fatal(err)
	}
	resume := func() string {
		out, err := execCerneStdin(t, sessionPayload("sess-f", projDir, "compact"), "hook", "session-context", "--format", "claude")
		if err != nil {
			t.Fatal(err)
		}
		return out[strings.Index(out, "AFTER COMPACTION"):]
	}
	if got := resume(); strings.Contains(got, "HO-0002") || strings.Contains(got, "next of the other W") {
		t.Fatalf("card session got another session's handoff:\n%s", got)
	}
	if err := store.SaveHandoff(repoDir, store.Handoff{ID: "HO-0003", State: domain.HandoffPending, Refs: []string{"F-0004"}, Actor: "a", Next: "next of the card", CreatedAt: now.Add(time.Minute), UpdatedAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if got := resume(); !strings.Contains(got, "next of the card") || strings.Contains(got, "HO-0002") {
		t.Fatalf("an HO with no work that refs the card must be used:\n%s", got)
	}
}

// TestCodexCompactReplayIsSilent (F-0660 crit. 3): the same SessionStart
// source=compact replayed for a session whose latest recorded compaction was
// already shown adds no second resume; a new compaction brings it back; with
// no PreCompact marker at all (the hook still untrusted) it keeps emitting.
func TestCodexCompactReplayIsSilent(t *testing.T) {
	projDir, _, repoDir := boundWork(t, "sess-r")
	saveHO(t, repoDir, "HO-0001", "W-0001", "next of R", time.Now().UTC())
	compact := func() string {
		out, err := execCerneStdin(t, sessionPayload("sess-r", projDir, "compact"), "hook", "session-context", "--format", "codex")
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	pre := func() {
		if out, err := execCerneStdin(t, sessionPayload("sess-r", projDir, ""), "hook", "precompact", "--format", "codex"); err != nil || out != "" {
			t.Fatalf("precompact: %v %q", err, out)
		}
	}
	if !strings.Contains(compact(), "AFTER COMPACTION") || !strings.Contains(compact(), "AFTER COMPACTION") {
		t.Fatal("with no PreCompact marker the resume must keep coming")
	}
	pre()
	if !strings.Contains(compact(), "AFTER COMPACTION") {
		t.Fatal("first compact after a recorded compaction must resume")
	}
	if strings.Contains(compact(), "AFTER COMPACTION") {
		t.Fatal("the same compact event again must be silent")
	}
	pre()
	if !strings.Contains(compact(), "AFTER COMPACTION") {
		t.Fatal("a new compaction must resume again")
	}
}

// TestCodexCompactOmitsOtherSessionsRoster (F-0660 crit. 3): after a Codex
// compaction the context holds the rules and this session's resume, not the
// roster of other sessions' works; the other formats keep the roster.
func TestCodexCompactOmitsOtherSessionsRoster(t *testing.T) {
	projDir, _, _ := boundWork(t, "sess-o")
	if out, err := execCerne(t, "work", "start", "Someone else's stretch", "--dir", projDir); err != nil {
		t.Fatalf("work start: %v\n%s", err, out)
	}
	run := func(format string) string {
		out, err := execCerneStdin(t, sessionPayload("sess-o", projDir, "compact"), "hook", "session-context", "--format", format)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	cx := run("codex")
	if strings.Contains(cx, "W-0002") || strings.Contains(cx, "Someone else") || strings.Contains(cx, "ACTIVE WORK RIGHT NOW") {
		t.Fatalf("codex compact names another session's work:\n%s", cx[strings.Index(cx, "ACTIVE")-0:])
	}
	if !strings.Contains(cx, "cerne work list") || !strings.Contains(cx, "bound to W-0001") {
		t.Fatalf("codex compact lacks the pointer or the resume")
	}
	if cl := run("claude"); !strings.Contains(cl, "ACTIVE WORK RIGHT NOW") || !strings.Contains(cl, "W-0002") {
		t.Fatal("claude compact must keep the roster")
	}
}
