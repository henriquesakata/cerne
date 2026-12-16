package app

import (
	"strings"
	"testing"
)

// F-0618 crit. 5
func TestRedactSecrets_ShapesBecomeRedacted(t *testing.T) {
	cases := []struct{ name, in, secret string }{
		{"github classic", "export GH=ghp_abcdefghijk" + "lmnopqrstuvwxyz0123456789", "ghp_abcdefghijklmnop" + "qrstuvwxyz0123456789"},
		{"github oauth", "token gho_abcdefghijklmno" + "pqrstuvwxyz0123456789 here", "gho_abcdefghijklmnop" + "qrstuvwxyz0123456789"},
		{"github fine grained", "github_pat_11ABCDEFG0abcdefgh" + "ijkl_mnopqrstuvwxyz0123456789", "github_pat_11ABCDEFG0abcdefgh" + "ijkl_mnopqrstuvwxyz0123456789"},
		{"openai", "key sk-abcdefghij" + "klmnopqrstuvwx1234", "sk-abcdefghijkl" + "mnopqrstuvwx1234"},
		{"anthropic", "key sk-ant-api03-abcde" + "fghijklmnop_qrstuv-wxyz", "sk-ant-api03-abcdefg" + "hijklmnop_qrstuv-wxyz"},
		{"slack", "xoxb-123456789" + "0-abcdefghijkl", "xoxb-123456789" + "0-abcdefghijkl"},
		{"aws", "AKIAIOSFODNN7EX" + "AMPLE in the env", "AKIAIOSFOD" + "NN7EXAMPLE"},
		{"authorization header", "curl -H 'Authorization: " + "Bearer abc.def-ghi123456'", "abc.def-" + "ghi123456"},
		{"bearer alone", "sent Bearer zzzzz" + "zzzzzzz1234 to it", "zzzzzzzz" + "zzzz1234"},
		{"password equals", "run with passw" + "ord=hunter2 now", "hunter2"},
		{"senha equals", "senha=se" + "gredo123", "segre" + "do123"},
		{"token colon quoted", `{"token": "a` + `bcd1234efgh"}`, "abcd12" + "34efgh"},
		{"upper env name", "API_KEY=0123" + "456789abcdef", "01234567" + "89abcdef"},
		{"cli flag", "tool --password h" + "unter22 --verbose", "hunt" + "er22"},
		{"jwt", "jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWI" + "iOiIxMjM0NTY3ODkwIn0.abcdef123456", "eyJhbGciOi" + "JIUzI1NiJ9"},
		{"url userinfo", "git clone https://bot:s3cr3" + "tpass@git.example.com/x.git", "s3cr3" + "tpass"},
		{"prefixed password", "DB_PASS" + "WORD=abc", "abc"},
		{"aws secret key name", "aws_secret_access_key=wJa" + "lrXUtnFEMIK7MDENGbPxRfiCY", "wJalrXUtnFEMIK" + "7MDENGbPxRfiCY"},
		{"client secret", "client_secre" + "t=s3cretvalue", "s3cre" + "tvalue"},
		{"access token", "access_toke" + "n=tok123456", "tok1" + "23456"},
		{"secret key", "secret_key:" + " zzzzzz9999", "zzzzz" + "z9999"},
		{"short prefixed pass", "mypass=" + "hunter2", "hunter2"},
		{"slack app token", "xapp-1-A012345" + "6789-abcdefghij", "xapp-1-A012345" + "6789-abcdefghij"},
		{"slack rotated token", "xoxe.xoxp-1-abcdef" + "ghijklmnopqrstuvwx", "xoxp-1-abcdefgh" + "ijklmnopqrstuvwx"},
		{"aws temporary key", "ASIAIOSFODNN" + "7EXAMPLE here", "ASIAIOSFOD" + "NN7EXAMPLE"},
		{"gitlab token", "glpat-abcdefg" + "hij0123456789", "glpat-abcdefg" + "hij0123456789"},
		{"npm token", "npm_abcdefghijklmnop" + "qrstuvwxyz0123456789", "npm_abcdefghijklmnop" + "qrstuvwxyz0123456789"},
		{"stripe live key", "sk_live_abcdef" + "ghij0123456789", "sk_live_abcdef" + "ghij0123456789"},
		{"google api key", "AIzaSyA-abcdefghijk" + "lmnopqrstuvwxyz01234", "AIzaSyA-abcdefghijk" + "lmnopqrstuvwxyz01234"},
		{"bare token word", "use TOKEN a" + "bc123def now", "abc1" + "23def"},
		{"pem", "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBA" + "AKCAQEA\nabc\n-----END RSA PRIVATE KEY-----", "MIIEowIB" + "AAKCAQEA"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := RedactSecrets(c.in)
			if strings.Contains(got, c.secret) {
				t.Fatalf("secret survived: %q", got)
			}
			if !strings.Contains(got, "[redacted]") {
				t.Fatalf("no marker: %q", got)
			}
		})
	}
}

// F-0618 crit. 5
func TestRedactSecrets_CommonProseStays(t *testing.T) {
	for _, in := range []string{
		"the token budget is too small",
		"the password field is empty",
		"skip the sk-learn tutorial",
		"Authorization is checked by the gateway",
		"run make test and read the output",
	} {
		if got := RedactSecrets(in); got != in {
			t.Errorf("RedactSecrets(%q) = %q, want it unchanged", in, got)
		}
	}
}

// F-0618 crit. 5
func TestClipExcerpt_RedactsBeforeCutting(t *testing.T) {
	long := strings.Repeat("x", 290) + " ghp_abcdefghijklmnopqrstuvwxyz0123456789 tail"
	got := ClipExcerpt(long)
	if n := len([]rune(got)); n > 300 {
		t.Fatalf("excerpt has %d characters, want at most 300", n)
	}
	if strings.Contains(got, "ghp_") {
		t.Fatalf("a piece of the token survived the cut: %q", got[250:])
	}
	if got := ClipExcerpt(strings.Repeat("é", 400)); len([]rune(got)) != 300 {
		t.Fatalf("multibyte excerpt = %d runes, want 300", len([]rune(got)))
	}
}
