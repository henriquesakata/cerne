package domain

import (
	"errors"
	"regexp"
	"strings"
)

// DocSet reports which lifecycle documents exist for a feature.
type DocSet struct {
	HasSpec, HasPlan, HasResult bool
	// PlanWaived says the card owes no plan: it is light (F-0779) or [gates]
	// plan frees it (F-0797). The domain reads no document and no
	// configuration: whoever fills the set informs it.
	PlanWaived bool
}

// NeedsPlan reports whether the start of card id charges a plan: a task or a
// bug never does (F-0203, T-0006), nor a card the caller says is waived.
func NeedsPlan(id string, waived bool) bool {
	return !waived && !strings.HasPrefix(id, "T-") && !strings.HasPrefix(id, "B-")
}

var (
	ErrGateSpecRequired   = errors.New("spec document required")
	ErrGatePlanRequired   = errors.New("plan document required")
	ErrGateResultRequired = errors.New("result document required")
)

// IsBugID reports that id is a bug card (B-), one kind of the feature family.
func IsBugID(id string) bool { return strings.HasPrefix(id, "B-") }

// IsFeatureID reports whether id names a feature-shaped entity: a legacy
// feature (F-), a declared epic (E-), a task (T-) or a bug report (B-, T-0006).
// All four share the
// feature FSM, store and documents (F-0203).
func IsFeatureID(id string) bool {
	for _, p := range featurePrefixes {
		if strings.HasPrefix(id, p+"-") {
			return true
		}
	}
	return false
}

// featurePrefixes is the one list of the feature family's id prefixes (B-0021).
// Every other place that recognizes feature ids asks IsFeatureID or builds its
// pattern from FeatureIDPrefix; a test fails on a hand-written copy.
var featurePrefixes = []string{"F", "E", "T", "B"}

// FeatureIDPrefix is a regexp group matching one feature-family prefix letter
// ("(?:F|E|T|B)"), derived from the same list as IsFeatureID. Callers add the
// dash, digits and boundaries (and (?i) when they need case-insensitivity).
func FeatureIDPrefix() string {
	return "(?:" + strings.Join(featurePrefixes, "|") + ")"
}

// FeaturePrefixesText lists the feature-family prefixes — every kind of card
// the board shows — for a message or help text: "F-, E-, T-, B-".
func FeaturePrefixesText() string {
	return strings.Join(featurePrefixes, "-, ") + "-"
}

// IsEpicID reports whether id names an epic (E-): a container of features, not
// a unit of work, so cost attribution does not take a mention of one as other
// work.
func IsEpicID(id string) bool {
	return strings.HasPrefix(id, "E-")
}

// IsTaskID reports whether id is a task.
func IsTaskID(id string) bool {
	return strings.HasPrefix(id, "T-")
}

// CheckGate verifies the document required by action exists in docs.
//
// Gates are per-action: each action checks only its own required document.
// Cumulative document state is enforced by the state machine itself —
// reaching complete requires having passed the approve and start gates —
// not by CheckGate.
//
// The only rule that depends on the card is NeedsPlan, the start's. Nothing
// else ever derives from the prefix; epic behavior stays structural.
func CheckGate(id string, action Action, docs DocSet) error {
	switch action {
	case ActionApprove:
		if !docs.HasSpec {
			return ErrGateSpecRequired
		}
	case ActionStart:
		if !docs.HasPlan && NeedsPlan(id, docs.PlanWaived) {
			return ErrGatePlanRequired
		}
	case ActionComplete:
		if !docs.HasResult {
			return ErrGateResultRequired
		}
	}
	return nil
}

// spokenID is a card id as a phone writes it: dictation drops the hyphen or
// puts a space in its place (F-0832). W- is the card the feature family lacks.
var spokenID = regexp.MustCompile(`(?i)^(` + FeatureIDPrefix() + `|W)[- ]?([0-9]{4})$`)

// SpokenCardID is s as a card id, when s is nothing but one.
func SpokenCardID(s string) (id string, ok bool) {
	m := spokenID.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return strings.ToUpper(m[1]) + "-" + m[2], true
}
