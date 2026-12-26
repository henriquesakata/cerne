// notereplay says which notes the commands and the edits of past cards would
// have brought, by the conditions it reads (F-0748). scripts/note-relevance.sh
// runs it: the commands stay inside, since one may carry a token.
//
//	go run ./tools/notereplay <cache-dir> <project-dir> < cards.json
//
// In: {"F-0001": [[{"id": "N-0001", "when": ["bash:git tag"]}, …], …]}, a list
// of notes per side. Out: {"F-0001": [["N-0001"], …]}; a card with no
// transcript on this machine has no entry.
package main

import (
	"cmp"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
)

type note struct {
	ID   string   `json:"id"`
	When []string `json:"when"`
}

// perCall is the cap of the hooks: notes shown on one command or edit.
const perCall = 3

func main() {
	log.SetFlags(0)
	if len(os.Args) != 3 {
		log.Fatal("usage: notereplay <cache-dir> <project-dir> < cards.json")
	}
	var in map[string][][]note
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		log.Fatal(err)
	}
	cards, acts := app.PastCardActions(filepath.Join(os.Args[1], "repo"), os.Args[2])
	if cards == nil {
		log.Fatal("the transcripts could not be read")
	}
	out := map[string][][]string{}
	for card, sides := range in {
		if a, ok := acts[card]; ok {
			for _, notes := range sides {
				out[card] = append(out[card], replay(a, notes))
			}
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		log.Fatal(err)
	}
}

// replay is the notes a brings, each once, up to perCall a call, the most
// specific condition first and then the newest id.
// ponytail: one session per card, and a tie by id where the hook takes what
// helped there and the last change; the citation of a path in a body is out.
func replay(a cost.Actions, notes []note) []string {
	came := []string{}
	call := func(score func(trig string) int) {
		type hit struct {
			id string
			n  int
		}
		var hits []hit
		for _, n := range notes {
			best := 0
			for _, trig := range n.When {
				best = max(best, score(trig))
			}
			if best > 0 && !slices.Contains(came, n.ID) {
				hits = append(hits, hit{n.ID, best})
			}
		}
		slices.SortFunc(hits, func(x, y hit) int { return cmp.Or(y.n-x.n, cmp.Compare(y.id, x.id)) })
		for _, h := range hits[:min(perCall, len(hits))] {
			came = append(came, h.id)
		}
	}
	for _, c := range a.Commands {
		call(func(trig string) int { return domain.CommandTriggerWords(trig, c) })
	}
	for _, e := range a.Edits {
		call(func(trig string) int { return domain.PathTriggerScore(trig, e.Path) })
	}
	return came
}
