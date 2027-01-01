package app

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/cost"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/index"
	"github.com/henriquesakata/cerne/internal/slug"
	"github.com/henriquesakata/cerne/internal/store"
)

const (
	// similarProblemMax is how much of the problem section says what a card is
	// about, in characters.
	similarProblemMax = 2500
	// servedMax is how many notes the documents of a card may cite and still say
	// which ones served it: past it they list notes.
	servedMax = 8
)

var (
	similarWordRe = regexp.MustCompile(`[a-z][a-z0-9_]{2,}`)
	similarIDRe   = regexp.MustCompile(`(?i)\b[a-z]{1,2}-\d+\b`)
	servedNoteRe  = regexp.MustCompile(`(?i)(?:^|[^\w-])(N-\d{4,})\b`)
)

// similarWords are the distinct words of a card's title and problem, in order,
// without accents nor entity ids: an id would name the answer.
func similarWords(title, spec string) []string {
	problem := ""
	if loc := problemHeadRe.FindStringIndex(spec); loc != nil {
		problem, _, _ = strings.Cut(spec[loc[1]:], "\n## ")
		if r := []rune(problem); len(r) > similarProblemMax {
			problem = string(r[:similarProblemMax])
		}
	}
	return wordsOf(title + "\n" + problem)
}

// wordsOf are the distinct words of text, in order, without accents nor entity
// ids.
func wordsOf(text string) []string {
	text = similarIDRe.ReplaceAllString(text, " ")
	words := similarWordRe.FindAllString(strings.ToLower(slug.Fold(text)), -1)
	return slices.Compact(slices.Sorted(slices.Values(words)))
}

// servedNotes are the notes that served a card: the ones its documents cite, up
// to servedMax, or its answer says helped, without the ones it called noise. The
// cost section of the result is no citation.
func servedNotes(docs map[string]string, answer noteAnswer) []string {
	served := map[string]bool{}
	for name, doc := range docs {
		if name == "result" {
			if start, end, ok := cost.CustoSpan(doc); ok {
				doc = doc[:start] + doc[end:]
			}
		}
		for _, m := range servedNoteRe.FindAllStringSubmatch(domain.WithoutBaseIDs(doc), -1) {
			served[domain.CanonicalID(m[1])] = true
		}
	}
	if len(served) > servedMax {
		clear(served)
	}
	for _, id := range answer.helped {
		served[id] = true
	}
	for _, id := range answer.noise {
		delete(served, id)
	}
	return slices.Sorted(maps.Keys(served))
}

// rankByText is the choice of ring (d) by the text alone; a variable so a test
// sees when it runs.
var rankByText = index.RankActiveNotes

// passOver marks as taken what the card's text alone never brings: a note off
// its subject and, without --all, one only for who looks for it (F-0816).
func (t task) passOver(taken map[string]bool, byID map[string]store.Note, cut PackCut) {
	for id := range cut.OffSubject {
		taken[id] = true
	}
	for id, n := range byID {
		if !cut.All && slices.Contains(n.When, domain.TriggerSubject) {
			taken[id] = true
		}
	}
}

// contentHits is ring (d): up to contentRing active notes the package does not
// have, first the ones that served the delivered cards most like the task
// (F-0800), then the ones the search index ranks for its title and problem.
func (t task) contentHits(dbPath string, byID map[string]store.Note, seen map[string]bool, cut PackCut) []ringHit {
	var hits []ringHit
	taken := maps.Clone(seen)
	// Taken before either half: the next note has the place, and the search asks
	// for that many more (F-0815).
	for id := range cut.Rejected {
		taken[id] = true
	}
	t.passOver(taken, byID, cut)
	for _, s := range index.ServedBySimilar(dbPath, t.f.ID, similarWords(t.f.Title, t.docs["spec"])) {
		if len(hits) == contentRing {
			return hits
		}
		if byID[s.Note].State != domain.NoteActive || taken[s.Note] || cut.Covered[s.Note] || cut.Cut[s.Note].Noise {
			continue
		}
		taken[s.Note] = true
		hits = append(hits, ringHit{id: s.Note, why: "served " + s.Card + ", a delivered card like this one"})
	}
	if len(hits) == contentRing {
		return hits
	}
	listed := 0
	for id := range taken {
		if strings.HasPrefix(id, "N-") {
			listed++
		}
	}
	ranked, _ := rankByText(dbPath, t.f.Title+"\n"+problemParagraph(t.docs["spec"]), contentRing+listed)
	for _, id := range ranked {
		if len(hits) < contentRing && !taken[id] {
			hits = append(hits, ringHit{id: id})
		}
	}
	return hits
}
