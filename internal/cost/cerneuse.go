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
	// ByCommand is every command the card ran, keyed like FailedByCommand, and
	// Total what their measured calls took and wrote; the commands that run
	// until stopped are in neither (F-0781). Unmeasured counts the calls logged
	// before the measure. Additive: an anchor stamped before them still reads.
	ByCommand  map[string]CerneCommand `json:"by_command,omitempty"`
	Total      *CerneSpent             `json:"total,omitempty"`
	Unmeasured int                     `json:"unmeasured,omitempty"`
}

// CerneCommand is one command's calls on a card; its CerneSpent is nil when
// none of them was measured, never zero.
type CerneCommand struct {
	Calls int `json:"calls"`
	*CerneSpent
}

// CerneSpent is the wall time commands took and the bytes they wrote.
type CerneSpent struct {
	Millis int64 `json:"ms"`
	Bytes  int64 `json:"bytes"`
}
