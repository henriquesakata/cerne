package domain

import (
	"encoding/json"
	"errors"
	"strconv"
)

// EventCriticPass is the record of one pass of the critic over a card
// (F-0593); app.RecordCriticPass writes it and documents its payload.
const EventCriticPass = "gauntlet.critic_pass"

// CriticRecord is what the payload of an EventCriticPass says.
type CriticRecord struct {
	N       int
	Majors  int
	Fixed   []string
	Refuted []string
	Limits  []string
	// Minors nil is a pass with no record of them, never zero (F-0788).
	Minors       *int
	MinorFixed   []string
	MinorRefuted []string
	MinorLimits  []string
}

var errCriticMinorKeys = errors.New("minors, minor_fixed, minor_refuted and minor_limits come together")

// ParseCriticPass reads the payload of an EventCriticPass. An error is a
// record nothing can be read from: it is no recorded pass.
func ParseCriticPass(payload map[string]string) (CriticRecord, error) {
	n, errN := strconv.Atoi(payload["pass"])
	majors, errM := strconv.Atoi(payload["majors"])
	p := CriticRecord{N: n, Majors: majors}
	err := errors.Join(errN, errM, parseList(payload["fixed"], &p.Fixed),
		parseList(payload["refuted"], &p.Refuted), parseList(payload["limits"], &p.Limits))
	present := 0
	for _, k := range []string{"minors", "minor_fixed", "minor_refuted", "minor_limits"} {
		if _, ok := payload[k]; ok {
			present++
		}
	}
	switch present {
	case 0:
	case 4:
		minors, errN := strconv.Atoi(payload["minors"])
		p.Minors = &minors
		err = errors.Join(err, errN, parseList(payload["minor_fixed"], &p.MinorFixed),
			parseList(payload["minor_refuted"], &p.MinorRefuted), parseList(payload["minor_limits"], &p.MinorLimits))
	default:
		err = errors.Join(err, errCriticMinorKeys)
	}
	return p, err
}

// parseList reads a stored JSON list; a JSON null reads as none, never nil.
func parseList(raw string, l *[]string) error {
	err := json.Unmarshal([]byte(raw), l)
	if *l == nil {
		*l = []string{}
	}
	return err
}
