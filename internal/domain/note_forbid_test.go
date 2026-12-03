package domain

import (
	"errors"
	"reflect"
	"testing"
)

func TestNormalizeForbid(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		term string
		want []string
		err  error
	}{
		// F-0550 crit. 1
		{"trim, blanks, case repeats, order", []string{" boleto ", "", "Boleto", "fatura"}, "Cobrança", []string{"boleto", "fatura"}, nil},
		// F-0550 crit. 3
		{"three chars", []string{"pix"}, "Cobrança", nil, ErrForbidTooShort},
		// F-0550 crit. 3
		{"four chars ok", []string{"user"}, "Cliente", []string{"user"}, nil},
		// F-0550 crit. 3
		{"equals term", []string{"cobrança"}, "Cobrança", nil, ErrForbidIsTerm},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := NormalizeForbid(c.in, c.term)
			if !errors.Is(err, c.err) {
				t.Fatalf("err = %v, want %v", err, c.err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}
