package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

const mergeBody = "Alpha.\n\nBravo.\n\nSpacer.\n\nCharlie.\n\nDelta."

// draftMergeCLI is this session's draft of F-0001's spec, edited at "Alpha.",
// and the version it started from.
func draftMergeCLI(t *testing.T, state domain.FeatureState) (projDir, repoDir, draft string) {
	t.Helper()
	projDir, _, repoDir = setupProject(t)
	seedDocFeature(t, repoDir, "F-0001", state, realDoc("F-0001", mergeBody), realDoc("F-0001", "Plan."))
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", "sess-me")
	draft = strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Alpha.", "Alpha mine.", 1)
	return projDir, repoDir, draft
}

// sessionWrite amends F-0001's spec as sess, then comes back to this session.
func sessionWrite(t *testing.T, projDir, sess, old, new string) {
	t.Helper()
	body := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), old, new, 1)
	t.Setenv("CERNE_SESSION", sess)
	amendDoc(t, projDir, "F-0001", "spec", body, "r")
	t.Setenv("CERNE_SESSION", "sess-me")
}

var mergeStamp = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d UTC`)

const mergeTail = "separate lines can still contradict each other: read these against your change\n" +
	"your draft file does not have them: start the next edit from 'cerne show F-0001 --doc spec > <file>'\n"

// F-0719 crit. 7, 9
func TestDraftMergeCLIAmendSaysWhatItBrought(t *testing.T) {
	projDir, repoDir, draft := draftMergeCLI(t, domain.StateInDevelopment)
	// Cerne's own kind of write (a commit with no author), then another
	// session's, then this session's.
	writeDocRaw(t, repoDir, "F-0001", "spec.md", strings.Replace(backendDoc(t, repoDir, "F-0001", "spec"), "Delta.", "Delta by cerne.", 1))
	commitBackend(t, repoDir)
	sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")
	sessionWrite(t, projDir, "sess-me", "Bravo.", "Bravo mine, earlier.")
	version := versionOf(t, repoDir)

	out, err := tryAmend(t, projDir, bodyFile(t, draft), "--merge", strings.ToUpper(version))
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := "✓ F-0001 spec amended (in_development) — revision 3 keeps the previous text: 'cerne show F-0001 --doc spec --rev 3'. Run 'cerne pull' to refresh .docs/.\n" +
		"merged with version " + version + ", last written by agent:m, session sess-the, TIME\n" +
		"what the merge changed in your draft (\"+\": added, \"-\": removed):\n" +
		"+ Bravo mine, earlier.\n- Bravo.\n+ Charlie theirs.\n- Charlie.\n+ Delta by cerne.\n- Delta.\n" +
		mergeTail
	if got := mergeStamp.ReplaceAllString(out, "TIME"); !strings.HasPrefix(got, want) {
		t.Errorf("output:\n%s\nwant prefix:\n%s", got, want)
	}
	stored := backendDoc(t, repoDir, "F-0001", "spec")
	for _, w := range []string{"Alpha mine.", "Bravo mine, earlier.", "Charlie theirs.", "Delta by cerne."} {
		if !strings.Contains(stored, w) {
			t.Errorf("stored lacks %q:\n%s", w, stored)
		}
	}

	show, err := execCerne(t, "show", "F-0001", "--dir", projDir)
	if err != nil || !regexp.MustCompile(`spec r3 · .* · r · merged with `+version+`\n`).MatchString(show) || strings.Count(show, "merged with") != 1 {
		t.Errorf("show: %v\n%s", err, show)
	}
	js, err := execCerne(t, "show", "F-0001", "--json", "--dir", projDir)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Amendments []map[string]any `json:"amendments"`
	}
	if err := json.Unmarshal([]byte(js), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Amendments[0]["merged"] != version {
		t.Errorf("json: %v", parsed.Amendments[0])
	}
	if _, ok := parsed.Amendments[1]["merged"]; ok {
		t.Errorf("a plain amend carries merged: %v", parsed.Amendments[1])
	}
}

// F-0719 crit. 7, 8
func TestDraftMergeCLIFeatureSpec(t *testing.T) {
	projDir, repoDir, draft := draftMergeCLI(t, domain.StateApproved)
	sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")
	approveNow(t, projDir, repoDir, "F-0001")
	version := versionOf(t, repoDir)

	out, err := execCerne(t, "feature", "spec", "F-0001", "--file", bodyFile(t, draft), "--merge", version, "--dir", projDir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := "✓ F-0001 spec updated (approved) — already synced. Run 'cerne pull' to materialize it locally.\n" +
		"merged with version " + version + ", last written by agent:m, session sess-the, TIME\n" +
		"a human approved that version on TIME\n" +
		"what the merge changed in your draft (\"+\": added, \"-\": removed):\n" +
		"+ Charlie theirs.\n- Charlie.\n" + mergeTail
	if got := mergeStamp.ReplaceAllString(out, "TIME"); !strings.HasPrefix(got, want) {
		t.Errorf("output:\n%s\nwant prefix:\n%s", got, want)
	}
}

// F-0719 crit. 6
func TestDraftMergeCLIUnchangedSaysNothingOfAMerge(t *testing.T) {
	projDir, repoDir, draft := draftMergeCLI(t, domain.StateInDevelopment)
	sessionWrite(t, projDir, "sess-them", "Alpha.", "Alpha mine.")
	sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")
	before := backendDoc(t, repoDir, "F-0001", "spec")
	for _, cmd := range [][]string{
		{"feature", "amend", "F-0001", "--doc", "spec", "--reason", "r"},
		{"feature", "spec", "F-0001"},
	} {
		if cmd[1] == "spec" {
			projDir, repoDir, draft = draftMergeCLI(t, domain.StateApproved)
			sessionWrite(t, projDir, "sess-them", "Alpha.", "Alpha mine.")
			sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")
			before = backendDoc(t, repoDir, "F-0001", "spec")
		}
		out, err := execCerne(t, append(cmd, "--file", bodyFile(t, draft), "--merge", versionOf(t, repoDir), "--dir", projDir)...)
		if err != nil || !strings.Contains(out, "unchanged") || strings.Contains(out, "merge") || backendDoc(t, repoDir, "F-0001", "spec") != before {
			t.Errorf("%v: %v\n%s", cmd[:2], err, out)
		}
	}
}

// F-0719 crit. 5
func TestDraftMergeCLIRefusesABadValue(t *testing.T) {
	projDir, repoDir, draft := draftMergeCLI(t, domain.StateApproved)
	sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")
	before := backendDoc(t, repoDir, "F-0001", "spec")
	version := versionOf(t, repoDir)
	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"short":     {[]string{"--merge", "0123456789a"}, `--merge is "0123456789a"`},
		"not hex":   {[]string{"--merge", "0123456789zz"}, `--merge is "0123456789zz"`},
		"empty":     {[]string{"--merge", ""}, `--merge is ""`},
		"with base": {[]string{"--merge", version, "--base", version}, "[base merge]"},
	} {
		for _, cmd := range [][]string{{"feature", "amend", "F-0001", "--doc", "spec", "--reason", "r"}, {"feature", "spec", "F-0001"}} {
			all := append(append(cmd, "--file", bodyFile(t, draft)), tc.args...)
			_, err := execCerne(t, append(all, "--dir", projDir)...)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "\n") {
				t.Errorf("%s %v: %v", name, cmd[:2], err)
			}
		}
	}
	if backendDoc(t, repoDir, "F-0001", "spec") != before {
		t.Error("the spec changed")
	}
}

// The chat takes no draft version, so --merge there would store the plain
// draft: it is refused.
//
// F-0719 crit. 4, 10
func TestDraftMergeCLIRefusedInTheChat(t *testing.T) {
	projDir, repoDir, draft := draftMergeCLI(t, domain.StateApproved)
	sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")
	before := backendDoc(t, repoDir, "F-0001", "spec")
	t.Setenv("CERNE_ORIGIN", "chat")
	_, err := execCerne(t, "feature", "spec", "F-0001", "--file", bodyFile(t, draft), "--merge", versionOf(t, repoDir), "--dir", projDir)
	if !errors.Is(err, errMergeInChat) || strings.Contains(err.Error(), "\n") || backendDoc(t, repoDir, "F-0001", "spec") != before {
		t.Errorf("err = %v", err)
	}
}

// approveNow records a human approval of id's current spec.
func approveNow(t *testing.T, projDir, repoDir, id string) {
	t.Helper()
	path := store.ApprovedSpecPath(repoDir, id)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, backendDoc(t, repoDir, id, "spec"))
	if err := store.AppendEvent(repoDir, domain.NewEvent(id, "feature.approved", nil, "ana")); err != nil {
		t.Fatal(err)
	}
	commitBackend(t, repoDir)
}

// F-0719 crit. 7, 10
func TestDraftMergeCLIResult(t *testing.T) {
	projDir, _, repoDir, id, _ := implementedResultProject(t)
	t.Setenv("CERNE_ACTOR", "agent:m")
	t.Setenv("CERNE_SESSION", "sess-me")
	amend := func(body string, extra ...string) (string, error) {
		return execCerne(t, append([]string{"feature", "amend", id, "--file", bodyFile(t, body), "--reason", "r", "--dir", projDir}, extra...)...)
	}
	// The paragraphs the two edits change, far enough apart.
	seeded := strings.Replace(showDocOut(t, projDir, id, "result"), "Entregue;", "Entregue;\n\nAlpha.\n\nSpacer.\n\nCharlie.\n\n", 1)
	if out, err := amend(seeded); err != nil {
		t.Fatalf("seed: %v\n%s", err, out)
	}
	draft := showDocOut(t, projDir, id, "result")
	t.Setenv("CERNE_SESSION", "sess-them")
	if out, err := amend(strings.Replace(draft, "Charlie.", "Charlie theirs.", 1)); err != nil {
		t.Fatalf("theirs: %v\n%s", err, out)
	}
	t.Setenv("CERNE_SESSION", "sess-me")
	version := app.ContentHash([]byte(backendResult(t, repoDir, id)))[:12]
	out, err := amend(strings.Replace(draft, "Alpha.", "Alpha mine.", 1), "--merge", version)
	if err != nil || !strings.Contains(out, "result amended") || !strings.Contains(out, "\nmerged with version "+version+", ") ||
		!strings.Contains(out, "\n+ Charlie theirs.\n- Charlie.\n") || !strings.Contains(out, "'cerne show "+id+" --doc result > <file>'") {
		t.Errorf("%v\n%s", err, out)
	}
	if got := backendResult(t, repoDir, id); !strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "Charlie theirs.") {
		t.Errorf("stored:\n%s", got)
	}
}

// The merge the refusal prints, added to the same command, stores both edits.
// 'cerne push' has no --merge and is not told of one.
//
// F-0719 crit. 1, 3, 10
func TestDraftMergeCLIFromTheRefusal(t *testing.T) {
	projDir, repoDir, draft := draftMergeCLI(t, domain.StateInDevelopment)
	sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")
	file := bodyFile(t, draft)
	_, err := tryAmend(t, projDir, file)
	if !errors.Is(err, app.ErrContentConflict) {
		t.Fatalf("no refusal: %v", err)
	}
	offer := regexp.MustCompile(`add (--merge) ([0-9a-f]{12})\n`).FindStringSubmatch(err.Error())
	if offer == nil {
		t.Fatalf("no offer:\n%v", err)
	}

	execCerneOK(t, "pull", "--dir", projDir)
	matches, _ := filepath.Glob(filepath.Join(projDir, ".docs", "current", "features", "F-0001-*", "spec.md"))
	if len(matches) != 1 {
		t.Fatalf("materialized spec: %v", matches)
	}
	before := backendDoc(t, repoDir, "F-0001", "spec")
	mustWrite(t, matches[0], draft)
	out, err := execCerne(t, "push", "--dir", projDir)
	if err == nil || strings.Contains(out+err.Error(), "--merge") || backendDoc(t, repoDir, "F-0001", "spec") != before {
		t.Errorf("push: %v\n%s", err, out)
	}

	if out, err := tryAmend(t, projDir, file, offer[1], offer[2]); err != nil {
		t.Fatalf("%v: %v\n%s", offer[1:], err, out)
	}
	if got := backendDoc(t, repoDir, "F-0001", "spec"); !strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "Charlie theirs.") {
		t.Errorf("stored:\n%s", got)
	}
}

func execCerneOK(t *testing.T, args ...string) {
	t.Helper()
	if out, err := execCerne(t, args...); err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
}

// F-0719 crit. 11
func TestDraftMergeCLIHelpAndLifecycle(t *testing.T) {
	for _, args := range [][]string{{"feature", "spec", "--help"}, {"feature", "amend", "--help"}} {
		out, err := execCerne(t, args...)
		if err != nil || !strings.Contains(out, "When the two edits do not cross") || !strings.Contains(out, "--merge <current version>") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
	doc, err := os.ReadFile(filepath.Join("..", "..", "skills", "cerne-authoring", "reference", "lifecycle.md"))
	if err != nil || !strings.Contains(string(doc), "--merge <current version>") {
		t.Errorf("lifecycle.md: %v", err)
	}
}

// A version given by --base is followed to the letter from the refusal: set
// the draft's cerne_base line to it, and --merge in place of --base.
//
// F-0719 crit. 1, 3
func TestDraftMergeCLIOfferAfterABaseFlag(t *testing.T) {
	printed := regexp.MustCompile(`set the cerne_base line in the block that opens your draft to ([0-9a-f]{12}) .*then use --merge ([0-9a-f]{12}) in place of --base\n`)
	line := regexp.MustCompile(`(?m)^cerne_base: .*\n`)
	for _, shape := range []string{"no block", "block without the line", "older line"} {
		t.Run(shape, func(t *testing.T) {
			projDir, repoDir, _ := draftMergeCLI(t, domain.StateInDevelopment)
			older := versionOf(t, repoDir)
			sessionWrite(t, projDir, "sess-them", "Delta.", "Delta.\n\nReplaced on purpose.")
			from := versionOf(t, repoDir)
			// The draft started at from: it drops that line and edits Alpha.
			draft := strings.Replace(showDocOut(t, projDir, "F-0001", "spec"), "Alpha.", "Alpha mine.", 1)
			draft = line.ReplaceAllString(strings.Replace(draft, "\n\nReplaced on purpose.", "", 1), "")
			switch shape {
			case "no block":
				_, draft, _ = strings.Cut(draft, "---\n\n")
			case "older line":
				draft = strings.Replace(draft, "cerne_id: F-0001\n", "cerne_id: F-0001\ncerne_base: "+older+"\n", 1)
			}
			sessionWrite(t, projDir, "sess-them", "Charlie.", "Charlie theirs.")

			_, err := tryAmend(t, projDir, bodyFile(t, draft), "--base", from)
			if !errors.Is(err, app.ErrContentConflict) {
				t.Fatalf("no refusal: %v", err)
			}
			m := printed.FindStringSubmatch(err.Error())
			if m == nil || m[1] != from {
				t.Fatalf("instruction for %s:\n%v", from, err)
			}
			set := "cerne_base: " + m[1] + "\n"
			switch {
			case line.MatchString(draft):
				draft = line.ReplaceAllString(draft, set)
			case strings.HasPrefix(draft, "---\n"):
				draft = strings.Replace(draft, "cerne_id: F-0001\n", "cerne_id: F-0001\n"+set, 1)
			default:
				draft = "---\ncerne_id: F-0001\n" + set + "---\n" + draft
			}
			if out, err := tryAmend(t, projDir, bodyFile(t, draft), "--merge", m[2]); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got := backendDoc(t, repoDir, "F-0001", "spec")
			if !strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "Charlie theirs.") || strings.Contains(got, "Replaced on purpose.") {
				t.Errorf("stored:\n%s", got)
			}
		})
	}
}

// The message of a section the merge would bring, followed to the letter: the
// text is rewritten, the old version stores nothing, and the one the message
// points to stores both edits.
//
// F-0719 crit. 6
func TestDraftMergeCLISectionMessageFollowed(t *testing.T) {
	projDir, repoDir, draft := draftMergeCLI(t, domain.StateInDevelopment)
	writeDocRaw(t, repoDir, "F-0001", "spec.md", strings.Replace(backendDoc(t, repoDir, "F-0001", "spec"), "Delta.", "Delta.\n\n## Emenda\n\nDeles.", 1))
	commitBackend(t, repoDir)
	old := versionOf(t, repoDir)
	file := bodyFile(t, draft)
	_, err := tryAmend(t, projDir, file, "--merge", old)
	if !errors.Is(err, app.ErrAppendedAmendment) {
		t.Fatalf("no section refusal: %v", err)
	}
	where := regexp.MustCompile(`--merge naming the new current version, which '(cerne show [^'>]+)' prints in its cerne_base line`).FindStringSubmatch(err.Error())
	if where == nil {
		t.Fatalf("the message does not say which version to use:\n%v", err)
	}

	sessionWrite(t, projDir, "sess-me", "## Emenda\n\n", "")
	before := backendDoc(t, repoDir, "F-0001", "spec")
	if _, err := tryAmend(t, projDir, file, "--merge", old); !errors.Is(err, app.ErrContentConflict) || backendDoc(t, repoDir, "F-0001", "spec") != before {
		t.Fatalf("the old version: %v", err)
	}
	out, err := execCerne(t, append(strings.Fields(where[1])[1:], "--dir", projDir)...)
	if err != nil {
		t.Fatalf("%s: %v\n%s", where[1], err, out)
	}
	version, ok := app.DraftBaseLine(out)
	if !ok {
		t.Fatalf("no cerne_base line:\n%s", out)
	}
	if out, err := tryAmend(t, projDir, file, "--merge", version); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := backendDoc(t, repoDir, "F-0001", "spec"); !strings.Contains(got, "Alpha mine.") || !strings.Contains(got, "Deles.") {
		t.Errorf("stored:\n%s", got)
	}
}
