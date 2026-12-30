package app

import "github.com/henriquesakata/cerne/internal/doclang"

// SpecContentRule is what a prompt that writes a spec asks of its content
// (F-0796), the same the template asks: shared by the Backlog chat and
// 'spec draft'.
func SpecContentRule(l doclang.Lang) string {
	h := func(name string) string { return `"` + doclang.Section(doclang.Spec, name, l) + `"` }
	return "What goes into the spec: before writing a sentence, ask two questions: would the agent find this by reading the code? Would it go looking for it? When both answers are yes, leave it out. " +
		"The demand and the acceptance criteria always go in; another section where nothing passes the two questions gets only \"N/A\" (a quality-bar line the protocol asks for always goes in). " +
		h("Problem") + ": the pain today (what is missing or broken), for whom and why now, anchored in real code (file.go:line) with one or two proofs when possible, not a map of the code. " +
		h("Design") + ": say how it is built (the technical approach, and explicit contracts between the parts: command, format, event, on-screen text, signatures, schemas), then a short list \"" + doclang.Display(doclang.WhereElseLabel, l) + "\": the other places the change reaches, found by searching (texts, warnings, screens, readers of the same data, test data); do not list the files to edit. " +
		h("Verification") + ": the focused test commands and only what is hard to prove or manual; no list of one test per criterion, the mark in the test already links them. " +
		h("Recommended execution (agent)") + ": one line, the suggested model capability (generic vocabulary, consistent with the Level) and effort; add the order of the work only when it matters, never a placeholder."
}
