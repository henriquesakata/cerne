package index

import (
	"strings"
	"unicode"

	"github.com/henriquesakata/cerne/internal/slug"
)

// stopwords are common pt-BR + en function words dropped from a natural-language
// question before it reaches the FTS index, so the query keeps only salient
// terms instead of matching the whole sentence literally.
var stopwords = map[string]bool{
	// pt-BR
	"os": true, "as": true, "um": true, "uma": true, "de": true, "do": true,
	"da": true, "dos": true, "das": true, "em": true, "no": true, "na": true,
	"por": true, "que": true, "qual": true, "quais": true, "como": true,
	"quando": true, "onde": true, "porque": true, "para": true, "com": true,
	"sem": true, "foi": true, "está": true, "são": true, "ser": true,
	"sobre": true, "quanto": true, "será": true, "nos": true, "nas": true,
	"ao": true, "aos": true, "pelo": true, "pela": true,
	// en
	"the": true, "an": true, "of": true, "in": true, "on": true, "for": true,
	"how": true, "what": true, "why": true, "when": true, "where": true,
	"is": true, "are": true, "was": true, "were": true, "to": true,
	"and": true, "or": true, "with": true, "without": true, "about": true,
}

// searchStopwords are the auxiliary verbs, pronouns, negations and common
// adverbs only the search drops (F-0742): the guide, ask and the context ring
// read stopwords alone. No command or concept of the cerne belongs here.
var searchStopwords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		não nao nem nunca jamais mais menos muito muita pouco também tambem ainda
		apenas sempre então entao aqui ali assim bem porém porem mas pois
		você voce vocês voces nós ele ela eles elas lhe lhes meu minha meus minhas
		seu sua seus suas nosso nossa nossos nossas dele dela deles delas isso isto
		aquilo esse essa esses essas este esta estes estas aquele aquela aqueles
		aquelas algo alguém alguem ninguém ninguem algum alguma alguns algumas
		nenhum nenhuma cada todo toda todos todas outro outra outros outras mesmo
		mesma quem cujo cuja num numa uns umas dum duma pelos pelas
		sou somos sao era eram fui foram sera serao serão seria seriam seja sejam
		sendo sido estao estão estava estavam estou estamos esteja estejam estar
		estando ter tem têm tinha tinham teve tenho temos tenha tendo tido terá
		tera teria havia houve haver vai vou vão vao vamos iria pode podem posso
		podemos poder podia poderia deve devem devo deveria precisa preciso fica
		ficar ficou
		can cannot could does did has have had been being will would shall should
		may might must not never nor don doesn didn isn aren wasn weren won hasn
		haven shouldn couldn wouldn
		you your yours our ours their theirs them they his her hers its him she
		this that these those there here someone somebody something anyone anybody
		anything everyone everything mine myself itself themselves ourselves
		yourself who whom whose which both each other another some any such
		also just only very too than still already again always ever even yet
		more most much many few less into from but because whether while instead
		else`) {
		m[w] = true
	}
	return m
}()

// searchTerms is keywordTerms without searchStopwords; a query made only of
// them keeps them, so it still has a term.
func searchTerms(query string) []string {
	all := keywordTerms(query)
	var kept []string
	for _, t := range all {
		if !searchStopwords[t] {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		return all
	}
	return kept
}

// keptWords say that something was kept, not what: "o que eu guardei sobre X?"
// asks about X (F-0809). Folded.
var keptWords = map[string]bool{
	"guardei": true, "guardado": true, "guardados": true, "guardada": true, "guardadas": true,
	"salvei": true, "salvo": true, "salvos": true, "salva": true, "salvas": true,
	"anotei": true, "registrei": true, "saved": true, "kept": true, "stored": true,
}

// SubjectStems is the set of folded, stemmed words of text that name a subject:
// no stopword, no auxiliary, nothing under 3 runes. Empty when none is left.
func SubjectStems(text string) map[string]bool {
	set := map[string]bool{}
	for _, t := range keywordTerms(text) {
		if f := slug.Fold(t); !searchStopwords[t] && !promptStopwords[f] && !keptWords[f] {
			set[stem(f)] = true
		}
	}
	return set
}

// keywordTerms tokenizes on non-letter/digit runes, lowercases, drops terms
// shorter than 3 runes and stopwords, and dedupes preserving order.
func keywordTerms(query string) []string {
	tokens := strings.FieldsFunc(query, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var kept []string
	seen := map[string]bool{}
	for _, tok := range tokens {
		t := strings.ToLower(tok)
		if len([]rune(t)) < 3 || stopwords[t] || seen[t] {
			continue
		}
		seen[t] = true
		kept = append(kept, t)
	}
	return kept
}

// Keywords turns a natural-language question into an FTS5 query: the
// surviving terms of keywordTerms, OR-joined, each 5+ letter term followed by
// its stem prefix (termQuery, F-0367). When nothing survives it
// returns the original query unchanged (Search already has a phrase fallback).
func Keywords(query string) string {
	kept := keywordTerms(query)
	if len(kept) == 0 {
		return query
	}
	for i, t := range kept {
		kept[i] = termQuery(t)
	}
	return strings.Join(kept, " OR ")
}

// Term is one salient keyword of a question, as the coverage ranking sees it.
type Term struct {
	Word  string // folded keyword
	Stem  string // its stem (Word when it has none)
	Match string // FTS5 expression: the word, plus its stem as a prefix
}

// Terms exposes the keyword terms of a question for rankers outside this
// package (cerne guide, F-0398) that score coverage the same way.
func Terms(query string) []Term {
	var out []Term
	for _, t := range keywordTerms(query) {
		f := slug.Fold(t)
		out = append(out, Term{Word: f, Stem: stem(f), Match: termQuery(t)})
	}
	return out
}

// IsStopword reports whether the folded word is a function word the keyword
// extraction drops.
func IsStopword(word string) bool { return stopwords[word] }
