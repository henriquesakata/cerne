package app

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/store"
)

func judgeEvents(t *testing.T, dir string) []domain.Event {
	t.Helper()
	evs, err := store.ReadEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Event
	for _, ev := range evs {
		if ev.Type == "gauntlet.judge_pack" || ev.Type == "gauntlet.verdict" {
			out = append(out, ev)
		}
	}
	return out
}

// F-0772: a critic-only card has no judge, and the refusal names that.
func TestErrNoJudgeQuestionNamesTheCriticOnlyBar(t *testing.T) {
	if !strings.Contains(ErrNoJudgeQuestion.Error(), "critic only") {
		t.Errorf("%q does not name the critic-only bar", ErrNoJudgeQuestion)
	}
}

func TestJudgeQuestion(t *testing.T) { // F-0596 crit. 2, 4
	repoDir, _, _ := newFeatureBackend(t)
	seedCandidateSpec(t, repoDir, "E-0001", specBarAndQ)
	seedCandidateSpec(t, repoDir, "F-0001", specBarOnly)
	seedCandidateSpec(t, repoDir, "F-0002", specBarExempt)
	seedRawCandidateSpec(t, repoDir, "F-0004", "# t\n")
	// tasks that inherit the bar of their parent
	for id, parent := range map[string]string{"T-0001": "E-0001", "T-0002": "F-0001"} {
		seedRawCandidateSpec(t, repoDir, id, "# t\n\nProblema real.\n\n## Verificação\n\nBarra: herdada de "+parent+"\n")
		if err := store.SaveFeature(repoDir, store.Feature{ID: id, Title: "t", Parent: parent, State: domain.StateCandidate}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitback.CommitAndPush(repoDir, "seed tasks"); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"E-0001": "qual dos dois é mais claro?", "T-0001": "qual dos dois é mais claro?"} {
		if got, err := JudgeQuestion(repoDir, id); err != nil || got != want {
			t.Errorf("%s: %q, %v; want %q", id, got, err, want)
		}
	}
	for _, id := range []string{"F-0001", "F-0002", "F-0004", "T-0002"} {
		if got, err := JudgeQuestion(repoDir, id); !errors.Is(err, ErrNoJudgeQuestion) || got != "" {
			t.Errorf("%s: %q, %v; want ErrNoJudgeQuestion", id, got, err)
		}
	}
}

func TestJudgePackLifecycle(t *testing.T) { // F-0596 crit. 3, 6
	repoDir, projDir, origin := newFeatureBackend(t)
	if _, err := JudgeQuestion(repoDir, "F-0099"); err == nil {
		t.Error("an unknown feature has a question")
	}
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	if _, ok, err := onlyOpenPack(repoDir, "F-0001"); ok || err != nil {
		t.Fatalf("open before any pack: %v %v", ok, err)
	}
	if err := RecordJudgePack(repoDir, projDir, "F-0001", "B", 2, ""); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "fresh")
	if err := gitback.Clone(origin, fresh); err != nil {
		t.Fatal(err)
	}
	if evs := judgeEvents(t, fresh); len(evs) != 1 || evs[0].EntityID != "F-0001" || evs[0].Payload["ours"] != "B" || evs[0].Payload["pairs"] != "2" {
		t.Errorf("event on the origin: %+v", evs)
	}
	p, ok, err := onlyOpenPack(repoDir, "F-0001")
	if err != nil || !ok || p.Ours != "B" || p.ID == "" || p.At == "" {
		t.Fatalf("open: %+v %v %v", p, ok, err)
	}
	if _, ok, _ := onlyOpenPack(repoDir, "F-0002"); ok {
		t.Error("another feature reads the pack")
	}
	if err := CloseJudgePack(repoDir, projDir, "F-0001", p.ID, 1, "A", "derrota"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := onlyOpenPack(repoDir, "F-0001"); ok {
		t.Error("the pack is still open after the verdict")
	}
	evs := judgeEvents(t, repoDir)
	v := evs[len(evs)-1]
	if v.Type != "gauntlet.verdict" || v.Payload["pack"] != p.ID || v.Payload["round"] != "1" || v.Payload["winner"] != "A" || v.Payload["outcome"] != "derrota" {
		t.Errorf("verdict event: %+v", v)
	}
	// a newer pack opens again, and is the one that counts
	if err := RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); err != nil {
		t.Fatal(err)
	}
	if p2, ok, _ := onlyOpenPack(repoDir, "F-0001"); !ok || p2.Ours != "A" || p2.ID == p.ID {
		t.Errorf("second pack: %+v %v", p2, ok)
	}
	if err := RecordJudgePack(repoDir, projDir, "F-0099", "A", 1, ""); err == nil {
		t.Error("an unknown feature wrote an event")
	}
}

// A second pack while one is open would let a reply from the first folder
// resolve against the second draw: refused, and nothing is written.
func TestRecordJudgePackRefusesWhileOneIsOpen(t *testing.T) { // F-0596 crit. 3, review 1
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	if err := RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); err != nil {
		t.Fatal(err)
	}
	err := RecordJudgePack(repoDir, projDir, "F-0001", "B", 1, "")
	if !errors.Is(err, ErrJudgePackOpen) || !strings.Contains(err.Error(), "record") {
		t.Fatalf("err = %v, want ErrJudgePackOpen naming how to proceed", err)
	}
	if evs := judgeEvents(t, repoDir); len(evs) != 1 {
		t.Errorf("events: %+v", evs)
	}
}

// onlyOpenPack is the one open pack of id, false when none.
func onlyOpenPack(repoDir, id string) (JudgePack, bool, error) {
	open, err := OpenJudgePacks(repoDir, id)
	if err != nil || len(open) == 0 {
		return JudgePack{}, false, err
	}
	return open[len(open)-1], true, nil
}

func TestJudgePacksPerPair(t *testing.T) { // F-0657 crit. 1, 2, 5
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	for _, c := range []struct{ ours, pair string }{{"A", "cli"}, {"B", "app"}} {
		if err := RecordJudgePack(repoDir, projDir, "F-0001", c.ours, 1, c.pair); err != nil {
			t.Fatalf("pair %s: %v", c.pair, err)
		}
	}
	open, err := OpenJudgePacks(repoDir, "F-0001")
	if err != nil || len(open) != 2 || open[0].Pair != "cli" || open[0].Ours != "A" || open[1].Pair != "app" || open[1].Ours != "B" {
		t.Fatalf("open: %+v %v", open, err)
	}
	// the same label is refused, with the way to close it; nothing is written
	err = RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, "cli")
	if !errors.Is(err, ErrJudgePackOpen) || !strings.Contains(err.Error(), "record F-0001 --pair cli --verdict") {
		t.Errorf("same label: %v", err)
	}
	// no label while any pack is open is refused as before
	if err := RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, ""); !errors.Is(err, ErrJudgePackOpen) {
		t.Errorf("no label: %v", err)
	}
	if evs := judgeEvents(t, repoDir); len(evs) != 2 {
		t.Errorf("events: %+v", evs)
	}
}

func TestJudgeVerdictClosesOnlyItsPack(t *testing.T) { // F-0657 crit. 3
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	for _, pair := range []string{"cli", "app"} {
		if err := RecordJudgePack(repoDir, projDir, "F-0001", "A", 1, pair); err != nil {
			t.Fatal(err)
		}
	}
	open, _ := OpenJudgePacks(repoDir, "F-0001")
	if err := CloseJudgePack(repoDir, projDir, "F-0001", open[1].ID, 1, "A", "derrota"); err != nil {
		t.Fatal(err)
	}
	left, _ := OpenJudgePacks(repoDir, "F-0001")
	if len(left) != 1 || left[0].Pair != "cli" {
		t.Fatalf("left: %+v", left)
	}
	// the label is free again
	if err := RecordJudgePack(repoDir, projDir, "F-0001", "B", 1, "app"); err != nil {
		t.Errorf("reopen: %v", err)
	}
}

func TestJudgePacksOldEventsHaveNoLabel(t *testing.T) { // F-0657 crit. 5
	repoDir, projDir, _ := newFeatureBackend(t)
	seedFeatureInState(t, repoDir, "F-0001", domain.StateInDevelopment)
	for _, ours := range []string{"A", "B"} { // an old pack was never closed: the latest counts
		ev := domain.NewEvent("F-0001", "gauntlet.judge_pack", map[string]string{"ours": ours, "pairs": "1"}, "t")
		if err := store.AppendEvent(repoDir, ev); err != nil {
			t.Fatal(err)
		}
	}
	open, _ := OpenJudgePacks(repoDir, "F-0001")
	if len(open) != 1 || open[0].Ours != "B" || open[0].Pair != "" {
		t.Fatalf("open: %+v", open)
	}
	// an old verdict with no pack id closes the pack without a label
	ev := domain.NewEvent("F-0001", "gauntlet.verdict", map[string]string{"round": "1"}, "t")
	if err := store.AppendEvent(repoDir, ev); err != nil {
		t.Fatal(err)
	}
	if open, _ := OpenJudgePacks(repoDir, "F-0001"); len(open) != 0 {
		t.Errorf("still open: %+v", open)
	}
	_ = projDir
}
