package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

func experienceDocs(t *testing.T, repo, q string) []index.Result {
	t.Helper()
	db := filepath.Join(t.TempDir(), "index.db")
	if err := index.Rebuild(repo, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	res, err := index.Search(db, q, 20)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func hasDoc(res []index.Result, id, doc string) bool {
	for _, r := range res {
		if r.EntityID == id && r.Doc == doc {
			return true
		}
	}
	return false
}

// F-0697 crit. 1, 6: the document carries every field with the texts whole
// (beyond the 160-char cut of the package), from the backend alone.
func TestExperienceText(t *testing.T) {
	t.Setenv("HOME", filepath.Join(t.TempDir(), "nowhere"))
	t.Setenv("CERNE_CACHE_DIR", filepath.Join(t.TempDir(), "nowhere"))
	c := newCriticFixture(t)
	precedentDelivered(t, c, true)
	p, err := PrecedentOf(c.repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	got := ExperienceText(p, "")
	for _, want := range []string{"rework", "pass 1", strings.Repeat("x", 200), "o juiz achou a regra torta", "flag 2", "N-0001", "A lesson"} {
		if !strings.Contains(got, want) {
			t.Errorf("experience lacks %q:\n%s", want, got)
		}
	}
	if ExperienceText(Precedent{ID: "F-0002"}, "") != "" {
		t.Error("a card with nothing measured must have no document")
	}
}

// F-0720 crit. 12: the experience ends with the learnings of the result, the
// precedents stay as they were, and learnings alone make no experience.
func TestExperienceLearnings(t *testing.T) {
	c := newCriticFixture(t)
	precedentDelivered(t, c, true)
	path := filepath.Join(c.repo, "content", "features", "F-0001", "result.md")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	before, err := PrecedentOf(c.repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	setCard(t, c.repo, "F-0001", domain.StateImplemented, "")
	if err := os.WriteFile(path, append(body, "\n## Aprendizados e desvios\n\n- licaounica\n  em duas linhas\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := ExperienceOf(c.repo, "F-0001")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(d.Text, "  learnings:\n    - licaounica\n      em duas linhas\n") {
		t.Errorf("experience does not end with the learnings:\n%s", d.Text)
	}
	if !hasDoc(experienceDocs(t, c.repo, "licaounica"), "F-0001", "experience") {
		t.Error("the indexed experience lacks the learnings")
	}
	after, err := PrecedentOf(c.repo, "F-0001")
	if err != nil || after.text() != before.text() {
		t.Errorf("the precedent changed (%v):\n%s", err, after.text())
	}
	// F-0720 crit. 11: an epic has no experience, however much was measured.
	c.card("F-0009", "", nil, criticEv("e99", "F-0009", "1", "1", `["x"]`))
	setCard(t, c.repo, "F-0009", domain.StateImplemented, "F-0001")
	if _, err := ExperienceOf(c.repo, "F-0001"); !errors.Is(err, ErrNoExperience) {
		t.Errorf("an epic has an experience: %v", err)
	}
	if ExperienceText(Precedent{ID: "F-0002"}, "- licao") != "" {
		t.Error("learnings alone make no experience")
	}
}

// setCard rewrites the state and parent of a fixture card.
func setCard(t *testing.T, repo, id string, st domain.FeatureState, parent string) {
	t.Helper()
	f, err := store.LoadFeature(repo, id)
	if err != nil {
		t.Fatal(err)
	}
	f.State, f.Parent = st, parent
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
}

// F-0697 crit. 1, 6: delivered cards get the document; rejected, epics and
// cards with nothing measured do not; a second build yields the same.
func TestIndexExperienceRows(t *testing.T) {
	c := newCriticFixture(t)
	precedentDelivered(t, c, true)
	c.card("F-0002", "", nil, criticEv("e7", "F-0002", "1", "1", `["donesword"]`))
	setCard(t, c.repo, "F-0002", domain.StateDone, "")
	c.card("F-0003", "", nil, criticEv("e6", "F-0003", "1", "1", `["rejectword"]`))
	setCard(t, c.repo, "F-0003", domain.StateRejected, "")
	c.card("E-0004", "", nil, criticEv("e9", "E-0004", "1", "1", `["epicword"]`))
	c.card("F-0005", "", nil, criticEv("e8", "F-0005", "1", "1", `["childword"]`))
	setCard(t, c.repo, "F-0005", domain.StateImplemented, "E-0004")

	if !hasDoc(experienceDocs(t, c.repo, "regra torta"), "F-0001", "experience") {
		t.Error("F-0001 has no experience doc")
	}
	for id, w := range map[string]string{"F-0002": "donesword", "F-0005": "childword"} {
		if !hasDoc(experienceDocs(t, c.repo, w), id, "experience") {
			t.Errorf("%s has no experience doc", id)
		}
	}
	a, b := experienceDocs(t, c.repo, "regra torta"), experienceDocs(t, c.repo, "regra torta")
	if len(a) == 0 || a[0] != b[0] { // the index is derived: built twice from zero, the same
		t.Errorf("rebuild differs: %+v vs %+v", a, b)
	}
	for id, w := range map[string]string{"F-0003": "rejectword", "E-0004": "epicword"} {
		if hasDoc(experienceDocs(t, c.repo, w), id, "experience") {
			t.Errorf("%s must have no experience doc", id)
		}
	}
}

// F-0697 crit. 3: a critic pass, a round, an erratum or the accept of a
// delivered card refreshes that card's experience on the next write, with no
// whole rebuild (the sentinel row survives).
func TestExperienceRefreshesOnItsEvents(t *testing.T) {
	cases := map[string]struct {
		term   string
		mutate func(repo string) error
	}{
		"critic pass": {"passeunico", func(repo string) error {
			return store.AppendEvent(repo, criticEv("ev-new", "F-0001", "1", "1", `["passeunico"]`))
		}},
		"round": {"juizunico", func(repo string) error {
			body := "# F-0001\n\n## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"juizunico\"\n"
			return os.WriteFile(filepath.Join(repo, "content", "features", "F-0001", "result.md"), []byte(body), 0o644)
		}},
		"erratum": {"erratumunico", func(repo string) error {
			if err := os.MkdirAll(filepath.Join(repo, "content", "errata"), 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(repo, "content", "errata", "F-0001.md"), []byte("erratumunico\n"), 0o644)
		}},
		"accept": {"sacceptword", func(repo string) error {
			f, err := store.LoadFeature(repo, "F-0001")
			if err != nil {
				return err
			}
			f.State = domain.StateDone
			if err := store.SaveFeature(repo, f); err != nil {
				return err
			}
			return store.AppendEvent(repo, criticEv("ev-acc", "F-0001", "2", "1", `["sacceptword"]`))
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, repoDir, projDir, _ := remintFixture(t)
			if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
				setCard(t, repoDir, "F-0001", domain.StateImplemented, "")
				body := "# F-0001\n\n## Gauntlet\n\nBarra: x\nRodada 1 — vitória: \"ok\"\n"
				return "deliver", os.WriteFile(filepath.Join(repoDir, "content", "features", "F-0001", "result.md"), []byte(body), 0o644)
			}); err != nil {
				t.Fatal(err)
			}
			plantSentinel(t, repoDir)
			if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) { return name, c.mutate(repoDir) }); err != nil {
				t.Fatal(err)
			}
			res, err := index.Search(project.IndexPathForRepo(repoDir), c.term, 10)
			if err != nil {
				t.Fatal(err)
			}
			if name == "erratum" {
				if !hasDoc(res, "F-0001", "errata") || !indexHas(t, repoDir, "F-0001") {
					t.Errorf("the erratum is not indexed: %+v", res)
				}
				res, _ = index.Search(project.IndexPathForRepo(repoDir), "Rodada OR round", 10)
			}
			if !hasDoc(res, "F-0001", "experience") {
				t.Errorf("the experience of F-0001 lacks %q after the %s: %+v", c.term, name, res)
			}
			if !indexHas(t, repoDir, "ZZ-0001") {
				t.Error("the whole index was rebuilt")
			}
		})
	}
}

// F-0697 crit. 4: the list is newest delivery first, filters by text (in the
// experiences only) and by component, carries the numbers and the last loss.
func TestExperiences(t *testing.T) {
	c := newCriticFixture(t)
	precedentDelivered(t, c, true) // F-0001: the cli component, a lost round, 1 major
	c.day = c.day.AddDate(0, 0, 5)
	c.card("F-0002", "padrão", []string{"app"}, criticEv("e2", "F-0002", "1", "3", `["listwordtwo"]`))
	c.day = c.day.AddDate(0, 0, 5)
	c.card("F-0003", "leve", []string{"cli"}, criticEv("e3", "F-0003", "1", "0", `["listwordthree"]`))
	db := filepath.Join(t.TempDir(), "i.db")
	if err := index.Rebuild(c.repo, db, time.Now()); err != nil {
		t.Fatal(err)
	}
	ids := func(q, comp string) []string {
		rep, err := Experiences(c.repo, db, q, comp, 10)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, it := range rep.Items {
			out = append(out, it.ID)
		}
		return out
	}
	if got := ids("", ""); !equalStrings(got, []string{"F-0003", "F-0002", "F-0001"}) {
		t.Errorf("newest first: %v", got)
	}
	if got := ids("listwordtwo", ""); !equalStrings(got, []string{"F-0002"}) {
		t.Errorf("text: %v", got)
	}
	if got := ids("", "cli"); !equalStrings(got, []string{"F-0003", "F-0001"}) {
		t.Errorf("component: %v", got)
	}
	if got := ids("Title", ""); len(got) != 0 { // only experiences are searched: a spec word finds nothing here
		t.Errorf("a title is not an experience hit: %v", got)
	}
	rep, _ := Experiences(c.repo, db, "", "", 2)
	if rep.Total != 3 || len(rep.Items) != 2 {
		t.Errorf("total %d, items %d", rep.Total, len(rep.Items))
	}
	rep, _ = Experiences(c.repo, db, "", "cli", 10)
	it := rep.Items[1]
	if it.ID != "F-0001" || it.Rework == nil || *it.Rework != 1 || it.CriticMajors == nil || *it.CriticMajors != 1 ||
		it.RoundsLost == nil || *it.RoundsLost != 1 || it.LastLoss != "o juiz achou a regra torta" || it.Level != "padrão" {
		t.Errorf("item = %+v", it)
	}
	d, err := ExperienceOf(c.repo, "F-0001")
	if err != nil || !strings.Contains(d.Text, "o juiz achou a regra torta") || d.ID != "F-0001" {
		t.Errorf("detail = %+v, %v", d, err)
	}
	if _, err := ExperienceOf(c.repo, "F-0404"); err == nil {
		t.Error("an unknown card has no experience")
	}
}

// F-0697 crit. 3: a card that gains a child becomes an epic and loses its
// experience; one that loses its last child gets it back — both on the
// incremental refresh, which re-indexes the child only unless told its parents.
func TestExperienceFollowsParenthood(t *testing.T) {
	_, repoDir, projDir, _ := remintFixture(t)
	if err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		setCard(t, repoDir, "F-0001", domain.StateImplemented, "")
		body := "# F-0001\n\n## Gauntlet\n\nBarra: x\nRodada 1 — derrota: \"juizdopai\"\n"
		return "deliver", os.WriteFile(filepath.Join(repoDir, "content", "features", "F-0001", "result.md"), []byte(body), 0o644)
	}); err != nil {
		t.Fatal(err)
	}
	has := func() bool {
		res, err := index.Search(project.IndexPathForRepo(repoDir), "juizdopai", 10)
		if err != nil {
			t.Fatal(err)
		}
		return hasDoc(res, "F-0001", "experience")
	}
	if !has() {
		t.Fatal("F-0001 has no experience to lose")
	}
	plantSentinel(t, repoDir)
	child := func(parent string) func() (string, error) {
		return func() (string, error) {
			now := time.Now().UTC()
			return "child", store.SaveFeature(repoDir, store.Feature{ID: "F-0090", Title: "Filho", State: domain.StateCandidate, Parent: parent, CreatedAt: now, UpdatedAt: now})
		}
	}
	if err := MutateAndSnapshot(repoDir, projDir, child("F-0001")); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Error("a card with a child is an epic: it keeps no experience")
	}
	if err := MutateAndSnapshot(repoDir, projDir, child("")); err != nil {
		t.Fatal(err)
	}
	if !has() {
		t.Error("the card lost its last child: its experience is back")
	}
	if !indexHas(t, repoDir, "ZZ-0001") {
		t.Error("the whole index was rebuilt")
	}
}
