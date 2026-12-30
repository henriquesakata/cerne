// Package doclang is the catalog of the document vocabulary cerne writes and
// reads, per language (F-0359): the template section headings (this file) and
// the bar/Gauntlet protocol with its recognizers (protocol.go). The templates
// scaffold from it; the readers (lint, gates) call its recognizers and carry
// no word, no pattern and no language branch of their own.
//
// The split mirrors internal/clarify: a project has ONE language for what
// cerne writes, while reading always takes the whole catalog — a document
// authored in another language, or mixing two, is never refused.
//
// Adding a language: one entry in langs, one layout in layouts, one column
// in sections and in terms. TestCatalog_Complete refuses a hole. No reader
// changes. Adding a term: one row in terms, used by a recognizer here.
//
// Declared limits:
//   - Languages are not symmetric. Portuguese is "loose" (layouts): its forms
//     predate the catalog and documents rely on their looseness, so nothing
//     they accepted may be refused. Every later language is "strict".
//   - A list line that opens with the bar label and a colon is a bar line even
//     when it is prose ("- Bar: the progress bar shows…"), in every language.
//   - Messages that name the bar still say "Barra:" whatever the author's
//     language: they are sentinel errors other code and tests compare.
//   - A citation joins its numbers with the words of its own language:
//     "criteria 1, 2 e 3" cites 1 and 2.
//   - Words cerne itself writes into documents elsewhere are not here yet: the
//     cost and delivery stamps, an epic's execution map, the origin line of a
//     promoted pending or idea.
package doclang

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Lang is a documentation language.
type Lang string

const (
	PT Lang = "pt-BR"
	EN Lang = "en"
)

// langs is every language of the catalog, in the order alternations are
// built. PT stays first: it is the default and its forms predate the catalog.
var langs = []Lang{PT, EN}

// Langs returns the languages of the catalog.
func Langs() []Lang { return append([]Lang(nil), langs...) }

// layout is how forgiving the recognizers are with a language's forms.
type layout int

const (
	// strict is every language added after Portuguese, and the zero value on
	// purpose: its words are everyday prose (Bar, Round, win, tie), so a form
	// must look like a protocol line to count.
	strict layout = iota
	// loose is Portuguese: the forms as they matched before the catalog —
	// any case, a free qualifier before the bar's colon, an outcome word
	// anywhere in a round. Its words (Barra, Rodada, vitória) rarely open a
	// line by accident, and documents already rely on the looseness.
	loose
)

// layouts declares each language's layout; a language missing here fails
// TestCatalog_Complete.
var layouts = map[Lang]layout{PT: loose, EN: strict}

// ErrUnknownLang reports a language outside the catalog.
var ErrUnknownLang = errors.New("unknown documentation language")

// Parse reads a stored language value. Empty is PT: every project created
// before the value existed is Portuguese.
func Parse(s string) (Lang, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return PT, nil
	}
	for _, l := range langs {
		if strings.EqualFold(s, string(l)) { // "EN" and "pt-br" are what people type
			return l, nil
		}
	}
	return "", fmt.Errorf("%w: %q (want one of: %s)", ErrUnknownLang, s, joinLangs())
}

func joinLangs() string {
	names := make([]string, len(langs))
	for i, l := range langs {
		names[i] = string(l)
	}
	return strings.Join(names, ", ")
}

// Kind is a templated document kind.
type Kind int

const (
	Spec Kind = iota
	Plan
	Result
	Decision
	Runbook
	Bug // the three-field correction report (T-0006)
	Research // a research record: how it was searched, what it found, what it did not (F-0548)
)

// Positions, in their templates, of the sections a reader looks for by role.
const (
	specProblem      = 0 // where feature new seeds the context
	specCriteria     = 1 // its numbered items are the acceptance contract
	planOrder        = 2 // the plan's order, which the critic's bundle leaves out
	resultOutcome    = 0 // what the delivery ships
	resultDebts      = 2 // what the delivery left open
	resultLearnings  = 3 // what the delivery taught
	specVerification = 4 // where the bar and the judge's question live
	resultGauntlet   = 4 // the loop's record
)

// ProblemHeadings returns the heading of the spec's problem section in every
// language of the catalog.
func ProblemHeadings() []string {
	out := make([]string, len(langs))
	for i, l := range langs {
		out[i] = sections[Spec][l][specProblem]
	}
	return out
}

// IsResultSection reports whether heading opens the result section that says
// what the delivery ships, in any language.
func IsResultSection(heading string) bool { return IsSection(Result, resultOutcome, heading) }

// IsDebtsSection reports whether heading opens the result section that lists
// what the delivery left open, in any language.
func IsDebtsSection(heading string) bool { return IsSection(Result, resultDebts, heading) }

// IsLearningsSection reports whether heading opens the result section that
// records what the delivery taught, in any language.
func IsLearningsSection(heading string) bool { return IsSection(Result, resultLearnings, heading) }

// IsGauntletSection reports whether heading opens the result's Gauntlet
// section, in any language.
func IsGauntletSection(heading string) bool { return IsSection(Result, resultGauntlet, heading) }

// IsVerificationSection reports whether heading opens the spec section that
// carries the Gauntlet bar and the judge's question, in any language.
func IsVerificationSection(heading string) bool { return IsSection(Spec, specVerification, heading) }

// IsOrderSection reports whether heading opens the plan's order section, in any
// language.
func IsOrderSection(heading string) bool { return IsSection(Plan, planOrder, heading) }

// IsCriteriaSection reports whether heading opens the spec section whose
// numbered items are the acceptance contract, in any language.
func IsCriteriaSection(heading string) bool { return IsSection(Spec, specCriteria, heading) }

// IsBugSection reports whether heading is one of the three sections of the
// bug report, in any language.
func IsBugSection(heading string) bool {
	for i := range sections[Bug][PT] {
		if IsSection(Bug, i, heading) {
			return true
		}
	}
	return false
}

// IsBugReportSection reports whether heading is the bug report's own
// "expected × actual" section, in any language: the one no other card has.
func IsBugReportSection(heading string) bool { return IsSection(Bug, 2, heading) }

// sections holds, per kind and language, the canonical level-2 headings in
// template order. Every language lists the same sections in the same order.
var sections = map[Kind]map[Lang][]string{
	Spec: {
		PT: {"Problema", "Objetivo e critérios de aceitação", "Decisões do design", "Desenho", "Verificação", "Execução recomendada (agente)", "Fora de escopo"},
		EN: {"Problem", "Goal and acceptance criteria", "Design decisions", "Design", "Verification", "Recommended execution (agent)", "Out of scope"},
	},
	Plan: {
		PT: {"Regras que valem aqui", "Armadilhas", "Ordem"},
		EN: {"Rules that apply here", "Traps", "Order"},
	},
	Result: {
		PT: {"Resultado", "Aceitação", "Débitos e follow-ups", "Aprendizados e desvios", "Gauntlet"},
		EN: {"Result", "Acceptance", "Debts and follow-ups", "Learnings and deviations", "Gauntlet"},
	},
	Decision: {
		PT: {"Contexto", "Decisão", "Consequências", "Alternativas consideradas", "Implementação e relações"},
		EN: {"Context", "Decision", "Consequences", "Alternatives considered", "Implementation and relations"},
	},
	Bug: {
		PT: {"Contexto", "Como reproduzir", "Esperado × obtido"},
		EN: {"Context", "Steps to reproduce", "Expected × actual"},
	},
	Research: {
		PT: {"Método", "Achados", "Lacunas"},
		EN: {"Method", "Findings", "Gaps"},
	},
	Runbook: {
		PT: {"Quando usar", "Pré-requisitos", "Procedimento", "Verificação", "Rollback e troubleshooting"},
		EN: {"When to use", "Prerequisites", "Procedure", "Verification", "Rollback and troubleshooting"},
	},
}

// legacyPlan are the headings of the plan template before F-0803. Plans written
// on it stay in the backend, and the critic's bundle reads them as before.
var legacyPlan = map[Lang][]string{
	PT: {"Estratégia", "Sequência de tarefas", "Dependências e ordem", "Riscos e rollback", "Restrições para o agente", "Definição de pronto"},
	EN: {"Strategy", "Task sequence", "Dependencies and order", "Risks and rollback", "Constraints for the agent", "Definition of done"},
}

// LegacyPlanSections returns the headings of the old plan template in language
// l, in template order.
func LegacyPlanSections(l Lang) []string {
	list, ok := legacyPlan[l]
	if !ok {
		list = legacyPlan[PT]
	}
	return append([]string(nil), list...)
}

// Sections returns the canonical headings of kind k in language l, in
// template order. A language outside the catalog reads as PT.
func Sections(k Kind, l Lang) []string {
	list, ok := sections[k][l]
	if !ok {
		list = sections[k][PT]
	}
	return append([]string(nil), list...)
}

// Section returns the heading of kind k in language l that is called name in
// English — the key a prompt builder uses, so no code depends on a position in
// the template. An English name the catalog does not have is a programmer
// error: it panics, and every builder runs under the prompt guard.
func Section(k Kind, name string, l Lang) string {
	for i, en := range sections[k][EN] {
		if en == name {
			return Sections(k, l)[i]
		}
	}
	panic("doclang: no " + name + " section in the template")
}

// Missing returns the sections of kind k that appear under none of their
// headings in present, named in language l. A section counts as present under
// any language's heading, so a document mixing languages is complete. Case
// and surrounding space are ignored, as IsSection does: both readers of a
// heading agree on what the same heading is.
func Missing(k Kind, present map[string]bool, l Lang) []string {
	has := make(map[string]bool, len(present))
	for h, ok := range present {
		if ok {
			has[strings.ToLower(strings.TrimSpace(h))] = true
		}
	}
	var missing []string
	names := Sections(k, l)
	for i := range names {
		found := false
		for _, lang := range langs {
			found = found || has[strings.ToLower(sections[k][lang][i])]
		}
		if !found {
			missing = append(missing, names[i])
		}
	}
	return missing
}

// IsSection reports whether heading is section i of kind k in any language,
// ignoring case and surrounding space.
func IsSection(k Kind, i int, heading string) bool {
	h := strings.TrimSpace(heading)
	for _, lang := range langs {
		if strings.EqualFold(h, sections[k][lang][i]) {
			return true
		}
	}
	return false
}

// Term is a word of the bar/Gauntlet protocol that authors write and readers
// match.
type Term int

const (
	// BarLabel opens the bar line: "Barra: <reference>".
	BarLabel Term = iota
	// NotApplicable and Waived are the two exemption forms after the label.
	// WaivedOpen is how a waiver starts: a value that opens with it is read as
	// an attempted waiver, and refused when the rest of the form is missing.
	NotApplicable
	Waived
	WaivedOpen
	// CriticOnly is the bar form that asks for the critic and no judge
	// (F-0772).
	CriticOnly
	// Inherited is the bar form only a task declares (T-0007): "herdada de
	// <id do pai>" — the parent's named bar and Gauntlet round cover it.
	Inherited
	// MethodLabel and ExitLabel open the two header lines under the bar.
	MethodLabel
	ExitLabel
	// Round anchors a Gauntlet round: "Rodada 2 — …".
	Round
	// PrepNote is how a note about a round starts, so it is not read as one:
	// "Preparação da rodada 2" (F-0649). Shown in messages only.
	PrepNote
	// CriticFindings opens the critic's line.
	CriticFindings
	// The words of the critic line cerne assembles from the passes (F-0593):
	// "22 graves em 14 passadas (…) — corrigidos 21 (…); refutados 1 (…);
	// aceitos como limite 0".
	Major
	Majors
	Pass
	Passes
	Within
	Fixed
	Refuted
	AcceptedLimit
	// Minors opens the part of the line about them; NoRecord and NoRecordFor
	// stand for the passes recorded without them (F-0788).
	Minors
	NoRecord
	NoRecordFor
	// Win, Loss and Tie are the outcome of a round.
	Win
	Loss
	Tie
	// VerdictLabel is the label of the judge's fixed last line, and TieLetter
	// its value for a tie ("VEREDITO: EMPATE"); the other values are A and B.
	VerdictLabel
	TieLetter
	// OutcomeLabel is a label that may precede an outcome on its own line.
	OutcomeLabel
	// Criterion and Criteria cite acceptance criteria in a result.
	Criterion
	Criteria
	// RangeTo, ListAnd and ListOr join the numbers of a plural citation:
	// "critérios 2 a 4", "criteria 1, 3 and 5".
	RangeTo
	ListAnd
	ListOr
	// Unmet marks an acceptance criterion the delivery did not meet.
	Unmet
	// EvidenceLabel, IfLabel and NextStepLabel open the sections of a
	// handoff document (F-0368): "Evidência:", "Se:", "Próximo passo:".
	EvidenceLabel
	IfLabel
	NextStepLabel
	// LogLabel opens the work log entries a handoff carries (F-0397).
	LogLabel
	// JudgeQuestionLabel opens the line under the bar that holds the question
	// the blind judge answers (F-0381).
	JudgeQuestionLabel
	// AlternativeStandard follows a "not applicable" bar: "— padrão alternativo: <test>".
	AlternativeStandard
	// WhereElseLabel names the list of the spec's Design section: the other
	// places the change reaches (F-0796).
	WhereElseLabel
	// The forms of the Backlog chat (F-0447): the mark that closes the
	// recommended option of a question card, the three origins a decision
	// recorded in the spec carries, and the lines the interview protocol has
	// the analyst write or the user say.
	Recommended
	OriginAccepted
	OriginOther
	OriginFree
	Assumed
	TreeProgress
	ProposeNow
	// SourceLabel opens the line of a runbook of the dreaming that links what
	// it came from (F-0734): "Origem: [[N-0001]]".
	SourceLabel
	// PromotedRule opens the one line a note keeps once its rule moved to a
	// linked base (F-0767).
	PromotedRule
	numTerms
)

// form is one term in one language: re, the regular-expression fragment the
// recognizers compile, and text, the literal words shown to an author in a
// message (only the terms a message names carry one).
type form struct{ re, text string }

// terms is the vocabulary. The Portuguese fragments tolerate precomposed and
// decomposed accents (a paste from macOS arrives decomposed) and the
// unaccented spelling.
var terms = map[Term]map[Lang]form{
	BarLabel:            {PT: {`Barra`, "Barra"}, EN: {`Bar`, "Bar"}},
	NotApplicable:       {PT: {`n(?:ã|a\x{0303}|a)o[\s-]+aplic(?:á|a\x{0301}|a)vel`, "não aplicável"}, EN: {`not[\s-]+applicable`, "not applicable"}},
	Waived:              {PT: {`dispensada\s+por\s+decis(?:ã|a\x{0303}|a)o\s+humana`, "dispensada por decisão humana"}, EN: {`waived\s+by\s+human\s+decision`, "waived by human decision"}},
	WaivedOpen:          {PT: {re: `dispensada`}, EN: {re: `waived\s+by\b`}},
	CriticOnly:          {PT: {`(?:s(?:ó|o\x{0301}|o)|apenas)[\s-]+o[\s-]+cr(?:í|i\x{0301}|i)tico`, "só o crítico"}, EN: {`critic[\s-]+only`, "critic only"}},
	Inherited:           {PT: {`herdad[ao]\s+de`, "herdada de"}, EN: {`inherited\s+from`, "inherited from"}},
	MethodLabel:         {PT: {`M(?:é|e\x{0301}|e)todo`, "Método"}, EN: {`Method`, "Method"}},
	ExitLabel:           {PT: {`Sa(?:í|i\x{0301}|i)da`, "Saída"}, EN: {`Exit`, "Exit"}},
	Round:               {PT: {`Rodada`, "Rodada"}, EN: {`Round`, "Round"}},
	PrepNote:            {PT: {`Prepara(?:ç|c\x{0327}|c)(?:ã|a\x{0303}|a)o\s+da\s+rodada`, "Preparação da rodada"}, EN: {`Preparation\s+of\s+round`, "Preparation of round"}},
	CriticFindings:      {PT: {`Achados? do cr(?:í|i\x{0301}|i)tico`, "Achados do crítico"}, EN: {`Critic(?:['’]s)? findings?`, "Critic findings"}},
	Major:               {PT: {`grave`, "grave"}, EN: {`major`, "major"}},
	Majors:              {PT: {`graves`, "graves"}, EN: {`majors`, "majors"}},
	Pass:                {PT: {`passada`, "passada"}, EN: {`pass`, "pass"}},
	Passes:              {PT: {`passadas`, "passadas"}, EN: {`passes`, "passes"}},
	Within:              {PT: {`em`, "em"}, EN: {`in`, "in"}},
	Fixed:               {PT: {`corrigidos`, "corrigidos"}, EN: {`fixed`, "fixed"}},
	Refuted:             {PT: {`refutados`, "refutados"}, EN: {`refuted`, "refuted"}},
	AcceptedLimit:       {PT: {`aceitos\s+como\s+limite`, "aceitos como limite"}, EN: {`accepted\s+as\s+a\s+limit`, "accepted as a limit"}},
	Minors:              {PT: {`menores`, "menores"}, EN: {`minors`, "minors"}},
	NoRecord:            {PT: {`sem\s+registro`, "sem registro"}, EN: {`no\s+record`, "no record"}},
	NoRecordFor:         {PT: {`sem\s+registro\s+em`, "sem registro em"}, EN: {`no\s+record\s+for`, "no record for"}},
	Win:                 {PT: {`vit(?:ó|o\x{0301}|o)ria`, "vitória"}, EN: {`win`, "win"}},
	Loss:                {PT: {`derrota`, "derrota"}, EN: {`loss`, "loss"}},
	Tie:                 {PT: {`empate`, "empate"}, EN: {`tie`, "tie"}},
	VerdictLabel:        {PT: {re: `veredito`}, EN: {re: `verdict`}},
	TieLetter:           {PT: {re: `EMPATE`}, EN: {re: `TIE`}},
	OutcomeLabel:        {PT: {re: `veredito|resultado`}, EN: {re: `verdict|result|outcome`}},
	Criterion:           {PT: {`crit(?:é|e\x{0301}|e)rio`, "critério"}, EN: {`criterion`, "criterion"}},
	Criteria:            {PT: {re: `crit(?:é|e\x{0301}|e)rios`}, EN: {re: `criteria`}},
	RangeTo:             {PT: {re: `a`}, EN: {re: `to`}},
	ListAnd:             {PT: {re: `e`}, EN: {re: `and`}},
	ListOr:              {PT: {re: `ou`}, EN: {re: `or`}},
	Unmet:               {PT: {`PENDENTE`, "PENDENTE"}, EN: {`UNMET`, "UNMET"}},
	EvidenceLabel:       {PT: {`Evid(?:ê|e\x{0302}|e)ncia`, "Evidência"}, EN: {`Evidence`, "Evidence"}},
	IfLabel:             {PT: {`Se`, "Se"}, EN: {`If`, "If"}},
	NextStepLabel:       {PT: {`Pr(?:ó|o\x{0301}|o)ximo passo`, "Próximo passo"}, EN: {`Next step`, "Next step"}},
	LogLabel:            {PT: {`Di(?:á|a\x{0301}|a)rio de decis(?:õ|o\x{0303}|o)es`, "Diário de decisões"}, EN: {`Decision log`, "Decision log"}},
	JudgeQuestionLabel:  {PT: {`Pergunta ao juiz`, "Pergunta ao juiz"}, EN: {`Question for the judge`, "Question for the judge"}},
	Recommended:         {PT: {`recomendada`, "recomendada"}, EN: {`recommended`, "recommended"}},
	OriginAccepted:      {PT: {`recomenda(?:ç|c)(?:ã|a)o aceita`, "recomendação aceita"}, EN: {`recommendation accepted`, "recommendation accepted"}},
	OriginOther:         {PT: {`outra op(?:ç|c)(?:ã|a)o`, "outra opção"}, EN: {`other option`, "other option"}},
	OriginFree:          {PT: {`resposta livre do usu(?:á|a)rio`, "resposta livre do usuário"}, EN: {`user's free answer`, "user's free answer"}},
	Assumed:             {PT: {`Assumi`, "Assumi:"}, EN: {`Assumed`, "Assumed:"}},
	TreeProgress:        {PT: {`[ÁA]rvore`, "Árvore: <n> resolvidas · <n> abertas · <n> suposições"}, EN: {`Tree`, "Tree: <n> resolved · <n> open · <n> assumptions"}},
	ProposeNow:          {PT: {`prop(?:õ|o)e j(?:á|a)`, "propõe já"}, EN: {`propose now`, "propose now"}},
	SourceLabel:         {PT: {`Origem`, "Origem"}, EN: {`Source`, "Source"}},
	PromotedRule:        {PT: {`Esta\s+regra\s+agora\s+está\s+em`, "Esta regra agora está em"}, EN: {`This\s+rule\s+now\s+lives\s+in`, "This rule now lives in"}},
	WhereElseLabel:      {PT: {`Onde mais aparece`, "Onde mais aparece"}, EN: {`Where else it shows`, "Where else it shows"}},
	AlternativeStandard: {PT: {`padr(?:ã|a\x{0303}|a)o alternativo`, "padrão alternativo"}, EN: {`alternative standard`, "alternative standard"}},
}

// in is term t as a regular-expression fragment in language l.
func in(t Term, l Lang) string {
	return `(?:` + terms[t][l].re + `)`
}

// alt is term t as an alternation over every language of the catalog.
func alt(t Term) string {
	parts := make([]string, len(langs))
	for i, l := range langs {
		parts[i] = terms[t][l].re
	}
	return `(?:` + strings.Join(parts, `|`) + `)`
}

var termRes = func() map[Term]*regexp.Regexp {
	m := make(map[Term]*regexp.Regexp, numTerms)
	for t := Term(0); t < numTerms; t++ {
		m[t] = regexp.MustCompile(`(?i)^` + alt(t) + `$`)
	}
	return m
}()

// Is reports whether word is term t in any language, ignoring case and
// surrounding space: how a reader classifies a word a recognizer returned.
func Is(t Term, word string) bool {
	return termRes[t].MatchString(strings.TrimSpace(word))
}

// Display returns term t as written for an author in language l.
func Display(t Term, l Lang) string { return terms[t][l].text }
