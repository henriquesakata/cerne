package app

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/doclang"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/lint"
	"github.com/henriquesakata/cerne/internal/mdlink"
	"github.com/henriquesakata/cerne/internal/slug"
	"github.com/henriquesakata/cerne/internal/store"
)

// The about: condition (F-0816) restricts a note: what would bring it brings it
// only when the card, or what is at hand, holds one of its words.

// subjectWords are the words that restrict note n, nil when nothing does. A
// glossary term shows up where it is used, whatever it carries.
func subjectWords(n store.Note) []string {
	if n.State != domain.NoteActive || slices.Contains(n.Components, domain.GlossaryComponent) {
		return nil
	}
	return domain.AboutWords(n.When)
}

// dealsWith reports whether one of words is whole in one of texts, without
// telling case or accents apart.
func dealsWith(words []string, texts ...string) bool {
	for _, t := range texts {
		t = slug.Fold(t)
		if slices.ContainsFunc(words, func(w string) bool { return lint.WholeWord(slug.Fold(w))(t) }) {
			return true
		}
	}
	return false
}

// OffSubject are the notes of ids, nil being every note, that an about:
// condition holds back: here, the path, command or prompt at hand, has none of
// its words, no card of cards deals with them and none links the note. cards is
// asked only when some note needs it. With no card, or one that cannot be read,
// nothing is held back (N-0021).
func OffSubject(repoDir string, ids []string, cards func() []string, here string) map[string]bool {
	held := restricted(repoDir, ids)
	maps.DeleteFunc(held, func(_ string, words []string) bool { return dealsWith(words, here) })
	if len(held) == 0 {
		return nil
	}
	of := cards()
	var texts []string
	for _, c := range of {
		text, err := subjectText(repoDir, c)
		if err != nil {
			return nil
		}
		texts = append(texts, text)
	}
	if texts == nil {
		return nil
	}
	maps.DeleteFunc(held, func(_ string, words []string) bool { return dealsWith(words, texts...) })
	for _, c := range of {
		if err := dropLinked(repoDir, c, held); err != nil {
			return nil
		}
	}
	out := map[string]bool{}
	for id := range held {
		out[id] = true
	}
	return out
}

// restricted are the notes of ids, nil being every note, that have subject
// words, with them. A note that cannot be read is not restricted.
func restricted(repoDir string, ids []string) map[string][]string {
	var notes []store.Note
	if ids == nil {
		notes, _ = store.LoadAllNotes(repoDir) // unread: nothing is held back
	}
	for _, id := range ids {
		if n, err := store.LoadNote(repoDir, domain.CanonicalID(id)); err == nil {
			notes = append(notes, n)
		}
	}
	out := map[string][]string{}
	for _, n := range notes {
		if w := subjectWords(n); w != nil {
			out[n.ID] = w
		}
	}
	return out
}

// subjectText is what says what card id deals with: its title, spec and plan,
// and its epic's title and spec.
func subjectText(repoDir, id string) (string, error) {
	return subjectTextFrom(repoDir, id, plainDoc(repoDir))
}

// subjectTextFrom is subjectText with the documents read by doc.
func subjectTextFrom(repoDir, id string, doc cardDoc) (string, error) {
	f, err := store.LoadFeature(repoDir, domain.CanonicalID(id))
	if err != nil {
		return "", err
	}
	spec, err := doc(f.ID, "spec")
	if err != nil {
		return "", err
	}
	plan, err := doc(f.ID, "plan")
	own := spec + plan
	if err != nil || f.Parent == "" {
		return f.Title + "\n" + own, err
	}
	epic, err := store.LoadFeature(repoDir, f.Parent)
	if err != nil {
		return "", err
	}
	theirs, err := doc(epic.ID, "spec")
	return f.Title + "\n" + own + "\n" + epic.Title + "\n" + theirs, err
}

// readCardDoc reads a document of a card; a test counts the reads.
var readCardDoc = os.ReadFile

// docsText is the documents names of card id that count for its subject: without
// the Gauntlet section, the comments of the template or the model, and the
// [[id]] links. A document that is not there is none.
func docsText(repoDir, id string, names ...string) (string, error) {
	var b strings.Builder
	for _, name := range names {
		data, err := readCardDoc(FeatureDocPath(repoDir, id, name+".md"))
		if errors.Is(err, fs.ErrNotExist) || err == nil && !doccheck.HasRealContent(data) {
			continue
		}
		if err != nil {
			return "", err
		}
		b.WriteString(mdlink.WithoutWikiLinks(withoutGauntlet(doccheck.BlankComments(string(data)))) + "\n")
	}
	return b.String(), nil
}

// withoutGauntlet is doc less its Gauntlet section.
func withoutGauntlet(doc string) string {
	var out []string
	code, skip := false, false
	for _, l := range strings.Split(doc, "\n") {
		if doclang.Fence(l) {
			code = !code
		} else if h, ok := strings.CutPrefix(l, "## "); ok && !code {
			skip = doclang.IsGauntletSection(strings.TrimSpace(h))
		}
		if !skip {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// checkAboutPlace refuses an about: condition on a glossary term.
func checkAboutPlace(components, when []string) error {
	if domain.AboutWords(when) != nil && slices.Contains(components, domain.GlossaryComponent) {
		return fmt.Errorf("%w: a glossary term shows up where it is used, so it takes no about:", domain.ErrTriggerAbout)
	}
	return nil
}

// checkNewNoteWhen are the refusals of the conditions of a new note.
func checkNewNoteWhen(repoDir string, components, when []string) error {
	return errors.Join(checkAlways(nil, when), checkAboutPlace(components, when), checkNewSubject(repoDir, nil, when))
}
