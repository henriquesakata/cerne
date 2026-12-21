package cost

// CerneUseLocal is CerneUse.Source for numbers read from the call and hook
// logs of the machine that stamped, not from the backend (F-0689).
const CerneUseLocal = "local-logs"

// CerneUse is the friction cerne itself caused a card (F-0689): its commands
// and how many failed, by error class and by command, and the bytes each hook
// put in the prompt. Names, counts and sizes only: never a flag, a typed word
// or a suggestion (N-0191). nil is "not measured", never zero.
type CerneUse struct {
	Calls         int            `json:"calls"`
	Failed        int            `json:"failed"`
	FailedByClass map[string]int `json:"failed_by_class,omitempty"`
	// FailedByCommand is keyed by the command path cerne recognized.
	FailedByCommand map[string]int `json:"failed_by_command,omitempty"`
	HookBytes       map[string]int `json:"hook_bytes,omitempty"`
	// Source says where the numbers come from: the logs of one machine.
	Source string `json:"source"`
	// SessionsWithoutLog counts the card's sessions with no line in either log
	// on that machine: they are in no number above, which is then partial.
	SessionsWithoutLog int `json:"sessions_without_log"`
	// NotesDelivered counts the notes delivered to the card's sessions, and
	// NotesUsed the ones a session read afterwards (F-0692). nil is not
	// measured: no delivery log on that machine, or no use line yet. Additive:
	// an anchor stamped before them still reads.
	NotesDelivered *int `json:"notes_delivered,omitempty"`
	NotesUsed      *int `json:"notes_used,omitempty"`
}
