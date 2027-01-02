package domain

import "testing"

// F-0832 crit. 5: a phone's dictation writes an id without the hyphen.
func TestSpokenCardID(t *testing.T) {
	for in, want := range map[string]string{
		"F-0831": "F-0831", "F0831": "F-0831", "F 0831": "F-0831", "f0831": "F-0831", "f 0831": "F-0831",
		"e0001": "E-0001", "T 0002": "T-0002", "b-0003": "B-0003", "w0004": "W-0004",
		"F 831": "", "F831": "", "F08311": "", "F0831 F0832": "", "F0831 please": "", "F  0831": "", "F- 0831": "",
		"F_0831": "", "X-0001": "", "N-0001": "", "0831": "", "F0831.": "", "aprovar F0831": "", "F0831\nF0832": "", "": "",
	} {
		got, ok := SpokenCardID(in)
		if got != want || ok != (want != "") {
			t.Errorf("SpokenCardID(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
}
