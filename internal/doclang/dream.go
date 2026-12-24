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
}

// dreamCheckText is the card in each language. %[n]s are the note, its words,
// the rule, how, where and the message.
var dreamCheckText = map[Lang]struct {
	level, how                                                                     string
	problem, goal, passing, failing, decisions, design, verification, agent, scope string
}{
	PT: {
		level: "**Nível:** leve",
		how:   "test=teste,lint=regra de lint,hook=gancho",
		problem: "Esta regra só existe no texto da nota [[%[1]s]], e vale quando o agente a lê na hora certa. A nota diz:\n\n> %[2]s\n\n" +
			"Este card saiu da revisão das notas (cerne dream --notes), aceita por uma pessoa.",
		goal: "Uma verificação confere, antes do push: %[3]s\n\n" +
			"1. A verificação recusa o exemplo que falha, mostrado em Desenho, e diz a quem errou: %[6]s\n" +
			"2. A verificação deixa passar o exemplo que passa, mostrado em Desenho.\n" +
			"3. A verificação roda e falha antes do push.",
		passing:      "Exemplo que passa:",
		failing:      "Exemplo que falha:",
		decisions:    "A nota [[%[1]s]] continua ativa até este card ficar pronto: até lá é ela que protege a regra.",
		design:       "Tipo: %[4]s. Onde: `%[5]s`.\n\nMensagem da falha: %[6]s",
		verification: "Os dois exemplos do Desenho, um recusado com a mensagem e o outro aceito.",
		agent:        "Um agente, modelo leve.",
		scope:        "Aposentar a nota: a passada seguinte de 'cerne dream --notes' a propõe quando este card estiver pronto.",
	},
	EN: {
		level: "**Level:** light",
		how:   "test=test,lint=lint rule,hook=hook",
		problem: "This rule only exists in the text of the note [[%[1]s]], and holds when an agent reads it in time. The note says:\n\n> %[2]s\n\n" +
			"This card came from the review of the notes (cerne dream --notes), accepted by a person.",
		goal: "A check confirms, before the push: %[3]s\n\n" +
			"1. The check refuses the example that fails, shown under Design, and says to whoever broke the rule: %[6]s\n" +
			"2. The check lets the example that passes, shown under Design, go through.\n" +
			"3. The check runs and fails before the push.",
		passing:      "Example that passes:",
		failing:      "Example that fails:",
		decisions:    "The note [[%[1]s]] stays active until this card is done: until then it is what protects the rule.",
		design:       "Kind: %[4]s. Where: `%[5]s`.\n\nMessage on a failure: %[6]s",
		verification: "The two examples under Design, one refused with the message and the other let through.",
		agent:        "One agent, a light model.",
		scope:        "Retiring the note: the next pass of 'cerne dream --notes' proposes it once this card is done.",
	},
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
	// Each format names its arguments by index: fmt ignores the ones it leaves out.
	fill := func(format string) string {
		return fmt.Sprintf(format, c.Note, c.Quote, c.Rule, how, c.Where, c.Message)
	}
	bodies := []string{
		fill(t.problem),
		fill(t.goal), fill(t.decisions),
		// The examples stay out of the criteria: a numbered line or a heading in
		// one would be read as the card's own.
		fill(t.design) + "\n\n" + t.passing + "\n\n" + fenced(c.Passes) + "\n\n" + t.failing + "\n\n" + fenced(c.Fails),
		t.verification, t.agent, t.scope,
	}
	out := t.level + "\n"
	for i, h := range Sections(Spec, l) {
		out += "\n## " + h + "\n" + bodies[i] + "\n"
	}
	return out
}
