package gauntlet

import (
	"errors"
	"fmt"
)

// Sentinels of a critic pass: each one refuses before anything is written.
var (
	ErrCriticSum  = errors.New("every major needs exactly one")
	ErrCriticPass = errors.New("--pass must be 1 or more")
)

// CriticPass is one pass of the critic over a delivery (F-0593): the number
// the tech lead gave it, the majors the critic found and the disposition of
// each major, one text per finding.
type CriticPass struct {
	N, Majors              int
	Fixed, Refuted, Limits []string
}

// Check refuses a pass whose dispositions do not add up to its majors.
func (p CriticPass) Check() error {
	if p.N < 1 {
		return ErrCriticPass
	}
	if k := len(p.Fixed) + len(p.Refuted) + len(p.Limits); k != p.Majors {
		return fmt.Errorf("pass %d: --majors %d but %d dispositions (--fixed, --refuted, --limit); %w", p.N, p.Majors, k, ErrCriticSum)
	}
	return nil
}
