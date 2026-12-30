package doclang

// The header an agent's spec review round is written under (F-0785). The stamp
// line below it is fixed in every language and is not here.

// SpecReviewTitle is the heading of the round's file.
func SpecReviewTitle(l Lang) string {
	if l == EN {
		return "Spec review"
	}
	return "Revisão da spec"
}

// SpecReviewPreamble says what the file is.
func SpecReviewPreamble(l Lang) string {
	if l == EN {
		return "Round of a spec critic run by an agent, recorded with cerne spec review. The review neither approves nor rejects."
	}
	return "Rodada de um crítico de spec que um agente rodou, gravada com cerne spec review. A revisão não aprova nem reprova."
}
