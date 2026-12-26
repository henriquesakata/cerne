package doclang

import (
	"fmt"
	"strings"
)

// DreamWorkTitle is the title of the work a dreaming pass opens for itself
// (F-0731), over the notes or over the sessions.
func DreamWorkTitle(l Lang, notes bool) string {
	t := map[Lang][2]string{
		PT: {"Dreaming: passada pelas sessões", "Dreaming: revisão das notas"},
		EN: {"Dreaming: pass over the sessions", "Dreaming: review of the notes"},
	}[l]
	if notes {
		return t[1]
	}
	return t[0]
}

// DreamCheck is what the card of a check accepted from the dreaming says
// (F-0736): the note, its words that state the rule, and the check.
type DreamCheck struct {
	Note, Quote, Rule, How, Where, Message, Passes, Fails string
	Warns                                                 bool   // it says Message and lets go on
	Limits                                                string // what it does not catch and its false alarms
}

// dreamCheckText is the card in each language. %[n]s are the note, its words,
// the rule, how, where, the message and the cases that fail and that pass.
var dreamCheckText = map[Lang]struct {
	level, how, bar                                            string
	problem, passing, failing, decisions, limits, agent, scope string
	refuses, warns                                             struct{ goal, design, verification string }
}{
	PT: {
		level: "**Nível:** leve",
		bar:   "Barra: não aplicável (os casos do Desenho provam a verificação) — padrão alternativo: um teste com cada caso do Desenho, vermelho antes da verificação e verde depois",
		how:   "test=teste,lint=regra de lint,hook=gancho",
		problem: "Esta regra só existe no texto da nota [[%[1]s]], e vale quando o agente a lê na hora certa. A nota diz:\n\n> %[2]s\n\n" +
			"Este card saiu da revisão das notas (cerne dream --notes), aceita por uma pessoa.",
		passing:   "Casos que passam:",
		failing:   "Casos que falham:",
		decisions: "A nota [[%[1]s]] continua ativa até este card ficar pronto: até lá é ela que protege a regra. A marca só passa a valer quando outro agente tenta quebrar a regra, com o pedido de `cerne note check %[1]s`.",
		limits:    "O que ela não pega e os alarmes falsos:",
		agent:     "Um agente, modelo leve.",
		scope:     "Aposentar a nota: a passada seguinte de 'cerne dream --notes' a propõe quando este card estiver pronto.",
		refuses: struct{ goal, design, verification string }{
			goal: "Uma verificação confere, antes do push: %[3]s\n\n" +
				"1. A verificação recusa cada caso que falha (%[7]s), mostrado em Desenho, e diz a quem errou: %[6]s\n" +
				"2. A verificação deixa passar cada caso que passa (%[8]s), mostrado em Desenho.\n" +
				"3. A verificação roda e falha antes do push.\n4. A verificação DEVE levar, numa linha de comentário ao lado dela, a marca `cerne:enforces %[1]s`, e a mensagem DEVE citar %[1]s.",
			design:       "Tipo: %[4]s. Onde: `%[5]s`.\n\nMensagem da falha: %[6]s",
			verification: "Os casos do Desenho: os que falham recusados com a mensagem, os que passam aceitos.",
		},
		warns: struct{ goal, design, verification string }{
			goal: "Uma verificação confere, antes do push: %[3]s\n\n" +
				"1. A verificação avisa, sem recusar, em cada caso que falha (%[7]s), mostrado em Desenho, e diz: %[6]s\n" +
				"2. A verificação não avisa em cada caso que passa (%[8]s), mostrado em Desenho.\n" +
				"3. A verificação roda e avisa antes do push.\n4. A verificação DEVE levar, numa linha de comentário ao lado dela, a marca `cerne:enforces %[1]s`, e a mensagem DEVE citar %[1]s.",
			design:       "Tipo: %[4]s. Onde: `%[5]s`. Avisa e deixa seguir, sem recusar.\n\nMensagem do aviso: %[6]s",
			verification: "Os casos do Desenho: os que falham avisados com a mensagem, os que passam sem aviso.",
		},
	},
	EN: {
		level: "**Level:** light",
		bar:   "Bar: not applicable (the cases under Design prove the check) — alternative standard: a test with each case under Design, red before the check and green after",
		how:   "test=test,lint=lint rule,hook=hook",
		problem: "This rule only exists in the text of the note [[%[1]s]], and holds when an agent reads it in time. The note says:\n\n> %[2]s\n\n" +
			"This card came from the review of the notes (cerne dream --notes), accepted by a person.",
		passing:   "Cases that pass:",
		failing:   "Cases that fail:",
		decisions: "The note [[%[1]s]] stays active until this card is done: until then it is what protects the rule. The mark only counts once another agent tries to break the rule, with the request of `cerne note check %[1]s`.",
		limits:    "What it does not catch and its false alarms:",
		agent:     "One agent, a light model.",
		scope:     "Retiring the note: the next pass of 'cerne dream --notes' proposes it once this card is done.",
		refuses: struct{ goal, design, verification string }{
			goal: "A check confirms, before the push: %[3]s\n\n" +
				"1. The check refuses each case that fails (%[7]s), shown under Design, and says to whoever broke the rule: %[6]s\n" +
				"2. The check lets each case that passes (%[8]s), shown under Design, go through.\n" +
				"3. The check runs and fails before the push.\n4. The check carries, on a comment line next to it, the mark `cerne:enforces %[1]s`, and the message cites %[1]s.",
			design:       "Kind: %[4]s. Where: `%[5]s`.\n\nMessage on a failure: %[6]s",
			verification: "The cases under Design: the failing ones refused with the message, the passing ones let through.",
		},
		warns: struct{ goal, design, verification string }{
			goal: "A check confirms, before the push: %[3]s\n\n" +
				"1. The check warns, without refusing, on each case that fails (%[7]s), shown under Design, and says: %[6]s\n" +
				"2. The check does not warn on each case that passes (%[8]s), shown under Design.\n" +
				"3. The check runs and warns before the push.\n4. The check carries, on a comment line next to it, the mark `cerne:enforces %[1]s`, and the message cites %[1]s.",
			design:       "Kind: %[4]s. Where: `%[5]s`. It warns and lets the work go on, it does not refuse.\n\nMessage of the warning: %[6]s",
			verification: "The cases under Design: the failing ones warned with the message, the passing ones without a warning.",
		},
	},
}

// dreamCheckCases shows each case of text as one of its own, and returns the
// labels the criteria cite them by. A comment line heads the cases below it
// and has no label.
func dreamCheckCases(prefix, text string) (shown, labels string) {
	var blocks, names []string
	for _, g := range DreamExampleGroups(text) {
		if g.Head != "" {
			blocks = append(blocks, fenced(g.Head))
		}
		for _, c := range g.Cases {
			name := fmt.Sprintf("%s%d", prefix, len(names)+1)
			names = append(names, name)
			blocks = append(blocks, "**"+name+"**\n"+fenced(c))
		}
	}
	return strings.Join(blocks, "\n\n"), strings.Join(names, ", ")
}

// fenced is text in a code block no line of it can close.
func fenced(text string) string {
	f := "```"
	for strings.Contains(text, f) {
		f += "`"
	}
	return f + "\n" + text + "\n" + f
}

// DreamCheckCard is the spec of the card a "check" proposal opens, in l.
func DreamCheckCard(l Lang, c DreamCheck) string {
	t, ok := dreamCheckText[l]
	if !ok {
		t, l = dreamCheckText[PT], PT
	}
	how := c.How
	for _, pair := range strings.Split(t.how, ",") {
		if k, name, _ := strings.Cut(pair, "="); k == c.How {
			how = name
		}
	}
	v := t.refuses
	if c.Warns {
		v = t.warns
	}
	passes, pass := dreamCheckCases("P", c.Passes)
	fails, fail := dreamCheckCases("F", c.Fails)
	// Each format names its arguments by index: fmt ignores the ones it leaves out.
	fill := func(format string) string {
		return fmt.Sprintf(format, c.Note, c.Quote, c.Rule, how, c.Where, c.Message, fail, pass)
	}
	// The examples stay out of the criteria: a numbered line or a heading in
	// one would be read as the card's own.
	design := fill(v.design) + "\n\n" + t.passing + "\n\n" + passes + "\n\n" + t.failing + "\n\n" + fails
	if c.Limits != "" {
		design += "\n\n" + t.limits + " " + c.Limits
	}
	bodies := []string{fill(t.problem), fill(v.goal), fill(t.decisions), design, v.verification + "\n\n" + t.bar, t.agent, t.scope}
	out := t.level + "\n"
	for i, h := range Sections(Spec, l) {
		out += "\n## " + h + "\n" + bodies[i] + "\n"
	}
	return out
}
