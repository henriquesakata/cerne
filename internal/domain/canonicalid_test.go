package domain

import "testing"

// F-0765 crit. 6, 8: the canonical form of a base's id keeps the base's name,
// which is lower case by rule; every other id is upper case as before.
func TestCanonicalIDKeepsTheBaseName(t *testing.T) {
	for in, want := range map[string]string{
		"plat:n-0136":       "plat:N-0136",
		" plat:N-0136 ":     "plat:N-0136",
		"plat:outra:n-0001": "plat:outra:N-0001",
		"PLAT:n-0136":       "PLAT:N-0136",
		"Plat:N-0136":       "PLAT:N-0136",
		"card:f-0012":       "CARD:F-0012", // a reserved name is no base
		"n-0136":            "N-0136",
		"path:a.go":         "PATH:A.GO",
	} {
		if got := CanonicalID(in); got != want {
			t.Errorf("CanonicalID(%q) = %q, want %q", in, got, want)
		}
	}
}
