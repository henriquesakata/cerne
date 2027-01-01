package index

import (
	"database/sql"
	"fmt"
	"math/rand"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/store"
)

// similarBackend is deliveredBackend with cards delivered by the words and the
// notes given.
func similarBackend(t testing.TB, cards map[string]Card) (repo, db string) {
	t.Helper()
	old := DeliveredCard
	t.Cleanup(func() { DeliveredCard = old })
	DeliveredCard = func(string) func(store.Feature) Card {
		return func(f store.Feature) Card { return cards[f.ID] }
	}
	repo = t.TempDir()
	for id := range cards {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: "done"}); err != nil {
			t.Fatal(err)
		}
	}
	db = filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, db, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return repo, db
}

// F-0800 crit. 6: the notes come by how alike the cards they served are, a rare
// word in common weighing more than a common one, over the three most alike; the
// card itself teaches nothing.
func TestServedBySimilar(t *testing.T) {
	cards := map[string]Card{
		"F-0001": {Words: []string{"boleto", "pagamento", "vence"}, Served: []string{"N-0001"}},
		"F-0002": {Words: []string{"pagamento", "tela"}, Served: []string{"N-0002"}},
		"F-0003": {Words: []string{"pagamento", "relatorio"}, Served: []string{"N-0001", "N-0003"}},
		"F-0004": {Words: []string{"login", "senha"}, Served: []string{"N-0004"}},
		"F-0005": {Words: []string{"boleto", "pagamento", "vence"}, Served: []string{"N-0005"}},
		"F-0006": {Words: []string{"boleto"}},
	}
	repo, db := similarBackend(t, cards)
	got := ServedBySimilar(db, "F-0005", []string{"boleto", "pagamento", "vence", "inedita"})
	var notes []string
	for _, s := range got {
		notes = append(notes, s.Note+" "+s.Card)
	}
	if want := []string{"N-0001 F-0001", "N-0002 F-0002", "N-0003 F-0003"}; !slices.Equal(notes, want) {
		t.Fatalf("served = %v, want %v", notes, want)
	}
	if got := ServedBySimilar(filepath.Join(t.TempDir(), "none.db"), "F-0005", []string{"boleto"}); got != nil {
		t.Errorf("with no index: %v", got)
	}

	// A card that leaves, enters or changes its words moves the weights of all:
	// the update gives what a build from zero does.
	cards["F-0002"] = Card{Words: []string{"boleto", "tela"}, Served: []string{"N-0002"}}
	if err := Update(repo, db, []string{"F-0002"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	f, err := store.LoadFeature(repo, "F-0003")
	if err != nil {
		t.Fatal(err)
	}
	f.State = "in_development"
	if err := store.SaveFeature(repo, f); err != nil {
		t.Fatal(err)
	}
	if err := Update(repo, db, []string{"F-0003"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "index.db")
	if err := Rebuild(repo, fresh, time.Time{}); err != nil {
		t.Fatal(err)
	}
	words := []string{"boleto", "pagamento", "tela", "senha"}
	if a, b := ServedBySimilar(db, "F-0009", words), ServedBySimilar(fresh, "F-0009", words); !slices.Equal(a, b) || len(a) != 4 {
		t.Errorf("updated %v, built from zero %v", a, b)
	}
}

// F-0826 crit. 5: a card that changes its words, comes or leaves writes only the
// words whose cards changed, and the index is the one built from zero.
func TestUpdateWritesOnlyTheWordsThatChanged(t *testing.T) {
	cards := map[string]Card{
		"F-0001": {Words: []string{"boleto", "pagamento"}, Served: []string{"N-0001"}},
		"F-0002": {Words: []string{"pagamento", "tela"}, Served: []string{"N-0002"}},
		"F-0003": {Words: []string{"login", "pagamento"}},
		"F-0004": {Words: []string{"login", "senha"}},
	}
	repo, db := similarBackend(t, cards)
	raw := rawIndex(t, db)
	if _, err := raw.Exec(`CREATE TABLE written (word TEXT);
		CREATE TRIGGER w1 AFTER INSERT ON similar_words BEGIN INSERT INTO written VALUES (new.word); END;
		CREATE TRIGGER w2 AFTER UPDATE ON similar_words BEGIN INSERT INTO written VALUES (new.word); END;
		CREATE TRIGGER w3 AFTER DELETE ON similar_words BEGIN INSERT INTO written VALUES (old.word); END`); err != nil {
		t.Fatal(err)
	}
	list := func(db *sql.DB, q string) (all string) {
		t.Helper()
		if err := db.QueryRow(`SELECT coalesce(group_concat(x, ' | '), '') FROM (` + q + `)`).Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	state := func(id string, state domain.FeatureState) {
		if err := store.SaveFeature(repo, store.Feature{ID: id, Title: id, State: state}); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		name, id string
		change   func()
		want     string
	}{
		{"other words", "F-0002", func() {
			cards["F-0002"] = Card{Words: []string{"boleto", "tela"}, Served: []string{"N-0002"}}
		}, "boleto | pagamento"},
		{"the same words", "F-0002", func() {
			cards["F-0002"] = Card{Words: []string{"boleto", "tela"}, Served: []string{"N-0009"}}
		}, ""},
		{"a card leaves", "F-0004", func() { state("F-0004", "in_development") }, "login | senha"},
		{"a card comes", "F-0005", func() {
			cards["F-0005"] = Card{Words: []string{"nova", "tela"}}
			state("F-0005", "done")
		}, "nova | tela"},
	} {
		t.Run(step.name, func(t *testing.T) {
			step.change()
			if _, err := raw.Exec(`DELETE FROM written`); err != nil {
				t.Fatal(err)
			}
			if err := Update(repo, db, []string{step.id}, time.Time{}); err != nil {
				t.Fatal(err)
			}
			if got := list(raw, `SELECT word AS x FROM written ORDER BY word`); got != step.want {
				t.Errorf("wrote %q, want %q", got, step.want)
			}
			fresh := filepath.Join(t.TempDir(), "index.db")
			if err := Rebuild(repo, fresh, time.Time{}); err != nil {
				t.Fatal(err)
			}
			zero := rawIndex(t, fresh)
			for _, q := range []string{
				`SELECT word || ':' || cards AS x FROM similar_words ORDER BY word`,
				`SELECT id || ':' || served || ':' || printf('%.17g', size) || ':' || words AS x FROM similar_cards ORDER BY id`,
			} {
				if got, want := list(raw, q), list(zero, q); got != want {
					t.Errorf("updated %v\nbuilt from zero %v", got, want)
				}
			}
		})
	}
}

// F-0800 crit. 13: the search for similar cards, opening the index each time,
// among a thousand cards of 150 words.
func BenchmarkServedBySimilar(b *testing.B) {
	r := rand.New(rand.NewSource(1))
	words := func() []string {
		var out []string
		for range 150 {
			out = append(out, fmt.Sprintf("w%05d", int(r.ExpFloat64()*1500)))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	cards := map[string]Card{}
	for i := range 1000 {
		cards[fmt.Sprintf("F-%04d", i+1)] = Card{Words: words(), Served: []string{fmt.Sprintf("N-%04d", i%300+1), fmt.Sprintf("N-%04d", i%70+1)}}
	}
	_, db := similarBackend(b, cards)
	mine := words()
	for b.Loop() {
		if len(ServedBySimilar(db, "F-0001", mine)) == 0 {
			b.Fatal("nothing served")
		}
	}
}
