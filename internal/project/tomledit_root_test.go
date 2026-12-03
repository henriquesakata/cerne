package project

import (
	"errors"
	"strings"
	"testing"
)

// TestEditTOMLRoot: an empty table names a top-level key. A new key goes in
// the root block, above the first header and its comment; an existing one is
// replaced in place; removal drops only its line; set then unset gives the
// file back byte for byte; a dotted root key is refused.
// F-0551 crit. 3, F-0551 crit. 4
func TestEditTOMLRoot(t *testing.T) {
	inserted := strings.Replace(editFixture, "compile_on_push = true\n", "compile_on_push = true\npin_branch = \"main\"\n", 1)
	cases := []struct {
		name, in string
		value    any
		want     string
		errIs    error
	}{
		{"new key above the first header and its comment", editFixture, "main", inserted, nil},
		{"replace in place", inserted, "dev", strings.Replace(inserted, `"main"`, `"dev"`, 1), nil},
		{"remove drops its line", inserted, nil, editFixture, nil},
		{"no header: appended", "a = 1\n", "main", "a = 1\npin_branch = \"main\"\n", nil},
		{"empty file", "", "main", "pin_branch = \"main\"\n", nil},
		{"CRLF", crlf(editFixture), "main", crlf(inserted), nil},
		{"dotted root key refused", "pin_branch.x = 1\n", "main", "", ErrConfigLayout},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := editTOML([]byte(tc.in), "", "pin_branch", tc.value)
			if tc.errIs != nil {
				if !errors.Is(err, tc.errIs) {
					t.Fatalf("err = %v, want %v", err, tc.errIs)
				}
				return
			}
			if err != nil {
				t.Fatalf("editTOML: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	set, err := editTOML([]byte(editFixture), "", "pin_branch", "main")
	if err != nil {
		t.Fatal(err)
	}
	back, err := editTOML(set, "", "pin_branch", nil)
	if err != nil || string(back) != editFixture {
		t.Errorf("set then unset = %q, %v; want the original", back, err)
	}
}
