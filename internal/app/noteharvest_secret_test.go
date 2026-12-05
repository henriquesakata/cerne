package app

import (
	"errors"
	"strings"
	"testing"
)

// F-0576 crit. 4: obvious credential shapes are not proposed, and are masked.
func TestHarvestSecretLine(t *testing.T) {
	hits := map[string]string{
		"-----BEGIN RSA PRIVATE KEY-----":                                 "-----BEGIN RSA PRIVATE KEY-----",
		"-----BEGIN PRIVATE KEY-----":                                     "-----BEGIN PRIVATE KEY-----",
		"use ghp_abcdefghijklmnopqrstuvwxyz0123456789 now":                "use **** now",
		"gho_abcdefghijklmnopqrstuvwxyz0123456789":                        "****",
		"github_pat_11ABCDEFG0abcdefghijklmnopqrstuv":                     "****",
		"key sk-abcdefghijklmnopqrstuvwx1234 end":                         "key **** end",
		"aws AKIAIOSFODNN7EXAMPLE":                                        "aws ****",
		"slack xoxb-123456789012-abcdefghij":                              "slack ****",
		"slack xoxp-123456789012-abcdefghij":                              "slack ****",
		"password: hunter2hunter2":                                        "password: ****",
		"DB_PASSWD=s3cr3t-value":                                          "DB_PASSWD=****",
		`api_key = "abc123def456"`:                                        `api_key = "****"`,
		"API-KEY: abc123def456":                                           "API-KEY: ****",
		"token: ghx-not-a-known-shape":                                    "token: ****",
		"secret=topsecretvalue":                                           "secret=****",
		"glpat-abcdefghij1234567890":                                      "****",
		"sk_live_abcdefghijklmnop1234":                                    "****",
		"rk_live_abcdefghijklmnop1234":                                    "****",
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.abcdefghijklmnop.sig": "Authorization: ****",
		"postgres://bob:hunter2@db:5432/x":                                "postgres://****@db:5432/x",
		"aws_secret_access_key = wJalrXUtnFEMI/K7MDENG":                   "aws_secret_access_key = ****",
		"senha: abc12345":                                                 "senha: ****",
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
		"token: GITHUB_TOKEN", "password = os.environ.get", "token: process.env.TOKEN", "secret: ${SECRET}", "token = get_token()",
		"postgres://<user>:<pass>@host", "commit 4f1b2c3d4e5f60718293a4b5c6d7e8f901234567", "api_key: config.get",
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

// F-0576 crit. 4: a secret in the title marks the item, masks the title everywhere
// it is shown and keeps it out of a note title; the machine line is masked too.
func TestHarvestSecretInTheTitleAndMachineLine(t *testing.T) {
	repoDir, projDir, _ := newFeatureBackend(t)
	cache := t.TempDir()
	mem := memFixture(t, map[string]string{
		"MEMORY.md": "- [Deploy with ghp_abcdefghijklmnopqrstuvwxyz0123456789](t.md) — x\n",
		"t.md":      "---\ntype: project\n---\nclean body\n",
		"m.md":      "---\ntype: project\n---\nsee /Users/zed/x password: hunter2hunter2\n",
	})
	got := memItems(t, repoDir, cache, mem)
	if it := got["t.md"]; it.Verdict != "secret" || strings.Contains(it.Title, "ghp_") || it.Title != "Deploy with ****" {
		t.Fatalf("title item = %+v", it)
	}
	if it := got["m.md"]; it.Verdict != "secret" || strings.Contains(it.MachineLine, "hunter2") {
		t.Fatalf("machine line item = %+v", it)
	}
	if _, err := TakeHarvest(repoDir, projDir, cache, mem, "t.md", HarvestTake{Force: true}); !errors.Is(err, ErrHarvestSecretTitle) {
		t.Fatalf("forced take without --title: %v", err)
	}
	n, err := TakeHarvest(repoDir, projDir, cache, mem, "t.md", HarvestTake{Force: true, Title: "Deploy token handling"})
	if err != nil || strings.Contains(n.Title, "ghp_") {
		t.Fatalf("forced take with --title: %v %+v", err, n)
	}
}
