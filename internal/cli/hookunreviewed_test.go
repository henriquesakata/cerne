package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/store"
)

func markNoteByAgent(t *testing.T, repoDir, id string) {
	t.Helper()
	n, err := store.LoadNote(repoDir, id)
	if err != nil {
		t.Fatal(err)
	}
	n.ByAgent = true
	if err := store.SaveNote(repoDir, n); err != nil {
		t.Fatal(err)
	}
}

// F-0622 crit. 2, 7: the edit hook marks only the unreviewed note's line, in
// the same order and with the same lines; the setting off drops the mark.
func TestEditHookMarksUnreviewedNote(t *testing.T) {
	projDir, _, repoDir := setupProject(t)
	startBoundWork(t, projDir, repoDir, "sess-a", "Mexer")
	seedEditNotes(t, repoDir, map[string][2]string{
		"N-0001": {"one", "run infra/release.sh"},
		"N-0002": {"two", "run infra/release.sh"},
	})
	block := func(sess string) string {
		out, err := execCerneStdin(t, editJSON(t, sess, projDir, "infra/release.sh"), "hook", "work-gate")
		if err != nil {
			t.Fatal(err)
		}
		return channelEnvelope(t, out).HookSpecificOutput.AdditionalContext
	}
	plain := block("sess-a")
	markNoteByAgent(t, repoDir, "N-0001")
	got := block("sess-b")
	if want := strings.Replace(plain, "N-0001 — one", "N-0001 — one (not reviewed)", 1); got != want {
		t.Fatalf("marked block:\n%s\nwant:\n%s", got, want)
	}
	rc := filepath.Join(projDir, ".cernerc")
	if err := os.WriteFile(rc, append(mustRead(t, rc), []byte("\n[notes]\nunreviewed_mark = false\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := block("sess-c"); got != plain {
		t.Fatalf("setting off must not mark:\n%s", got)
	}
}

// F-0622 crit. 2: the command hook and the prompt reminder mark it too.
func TestCommandAndPromptHooksMarkUnreviewedNote(t *testing.T) {
	projDir, repoDir := toolNotesProject(t, []string{"Signed tags", "bash:git tag"})
	noSSH(t)
	markNoteByAgent(t, repoDir, "N-0001")
	out, err := execCerneStdin(t, bashJSON(t, "sess-a", projDir, "git tag -a v1"), "hook", "tool-notes", "--format", "claude")
	if err != nil {
		t.Fatal(err)
	}
	if ctx := channelEnvelope(t, out).HookSpecificOutput.AdditionalContext; !strings.Contains(ctx, "\n- N-0001 — Signed tags (not reviewed)") {
		t.Fatalf("command block:\n%s", ctx)
	}

	pdir, _, prepo := setupProject(t)
	seedEditNotes(t, prepo, map[string][2]string{"N-0001": {"Webhook do cliente retorna timeout após deploy", "body"}})
	markNoteByAgent(t, prepo, "N-0001")
	out, err = execCerneStdin(t, promptJSON(t, "sess-a", pdir, promptSymptom), "hook", "prompt-notes")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(env.HookSpecificOutput.AdditionalContext, "N-0001 — Webhook do cliente retorna timeout após deploy (not reviewed)") {
		t.Fatalf("prompt block:\n%s", out)
	}
}

// F-0622 crit. 4, 6: note list marks the unreviewed notes, --unreviewed lists
// only them, --json carries the field; a person's keep clears all of it.
func TestNoteListUnreviewed(t *testing.T) {
	projDir, _, _ := setupProject(t)
	for _, c := range [][2]string{{"agent", "by agent"}, {"human", "by person"}} {
		actor, title := c[0], c[1]
		t.Setenv("CERNE_ACTOR", actor)
		if out, err := execCerne(t, "note", "new", title, "--dir", projDir); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
	list := func(args ...string) string {
		out, err := execCerne(t, append([]string{"note", "list", "--dir", projDir}, args...)...)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	all := list()
	if !strings.Contains(all, "N-0002") || !strings.Contains(all, "N-0001  [active]  by agent  · not reviewed") {
		t.Fatalf("plain list:\n%s", all)
	}
	if strings.Contains(strings.SplitN(all[strings.Index(all, "N-0002"):], "\n", 2)[0], "not reviewed") {
		t.Fatalf("the person's note is marked:\n%s", all)
	}
	only := list("--unreviewed")
	if !strings.Contains(only, "N-0001") || strings.Contains(only, "N-0002") {
		t.Fatalf("--unreviewed:\n%s", only)
	}
	var js struct {
		Notes []struct {
			ID         string `json:"id"`
			Unreviewed bool   `json:"unreviewed"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(list("--json")), &js); err != nil {
		t.Fatal(err)
	}
	if len(js.Notes) != 2 || js.Notes[0].Unreviewed == js.Notes[1].Unreviewed {
		t.Fatalf("json: %+v", js.Notes)
	}
	t.Setenv("CERNE_ACTOR", "human")
	if out, err := execCerne(t, "note", "keep", "N-0001", "--dir", projDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(list(), "not reviewed") || strings.Contains(list("--unreviewed"), "N-0001") {
		t.Fatal("a person's keep must clear the mark")
	}
}

// F-0622 crit. 2, 3: the index printed on feature start, work start and
// handoff take marks the unreviewed note like every other delivery.
func TestTaskIndexMarksUnreviewedNote(t *testing.T) {
	projDir := contextProject(t)
	repoDir := filepath.Join(os.Getenv("CERNE_CACHE_DIR"), "demo", "repo")
	markNoteByAgent(t, repoDir, "N-0001")
	var b strings.Builder
	printTaskIndex(&b, projDir, repoDir, "F-0001", "", true)
	if !strings.Contains(b.String(), "N-0001") || !strings.Contains(b.String(), "(not reviewed)") {
		t.Fatalf("index:\n%s", b.String())
	}
}
