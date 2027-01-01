package lint

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/restmpl"
	"github.com/henriquesakata/cerne/internal/store"
)

// A fact is what one rule takes from one document (F-0822): ids, numbers and
// findings, never its text. It is kept with the document's path, size and time,
// so a document that did not change is not opened again, in any tree that holds
// it. What a rule decides from the card's state, the events, the day or another
// document is never part of a fact: it is judged on every call.

// fact is what compute takes from the document at rel, under name: the rule's,
// with whatever else decides the value. A document that cannot be read gives
// the zero value and the error, and keeps nothing.
func fact[V any](p *Pass, repoDir, name, rel string, compute func(doc []byte) V) (V, error) {
	return factOf(p, repoDir, name, []string{rel}, func() (v V, err error) {
		doc, err := os.ReadFile(filepath.Join(repoDir, filepath.FromSlash(rel)))
		if err != nil {
			return v, err
		}
		return compute(doc), nil
	})
}

// factOf is fact for a value that read takes from more than one document: the
// first must be there, the others may be absent.
func factOf[V any](p *Pass, repoDir, name string, rels []string, read func() (V, error)) (V, error) {
	if p == nil {
		return read()
	}
	key, err := p.identity(repoDir, rels[0])
	if err != nil {
		return read()
	}
	for _, rel := range rels[1:] {
		other, err := p.identity(repoDir, rel)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return read()
		}
		name += " " + other
	}
	p.r.mu.Lock()
	raw, stored := p.r.old.Facts[key][name]
	p.r.mu.Unlock()
	var v V
	if !stored || json.Unmarshal(raw, &v) != nil {
		stored = false
		if v, err = read(); err != nil {
			return v, err
		}
		if raw, err = json.Marshal(v); err != nil {
			return v, err
		}
	}
	p.docs[rels[0]] = p.docs[rels[0]] || !stored
	p.r.mu.Lock()
	defer p.r.mu.Unlock()
	p.r.docsUsed = true
	if p.r.kept.Facts[key] == nil {
		p.r.kept.Facts[key] = map[string]json.RawMessage{}
	}
	p.r.kept.Facts[key][name] = raw
	return v, nil
}

// identity names the content of the document at rel by its path, size and
// time, asked once per pass and before the document is read: one that changes
// meanwhile has another identity on the next call.
func (p *Pass) identity(repoDir, rel string) (string, error) {
	path := filepath.Join(repoDir, filepath.FromSlash(rel))
	if id, ok := p.ids[path]; ok {
		return id.name, id.err
	}
	var id identity
	info, err := os.Stat(path)
	if id.err = err; err == nil {
		id.name = fmt.Sprintf("%s %d %d", rel, info.Size(), info.ModTime().UnixNano())
	}
	p.ids[path] = id
	return id.name, id.err
}

type identity struct {
	name string
	err  error
}

func cardDoc(id, doc string) string { return "content/features/" + id + "/" + doc + ".md" }

func errataDoc(id string) string { return "content/errata/" + id + ".md" }

func approvedSpec(id string) string { return filepath.ToSlash(store.ApprovedSpecPath("", id)) }

// realDoc reports whether the document at rel exists with non-stub content.
func realDoc(p *Pass, repoDir, rel string) (bool, error) {
	real, err := fact(p, repoDir, "real", rel, doccheck.HasRealContent)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return real, err
}

// specFacts is what the rules ask of a spec's level and bar lines.
type specFacts struct {
	Level                          string // leve, padrão or avançado; "" when none
	Bar, Exempt, Named, CriticOnly bool   // Bar: a valid bar line, of any form
	Inherited                      bool
	Parent                         string // of an inherited bar
}

// specFactsAt is the specFacts of the spec at rel; none when unreadable.
func specFactsAt(p *Pass, repoDir, rel string) (specFacts, error) {
	return fact(p, repoDir, "spec", rel, func(spec []byte) (s specFacts) {
		s.Level, _ = doccheck.SpecLevel(spec)
		line, err := doccheck.SpecBar(spec)
		bar := []byte(line) // a spec of that line only: the same answers, without reading it all again
		s.Bar, s.Exempt, s.Named, s.CriticOnly = err == nil, doccheck.BarExempt(bar), doccheck.BarNamed(bar), doccheck.BarCriticOnly(bar)
		s.Parent, s.Inherited = doccheck.BarInherited(bar)
		return s
	})
}

// specFactsOf is the specFacts of card id's current spec.
func specFactsOf(p *Pass, repoDir, id string) specFacts {
	s, _ := specFactsAt(p, repoDir, cardDoc(id, "spec"))
	return s
}

// acceptedFacts is the specFacts of the spec of card id the person approved,
// or of the current one when no approved copy exists.
func acceptedFacts(p *Pass, repoDir, id string) specFacts {
	if s, err := specFactsAt(p, repoDir, approvedSpec(id)); err == nil {
		return s
	}
	return specFactsOf(p, repoDir, id)
}

// specDigest is SpecDigest of the spec at rel.
func specDigest(p *Pass, repoDir, rel string) (string, error) {
	return fact(p, repoDir, "digest", rel, SpecDigest)
}

// criteria is specCriteria of card id's spec.
func criteria(p *Pass, repoDir, id string) ([]int, error) {
	return fact(p, repoDir, "criteria", cardDoc(id, "spec"), specCriteria)
}

// cited is the criterion numbers the result or errata at rel cites outside its
// HTML comments, sorted, after prepare, which name tells apart; none when the
// document cannot be read.
func cited(p *Pass, repoDir, name, rel string, prepare func([]byte) []byte) []int {
	out, _ := fact(p, repoDir, name, rel, func(doc []byte) (out []int) {
		for n := range resultMentions(StripHTMLComments(prepare(doc))) {
			out = append(out, n)
		}
		slices.Sort(out)
		return out
	})
	return out
}

// gauntletSection is what result-missing-gauntlet takes from one "## Gauntlet"
// section: what its record lacks, also read as if it carried no exemption.
type gauntletSection struct {
	Written, Exempt, Legacy bool
	Problem, Owed           string
}

// gauntletSectionsAt is the sections of the result or errata at rel, for a
// project that writes in lang; none when it cannot be read.
func gauntletSectionsAt(p *Pass, repoDir, rel string, lang doclang.Lang) []gauntletSection {
	out, _ := fact(p, repoDir, "gauntlet "+string(lang), rel, func(doc []byte) (out []gauntletSection) {
		for _, section := range gauntletSections(StripHTMLComments(doc)) {
			rec := parseGauntlet(section)
			s := gauntletSection{Written: strings.TrimSpace(section) != "", Exempt: rec.exempt, Legacy: legacyGauntletRecorded(section), Problem: rec.problem(lang)}
			rec.exempt = false
			s.Owed = rec.problem(lang)
			out = append(out, s)
		}
		return out
	})
	return out
}

// noteIDRe finds note ids; containsWord then drops what only looks like one.
var noteIDRe = regexp.MustCompile(`N-\d+`)

// learnedNotes is the notes the learnings section of a result cites (F-0552).
func learnedNotes(result []byte) (ids []string) {
	for _, item := range restmpl.LearningItems(string(result)) {
		for _, id := range noteIDRe.FindAllString(domain.WithoutBaseIDs(item), -1) {
			if !slices.Contains(ids, id) && containsWord(item, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// contentHash is store.ReviewContentHash: the body and the errata of an entity.
func contentHash(p *Pass, repoDir, kind, id string) (string, error) {
	return factOf(p, repoDir, "hash", []string{"content/" + kind + "s/" + id + ".md", errataDoc(id)}, func() (string, error) {
		return store.ReviewContentHash(repoDir, kind, id)
	})
}
