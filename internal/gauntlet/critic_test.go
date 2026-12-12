package gauntlet

import (
	"errors"
	"testing"
)

func TestCriticPassCheck(t *testing.T) { // F-0593 crit. 2
	err := CriticPass{N: 3, Majors: 2, Fixed: []string{"a"}}.Check()
	if !errors.Is(err, ErrCriticSum) {
		t.Fatalf("err = %v, want ErrCriticSum", err)
	}
	if want := "pass 3: --majors 2 but 1 dispositions (--fixed, --refuted, --limit); every major needs exactly one"; err.Error() != want {
		t.Errorf("message %q, want %q", err, want)
	}
	if err := (CriticPass{N: 1, Majors: 3, Fixed: []string{"a"}, Refuted: []string{"b"}, Limits: []string{"c"}}).Check(); err != nil {
		t.Errorf("a pass that adds up: %v", err)
	}
	if err := (CriticPass{N: 15}).Check(); err != nil {
		t.Errorf("a pass with no major: %v", err)
	}
	if err := (CriticPass{N: 0}).Check(); !errors.Is(err, ErrCriticPass) {
		t.Errorf("pass 0: err = %v, want ErrCriticPass", err)
	}
}
