package app

import (
	"errors"
	"strings"
	"testing"
)

// F-0576 crit. 4: obvious credential shapes are not proposed, and are masked.
func TestHarvestSecretLine(t *testing.T) {
	hits := map[string]string{
		"-----BEGIN RSA PRIVATE KEY-----":                  "-----BEGIN RSA PRIVATE KEY-----",
		"-----BEGIN PRIVATE KEY-----":                      "-----BEGIN PRIVATE KEY-----",
		"use ghp_abcdefghijklmnopqrstuvwxyz0123456789 now": "use **** now",
		"gho_abcdefghijklmnopqrstuvwxyz0123456789":         "****",
		"github_pat_11ABCDEFG0abcdefghijklmnopqrstuv":      "****",
		"key sk-abcdefghijklmnopqrstuvwx1234 end":          "key **** end",
		"aws AKIAIOSFODNN7EXAMPLE":                         "aws ****",
		"slack xoxb-123456789012-abcdefghij":               "slack ****",
		"slack xoxp-123456789012-abcdefghij":               "slack ****",
		"password: hunter2hunter2":                         "password: ****",
		"DB_PASSWD=s3cr3t-value":                           "DB_PASSWD=****",
		`api_key = "abc123def456"`:                         `api_key = "****"`,
		"API-KEY: abc123def456":                            "API-KEY: ****",
		"token: ghx-not-a-known-shape":                     "token: ****",
		"secret=topsecretvalue":                            "secret=****",
	}
	for in, want := range hits {
		got, masked := secretLine("first\n" + in + "\nlast")
		if !got || masked != want {
			t.Errorf("hit %q: got %v %q, want %q", in, got, masked, want)
		}
	}
	for _, m := range []string{
		"password: <your password>", "token: ${GITHUB_TOKEN}", "token: $TOKEN", "api_key: {key}", "secret: xxxxxxxx",
		"password = ****", "the token needs repository scope", "sk-short", "ghp_short", "token: ab",
		"password:", "AKIA is a prefix", "set the api key in settings",
	} {
		if got, masked := secretLine("a\n" + m + "\nb"); got {
			t.Errorf("non-hit %q matched as %q", m, masked)
		}
	}
}

// F-0576 crit. 4: a secret item is refused like a machine path, and its body is
// masked in the listing but kept intact for a forced take.
func TestHarvestSecretItem(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, map[string]string{
		"s.md": "---\ntype: project\n---\nuse it\npassword: hunter2hunter2\n",
	})
	it := memItems(t, repoDir, cache, mem)["s.md"]
	if it.Verdict != "secret" || it.SecretLine != "password: ****" || strings.Contains(it.Body, "hunter2") {
		t.Fatalf("item = %+v", it)
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "s.md", HarvestTake{}); !errors.Is(err, ErrHarvestNotProposed) {
		t.Fatalf("take: %v", err)
	}
}
