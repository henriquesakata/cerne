package app

import "testing"

// F-0576 crit. 9: a long mixed value on a line with a credential word is masked,
// wherever in the line it sits.
func TestHarvestLongTokenNextToACredentialWord(t *testing.T) {
	hits := map[string]string{
		"the token I use is `abcd1234efgh5678ijkl9012mnop`":              "the token I use is `****`",
		"sandbox key qp_sbx_7Hd93kLmQ2vXz84TnR5pWc01 goes in the header": "sandbox key **** goes in the header",
		"Send Qp7Hd93kLmQ2vXz84TnR5pWc01 as the bearer value":            "Send **** as the bearer value",
		"a credential: Xk29fQ7aLm03ZpR58wTy1VbN.":                        "a credential: ****.",
		"senha do banco Xk29fQ7aLm03ZpR58wTy1VbN":                        "senha do banco ****",
	}
	for in, want := range hits {
		got, masked := secretLine("first\n" + in + "\nlast")
		if !got || masked != want {
			t.Errorf("hit %q: got %v %q, want %q", in, got, masked, want)
		}
	}
	for _, m := range []string{
		"the key is documented at https://example.com/docs/AbCdEfGhIjKlMnOpQr12345 today",
		"the api key lives in GITHUB_PERSONAL_ACCESS_TOKEN_VALUE",
		"key commit 4f1b2c3d4e5f60718293a4b5c6d7e8f901234567 fixed it",
		"the secret file is /etc/ssl/AbCdEfGhIjKlMnOpQrSt1234/x",
		"nothing sensitive named here: Qp7Hd93kLmQ2vXz84TnR5pWc01",
		"the token is short1234",
		"token handling lives in internal/app/noteharvest_secret_helpers.go",
		"the key name is onlyletterslettersletters",
	} {
		if got, masked := secretLine("a\n" + m + "\nb"); got {
			t.Errorf("non-hit %q matched as %q", m, masked)
		}
	}
}
