package guide

// FirstWeekURL is the first-week guide that every first-use exit points to
// (E-0004, criterion 10): the init closing, the first steps of `cerne next`
// and the import closing.
const FirstWeekURL = "https://github.com/henriquesakata/cerne/blob/main/docs/first-week.md"

// FirstFeatureAsk is the example request a new user hands their agent to
// start the first feature (E-0004, criteria 1 and 4).
const FirstFeatureAsk = "Use cerne to plan <a small change you want>: register the feature and write its spec."

// InterviewAsk is the request a brand-new project hands its agent first
// (F-0580): interview the human and record what agents must know, only after
// the human's yes to what will be recorded (F-0581). It names the guide topic
// so an agent without the skill finds the protocol.
const InterviewAsk = `Use cerne to interview me about this project: ask what agents must know, show me what you will record and wait for my yes before writing (cerne guide "interview").`

// FirstNoteAsk is the example request the first steps of a knowledge project
// (F-0529) hand an agent: save what it learned as a note.
const FirstNoteAsk = "Use cerne to remember <something you learned>: save it as a note."

// KnowledgeAskLine is the fixed query line under those steps; `cerne ask`
// writes no event, so it is not a step.
const KnowledgeAskLine = `Query what the project knows: cerne ask "<question>"`

// SlimAsk is the request a new project with a long instruction file hands its
// agent (F-0722); files names each one with its size.
func SlimAsk(files string) string {
	return "Use cerne to slim " + files + `: show me what stays and where each other rule goes, and wait for my yes before changing anything (cerne guide "what stays in CLAUDE.md").`
}
