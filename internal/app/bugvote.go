package app

// The second vote of the independent check (F-0802).

// bugSituation is where the recorded checks of a candidate bug leave it.
type bugSituation int

const (
	bugToCheck bugSituation = iota
	bugToComplete
	bugSecondVote
	bugToReject
	bugDisputed
)

// bugFold is the situation and what its step names.
type bugFold struct {
	at     bugSituation
	digest string // report the unsure of bugToComplete was about
	card   string // a cited card that still handles the defect
	twice  bool   // two unsure, rather than verdicts that disagree
}

// foldChecks reads the checks of a card in recorded order. handles says whether
// a card cited with --handled-by still handles the defect.
func foldChecks(checks []map[string]string, handles func(string) bool) bugFold {
	var b bugFold
	for _, c := range checks {
		cited := c["handled_by"]
		handled := c["verdict"] == verdictNotABug && cited != "" && handles(cited)
		if handled {
			b.card = cited
		}
		if b.at == bugDisputed {
			continue
		}
		voted := b.at == bugSecondVote || b.at == bugToReject
		switch c["verdict"] {
		case VerdictConfirmed:
			if voted {
				b.at = bugDisputed
			}
		case verdictNotABug:
			if handled || voted {
				b.at = bugToReject
			} else {
				b.at = bugSecondVote
			}
		case VerdictUnsure:
			if b.at == bugToCheck {
				b.at, b.digest = bugToComplete, c["digest"]
			} else {
				b.at, b.twice = bugDisputed, b.at == bugToComplete
			}
		}
	}
	return b
}
