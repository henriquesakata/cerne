package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
	"github.com/spf13/cobra"
)

const syncResultRel = "content/features/F-0001/result.md"

// remoteResult is the backend's result of F-0001 as another clone's dev sent it.
func remoteResult(body string) string { return "---\ncerne_id: F-0001\n---\n\n" + body }

// pushFromSecondClone sends content as F-0001's result to origin from a clone
// other than the project's, as a dev's worktree does.
func pushFromSecondClone(t *testing.T, origin, content string) {
	t.Helper()
	clone2 := filepath.Join(t.TempDir(), "clone2")
	if err := gitback.Clone(origin, clone2); err != nil {
		t.Fatalf("Clone clone2: %v", err)
	}
	mustWrite(t, filepath.Join(clone2, filepath.FromSlash(syncResultRel)), content)
	if _, err := gitback.CommitAndPush(clone2, "dev result"); err != nil {
		t.Fatalf("CommitAndPush clone2: %v", err)
	}
}

func originResult(t *testing.T, origin string) string {
	t.Helper()
	verify := filepath.Join(t.TempDir(), "verify")
	if err := gitback.Clone(origin, verify); err != nil {
		t.Fatalf("Clone verify: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(verify, filepath.FromSlash(syncResultRel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func failGauntletPush(t *testing.T) {
	t.Helper()
	prev := gauntletPush
	gauntletPush = func(*cobra.Command, string, bool, bool, string, string) error {
		return errors.New("origin unreachable")
	}
	t.Cleanup(func() { gauntletPush = prev })
}

// The case: the dev's result is on the origin, .docs/ still holds the
// empty model. The record pulls first, so the line lands on the dev's text and
// reaches the origin without a hand-run pull or push.
func TestGauntletRecordPullsThenSends(t *testing.T) { // F-0610 crit. 1, 3, 4, 7
	projDir, origin, _, res := judgeFixture(t, judgeSpecPT)
	dev := strings.Replace(recordResultPT, "ok\n", "texto do dev\n", 1)
	pushFromSecondClone(t, origin, remoteResult(dev))
	specSlot := filepath.Join(filepath.Dir(res), "spec.md")
	spec := "---\ncerne_id: F-0001\n---\n\n# Alpha\n\nrascunho local nao enviado.\n"
	mustWrite(t, specSlot, spec)

	v := writeVerdict(t, "\"B grava.\"\nVEREDITO: B\n")
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--verdict", v, "--ours", "A", "--dir", projDir)
	if err != nil {
		t.Fatalf("record: %v\n%s", err, out)
	}
	if want := "cerne: recorded round 1 — derrota in F-0001 result and sent it"; !strings.Contains(out, want) {
		t.Errorf("stdout %q lacks %q", out, want)
	}
	got := originResult(t, origin)
	if !strings.Contains(got, "texto do dev") || !strings.Contains(got, "Rodada 1 — derrota: \"B grava.\"") {
		t.Errorf("origin result lacks the dev's text plus the round:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(projDir, ".docs", ".conflicts")); err == nil {
		t.Error(".docs/.conflicts/ exists")
	}
	if b, _ := os.ReadFile(specSlot); string(b) != spec { // crit. 4: only the result is sent
		t.Errorf("local spec changed:\n%s", b)
	}
	if strings.Contains(originSpec(t, origin), "rascunho local") {
		t.Error("the unsent spec reached the origin")
	}
}

func originSpec(t *testing.T, origin string) string {
	t.Helper()
	verify := filepath.Join(t.TempDir(), "verify")
	if err := gitback.Clone(origin, verify); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(verify, "content", "features", "F-0001", "spec.md"))
	return string(b)
}

// An unsent local edit in another part of the result is merged with the
// remote one before the line is written.
func TestGauntletRecordKeepsBothEdits(t *testing.T) { // F-0610 crit. 3
	projDir, origin, _, res := judgeFixture(t, judgeSpecPT)
	pushFromSecondClone(t, origin, remoteResult(strings.Replace(recordResultPT, "ok\n", "texto do dev\n", 1)))
	local, _ := os.ReadFile(res)
	mustWrite(t, res, strings.Replace(string(local), "x\n\n## Débitos", "meu ajuste\n\n## Débitos", 1))

	v := writeVerdict(t, "\"B grava.\"\nVEREDITO: B\n")
	if out, err := execCerne(t, "gauntlet", "record", "F-0001", "--verdict", v, "--ours", "A", "--dir", projDir); err != nil {
		t.Fatalf("record: %v\n%s", err, out)
	}
	got := originResult(t, origin)
	for _, want := range []string{"texto do dev", "meu ajuste", "Rodada 1 — derrota"} {
		if !strings.Contains(got, want) {
			t.Errorf("origin result lacks %q:\n%s", want, got)
		}
	}
}

// A conflict stops the record before the line and before the pack closes.
func TestGauntletRecordStopsOnPullConflict(t *testing.T) { // F-0610 crit. 2
	projDir, origin, repoDir, res := judgeFixture(t, judgeSpecPT)
	if err := app.RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); err != nil {
		t.Fatal(err)
	}
	pushFromSecondClone(t, origin, remoteResult(strings.Replace(recordResultPT, "ok\n", "texto remoto\n", 1)))
	local := strings.Replace(recordResultPT, "ok\n", "texto local\n", 1)
	mustWrite(t, res, local)

	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--verdict", v, "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "nothing recorded") {
		t.Fatalf("err = %v, want 'nothing recorded'\n%s", err, out)
	}
	if b, _ := os.ReadFile(res); string(b) != local {
		t.Errorf("the result changed:\n%s", b)
	}
	if _, open, _ := onlyOpenPack(repoDir, "F-0001"); !open {
		t.Error("the pack was closed")
	}
}

// The result of an implemented feature goes by the amend path with the
// generated reason, no --reason from the user.
func implementedFixture(t *testing.T) (projDir, repoDir, id string) {
	t.Helper()
	projDir, repoDir, id = startedFeature(t)
	writeDoc(t, repoDir, id, "result.md", realDoc(id, "Entregue."))
	commitBackend(t, repoDir)
	if out, err := execCerne(t, "pull", "--dir", projDir); err != nil {
		t.Fatalf("pull: %v\n%s", err, out)
	}
	if out, err := execCerne(t, "feature", "complete", id, "--dir", projDir); err != nil {
		t.Fatalf("complete: %v\n%s", err, out)
	}
	return projDir, repoDir, id
}

func hasReasonEvent(t *testing.T, repoDir, reason string) bool {
	t.Helper()
	evs, err := store.ReadEvents(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.Payload["reason"] == reason {
			return true
		}
	}
	return false
}

func TestGauntletRecordAmendsImplementedResult(t *testing.T) { // F-0610 crit. 5
	projDir, repoDir, id := implementedFixture(t)
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	out, err := execCerne(t, "gauntlet", "record", id, "--verdict", v, "--ours", "A", "--dir", projDir)
	if err != nil {
		t.Fatalf("record: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
	if !strings.Contains(string(b), "Rodada 2 — vitória") {
		t.Errorf("backend result lacks the round:\n%s", b)
	}
	if !hasReasonEvent(t, repoDir, "Gauntlet round 2 recorded") {
		t.Error("no amend event with the generated reason")
	}
}

func TestGauntletRecordCriticAmendsImplementedResult(t *testing.T) { // F-0610 crit. 5
	projDir, repoDir, id := implementedFixture(t)
	if out, err := execCerne(t, "gauntlet", "record", id, "--critic", "1 achado — corrigido", "--dir", projDir); err != nil {
		t.Fatalf("record: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(filepath.Join(repoDir, "content", "features", id, "result.md"))
	if !strings.Contains(string(b), "Achados do crítico: 1 achado") {
		t.Errorf("backend result lacks the critic line:\n%s", b)
	}
	if !hasReasonEvent(t, repoDir, "Gauntlet critic findings recorded") {
		t.Error("no amend event with the critic reason")
	}
}

// A filter that matches no changed document is an error, never a silent
// "Nothing to send" that record would report as sent.
func TestPushOnlyMatchingNothingIsAnError(t *testing.T) { // F-0610 crit. 7
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	err := runPush(newPushCmd(), projDir, false, false, "", "current/features/F-0001-alpha/result.md")
	if !errors.Is(err, errPushOnlyNotChanged) {
		t.Fatalf("err = %v, want errPushOnlyNotChanged", err)
	}
}

func TestGauntletRecordReportsASendThatSentNothing(t *testing.T) { // F-0610 crit. 6, 7
	projDir, _, _, _ := judgeFixture(t, judgeSpecPT)
	prev := gauntletPush
	gauntletPush = func(cmd *cobra.Command, dir string, dry, force bool, reason, only string) error {
		return runPush(cmd, dir, dry, force, reason, "current/features/nope/result.md")
	}
	t.Cleanup(func() { gauntletPush = prev })
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--critic", "x", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "the line is in .docs/ but was not sent: run 'cerne push'") || strings.Contains(out, "sent it") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// A pull that fails for a reason other than a conflict stops the same way.
func TestGauntletRecordStopsWhenThePullFails(t *testing.T) { // F-0610 crit. 2
	projDir, origin, repoDir, res := judgeFixture(t, judgeSpecPT)
	if err := app.RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(res)
	if err := os.RemoveAll(origin); err != nil {
		t.Fatal(err)
	}
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--verdict", v, "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "nothing recorded") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if after, _ := os.ReadFile(res); string(after) != string(before) {
		t.Errorf("the result changed:\n%s", after)
	}
	if _, open, _ := onlyOpenPack(repoDir, "F-0001"); !open {
		t.Error("the pack was closed")
	}
}

// A failed send leaves the line in .docs/ and the pack closed, and says so.
func TestGauntletRecordSendFailure(t *testing.T) { // F-0610 crit. 6
	projDir, _, repoDir, res := judgeFixture(t, judgeSpecPT)
	if err := app.RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); err != nil {
		t.Fatal(err)
	}
	failGauntletPush(t)
	v := writeVerdict(t, "\"x.\"\nVEREDITO: A\n")
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--verdict", v, "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "the line is in .docs/ but was not sent: run 'cerne push'") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(res); !strings.Contains(string(b), "Rodada 1 — vitória") {
		t.Errorf("the line is not in .docs/:\n%s", b)
	}
	if _, open, _ := onlyOpenPack(repoDir, "F-0001"); open {
		t.Error("the pack is still open")
	}
}

// The warning is about the line already written, so a failed send keeps it.
func TestGauntletRecordWarnsWhenTheSendFails(t *testing.T) { // B-0182
	projDir, _, repoDir, _ := judgeFixture(t, judgeSpecPT)
	if err := app.RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); err != nil {
		t.Fatal(err)
	}
	failGauntletPush(t)
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--verdict", writeVerdict(t, "x.\nVEREDITO: A\n"), "--dir", projDir)
	if err == nil || !strings.Contains(out, "so its first sentence was recorded") {
		t.Fatalf("err = %v\n%s", err, out)
	}
}

// The critic line goes the same way, with its own reason and output.
func TestGauntletRecordCriticSends(t *testing.T) { // F-0610 crit. 7
	projDir, origin, _, _ := judgeFixture(t, judgeSpecPT)
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--critic", "1 achado — corrigido", "--dir", projDir)
	if err != nil {
		t.Fatalf("record: %v\n%s", err, out)
	}
	if want := "cerne: recorded critic findings in F-0001 result and sent it"; !strings.Contains(out, want) {
		t.Errorf("stdout %q lacks %q", out, want)
	}
	if !strings.Contains(originResult(t, origin), "Achados do crítico: 1 achado — corrigido") {
		t.Error("the origin lacks the critic line")
	}
}

// --no-push keeps today's behavior: no pull, no send. The origin has moved on;
// a pull would bring its text into the local result.
func TestGauntletRecordNoPush(t *testing.T) { // F-0610 crit. 8
	projDir, origin, _, res := judgeFixture(t, judgeSpecPT)
	pushFromSecondClone(t, origin, remoteResult(strings.Replace(recordResultPT, "ok\n", "texto do dev\n", 1)))
	failGauntletPush(t)
	out, err := execCerne(t, "gauntlet", "record", "F-0001", "--critic", "x", "--no-push", "--dir", projDir)
	if err != nil || !strings.Contains(out, "in F-0001 result; run 'cerne push' to send it") {
		t.Fatalf("%v\n%s", err, out)
	}
	b, _ := os.ReadFile(res)
	if !strings.Contains(string(b), "Achados do crítico: x") {
		t.Error("the line is not in .docs/")
	}
	if strings.Contains(string(b), "texto do dev") {
		t.Error("--no-push pulled the origin's text")
	}
	if got := originResult(t, origin); strings.Contains(got, "Achados") {
		t.Error("--no-push sent the line")
	}
}

// onlyOpenPack is the latest open pack of id, false when none.
func onlyOpenPack(repoDir, id string) (app.JudgePack, bool, error) {
	open, err := app.OpenJudgePacks(repoDir, id)
	if err != nil || len(open) == 0 {
		return app.JudgePack{}, false, err
	}
	return open[len(open)-1], true, nil
}

// The critic follows the record: it pulls first, so the line lands on the
// dev's text, and sends only the result after.
func TestGauntletCriticPullsThenSends(t *testing.T) { // F-0694 crit. 1
	projDir, origin, _, res := judgeFixture(t, judgeSpecPT)
	pushFromSecondClone(t, origin, remoteResult(strings.Replace(recordResultPT, "ok\n", "texto do dev\n", 1)))
	specSlot := filepath.Join(filepath.Dir(res), "spec.md")
	spec := "---\ncerne_id: F-0001\n---\n\n# Alpha\n\nrascunho local nao enviado.\n"
	mustWrite(t, specSlot, spec)

	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "1", "--majors", "1", "--fixed", provedFix, "--minors", "0", "--dir", projDir)
	if err != nil {
		t.Fatalf("critic: %v\n%s", err, out)
	}
	if !strings.Contains(out, "and sent it") || strings.Contains(out, "run 'cerne push'") {
		t.Errorf("stdout %q: want the result sent", out)
	}
	got := originResult(t, origin)
	if !strings.Contains(got, "texto do dev") || !strings.Contains(got, "Achados do crítico: 1 grave") {
		t.Errorf("origin result lacks the dev's text plus the critic line:\n%s", got)
	}
	if strings.Contains(originSpec(t, origin), "rascunho local") {
		t.Error("the unsent spec reached the origin")
	}
}

func TestGauntletCriticStopsOnPullConflict(t *testing.T) { // F-0694 crit. 1
	projDir, origin, repoDir, res := judgeFixture(t, judgeSpecPT)
	pushFromSecondClone(t, origin, remoteResult(strings.Replace(recordResultPT, "ok\n", "texto remoto\n", 1)))
	local := strings.Replace(recordResultPT, "ok\n", "texto local\n", 1)
	mustWrite(t, res, local)

	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "1", "--majors", "0", "--minors", "0", "--dir", projDir)
	if err == nil || !strings.Contains(err.Error(), "nothing recorded") {
		t.Fatalf("err = %v, want 'nothing recorded'\n%s", err, out)
	}
	if b, _ := os.ReadFile(res); string(b) != local {
		t.Errorf("the result changed:\n%s", b)
	}
	if evs := criticEvents(t, repoDir); len(evs) != 0 {
		t.Errorf("a refused critic recorded %+v", evs)
	}
}

func TestGauntletCriticNoPushStaysLocal(t *testing.T) { // F-0694 crit. 2
	projDir, origin, _, res := judgeFixture(t, judgeSpecPT)
	pushFromSecondClone(t, origin, remoteResult(strings.Replace(recordResultPT, "ok\n", "texto do dev\n", 1)))
	failGauntletPush(t) // a send would fail the command

	out, err := execCerne(t, "gauntlet", "critic", "F-0001", "--pass", "1", "--majors", "0", "--minors", "0", "--no-push", "--dir", projDir)
	if err != nil {
		t.Fatalf("critic: %v\n%s", err, out)
	}
	if !strings.Contains(out, "run 'cerne push' to send it") {
		t.Errorf("stdout %q lacks the push hint", out)
	}
	b, _ := os.ReadFile(res)
	if strings.Contains(string(b), "texto do dev") || !strings.Contains(string(b), "Achados do crítico") {
		t.Errorf("local result (no pull, line written):\n%s", b)
	}
	if strings.Contains(originResult(t, origin), "Achados do crítico") {
		t.Error("the line reached the origin")
	}
}
