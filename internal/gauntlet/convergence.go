package gauntlet

const (
	convergeWindow    = 3 // passes read
	convergeMaxMajors = 1 // majors each of them may have found
)

// PassMajors is the number of a critic pass and the majors it found.
type PassMajors struct {
	N      int `json:"pass"`
	Majors int `json:"majors"`
}

// Converging reports (F-0595) whether the critic converges after the judge's
// win: verdict (as lint.GauntletVerdict names it) is win or tie and each of
// the last three passes, given in pass order, found at most one major. It
// returns those three passes. Minors never count.
func Converging(passes []PassMajors, verdict string) ([]PassMajors, bool) {
	if (verdict != "win" && verdict != "tie") || len(passes) < convergeWindow {
		return nil, false
	}
	last := passes[len(passes)-convergeWindow:]
	for _, p := range last {
		if p.Majors > convergeMaxMajors {
			return nil, false
		}
	}
	return last, true
}
