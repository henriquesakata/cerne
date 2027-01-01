package index

import (
	"cmp"
	"database/sql"
	"maps"
	"math"
	"slices"
	"strings"
)

// What finds the notes that served the cards most like one (F-0800): per
// delivered card its words, the notes that served it and the size of its word
// vector; per word, the cards that have it. Sizes depend on how rare a word is
// among all the cards, so they are redone from the stored words, never from the
// documents.
const (
	dropSimilarCardsSQL   = `DROP TABLE IF EXISTS similar_cards`
	createSimilarCardsSQL = `CREATE TABLE similar_cards (id TEXT PRIMARY KEY, served TEXT, size REAL, words TEXT)`
	dropSimilarWordsSQL   = `DROP TABLE IF EXISTS similar_words`
	createSimilarWordsSQL = `CREATE TABLE similar_words (word TEXT PRIMARY KEY, cards TEXT) WITHOUT ROWID`
)

// similarCards is how many of the most alike cards count for a note.
const similarCards = 3

// updateSimilar replaces the cards ids by the ones in rows; the weights are
// redone only when some card came, left or changed its words.
func updateSimilar(tx *sql.Tx, ids []string, rows []row) error {
	before, err := similarWords(tx)
	if err != nil {
		return err
	}
	after := maps.Clone(before)
	for _, id := range ids {
		delete(after, id)
	}
	for _, r := range rows {
		if r.card == nil {
			continue
		}
		after[r.entityID] = strings.Join(r.card.Words, " ")
		if _, err := tx.Exec(`INSERT INTO similar_cards (id, served, size, words) VALUES (?, ?, 0, ?)
			ON CONFLICT (id) DO UPDATE SET served = excluded.served, words = excluded.words`,
			r.entityID, strings.Join(r.card.Served, " "), after[r.entityID]); err != nil {
			return err
		}
	}
	for id := range before {
		if _, stays := after[id]; !stays {
			if _, err := tx.Exec(`DELETE FROM similar_cards WHERE id = ?`, id); err != nil {
				return err
			}
		}
	}
	if maps.Equal(before, after) {
		return nil
	}
	return reweigh(tx, before, after)
}

// similarWords is the words of every stored card, joined by a space.
func similarWords(tx *sql.Tx) (map[string]string, error) {
	rows, err := tx.Query(`SELECT id, words FROM similar_cards`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, words string
		if err := rows.Scan(&id, &words); err != nil {
			return nil, err
		}
		out[id] = words
	}
	return out, rows.Err()
}

// reweigh writes the cards of each word some card gained or lost between before
// and words, and redoes the size of each card's vector.
func reweigh(tx *sql.Tx, before, words map[string]string) error {
	have := map[string][]string{} // word, cards
	ids := slices.Sorted(maps.Keys(words))
	for _, id := range ids {
		for w := range strings.FieldsSeq(words[id]) {
			have[w] = append(have[w], id)
		}
	}
	word, err := tx.Prepare(`INSERT INTO similar_words (word, cards) VALUES (?, ?)
		ON CONFLICT (word) DO UPDATE SET cards = excluded.cards`)
	if err != nil {
		return err
	}
	defer word.Close()
	for _, w := range movedWords(before, words) {
		if len(have[w]) == 0 {
			_, err = tx.Exec(`DELETE FROM similar_words WHERE word = ?`, w)
		} else {
			_, err = word.Exec(w, strings.Join(have[w], " "))
		}
		if err != nil {
			return err
		}
	}
	size, err := tx.Prepare(`UPDATE similar_cards SET size = ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer size.Close()
	for _, id := range ids {
		sum := 0.0
		for w := range strings.FieldsSeq(words[id]) {
			sum += weight(len(ids), len(have[w]))
		}
		if _, err := size.Exec(math.Sqrt(sum), id); err != nil {
			return err
		}
	}
	return nil
}

// movedWords are the words some card has in only one of before and after, in
// order.
func movedWords(before, after map[string]string) []string {
	moved := map[string]bool{}
	only := func(a, b map[string]string) { // in a card of a and not in the same card of b
		for id, words := range a {
			if words == b[id] {
				continue
			}
			other := strings.Fields(b[id])
			for w := range strings.FieldsSeq(words) {
				if !slices.Contains(other, w) {
					moved[w] = true
				}
			}
		}
	}
	only(before, after)
	only(after, before)
	return slices.Sorted(maps.Keys(moved))
}

// weight is what a word that n of the cards have counts in a similarity: the
// rarer, the more.
func weight(cards, n int) float64 {
	idf := math.Log(float64(cards+1) / (float64(n) + 0.5))
	return idf * idf
}

// Served is a note and the most alike of the delivered cards it served.
type Served struct{ Note, Card string }

// ServedBySimilar are the notes that served the delivered cards most like the
// card id, whose words are given: a note adds up its similarCards most alike
// cards (the cosine of the weighted words; the size of the card asked about is
// the same for all, so it is left out), the best first. The card itself never
// counts. Nil when the index cannot answer: it is never built here.
func ServedBySimilar(dbPath, id string, words []string) []Served {
	db, ok := openCards(dbPath)
	if !ok {
		return nil
	}
	defer db.Close()
	shared, err := inCommon(db, words)
	if err != nil {
		return nil
	}
	rows, err := db.Query(`SELECT id, served, size FROM similar_cards WHERE served != '' AND id != ? ORDER BY id`, id)
	if err != nil {
		return nil
	}
	defer rows.Close()
	type scores struct {
		alike []float64
		best  float64
		card  string
	}
	notes := map[string]*scores{}
	for rows.Next() {
		var card, served string
		var size float64
		if rows.Scan(&card, &served, &size) != nil {
			return nil
		}
		if shared[card] == 0 {
			continue
		}
		s := shared[card] / size
		for note := range strings.FieldsSeq(served) {
			if notes[note] == nil {
				notes[note] = &scores{}
			}
			n := notes[note]
			if n.alike = append(n.alike, s); s > n.best {
				n.best, n.card = s, card
			}
		}
	}
	if rows.Err() != nil {
		return nil
	}
	sum := map[string]float64{}
	for note, n := range notes {
		slices.SortFunc(n.alike, func(a, b float64) int { return cmp.Compare(b, a) })
		for _, s := range n.alike[:min(similarCards, len(n.alike))] {
			sum[note] += s
		}
	}
	var out []Served
	for _, note := range slices.SortedFunc(maps.Keys(sum), func(a, b string) int {
		return cmp.Or(cmp.Compare(sum[b], sum[a]), strings.Compare(a, b))
	}) {
		out = append(out, Served{note, notes[note].card})
	}
	return out
}

// inCommon is, per card, the weight of the words it shares with words.
func inCommon(db *sql.DB, words []string) (map[string]float64, error) {
	var total int
	if err := db.QueryRow(`SELECT count(*) FROM similar_cards`).Scan(&total); err != nil {
		return nil, err
	}
	args := make([]any, len(words))
	for i, w := range words {
		args[i] = w
	}
	marks := strings.Join(slices.Repeat([]string{"?"}, len(words)), ",")
	rows, err := db.Query(`SELECT cards FROM similar_words WHERE word IN (`+marks+`) ORDER BY word`, args...) // in order: a sum of floats depends on it
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var cards string
		if err := rows.Scan(&cards); err != nil {
			return nil, err
		}
		ids := strings.Fields(cards)
		w := weight(total, len(ids))
		for _, id := range ids {
			out[id] += w
		}
	}
	return out, rows.Err()
}

// WordSpread says how common words are: total is the delivered cards, others
// those but the ones in hand, and in[w] how many of the others have w. ok is
// false when the index cannot answer: it is never built here.
func WordSpread(dbPath string, words, hand []string) (total, others int, in map[string]int, ok bool) {
	db, ok := openCards(dbPath)
	if !ok {
		return 0, 0, nil, false
	}
	defer db.Close()
	marks := func(n int) string { return strings.Join(slices.Repeat([]string{"?"}, n), ",") }
	args := func(s []string) []any {
		out := make([]any, len(s))
		for i, v := range s {
			out[i] = v
		}
		return out
	}
	var mine int
	if db.QueryRow(`SELECT count(*), count(CASE WHEN id IN (`+marks(len(hand))+`) THEN 1 END) FROM similar_cards`,
		args(hand)...).Scan(&total, &mine) != nil {
		return 0, 0, nil, false
	}
	rows, err := db.Query(`SELECT word, cards FROM similar_words WHERE word IN (`+marks(len(words))+`)`, args(words)...)
	if err != nil {
		return 0, 0, nil, false
	}
	defer rows.Close()
	in = map[string]int{}
	for rows.Next() {
		var word, cards string
		if rows.Scan(&word, &cards) != nil {
			return 0, 0, nil, false
		}
		for _, c := range strings.Fields(cards) {
			if !slices.Contains(hand, c) {
				in[word]++
			}
		}
	}
	return total, total - mine, in, rows.Err() == nil
}
