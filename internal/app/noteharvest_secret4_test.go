package app

import (
	"encoding/json"
	"strings"
	"testing"
)

// F-0576 crit. 9: a PEM private key is masked from BEGIN through END, in the
// listing body, the JSON and the secret line.
func TestHarvestPEMBlockIsMaskedWholeInTheListing(t *testing.T) {
	repoDir, _, _ := newFeatureBackend(t)
	cache := t.TempDir()
	pem := "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAu1SU1LfVLPHCozMxH2Mo4lgOEePzNm0tRgeLezV6ffAt0gun\nVTLw7onLRnrq0/IzW7yWR7QkrmBL7jTKEn5u+qKhbwKfBstIs+bMY2Zkp18gnTxK\n-----END RSA PRIVATE KEY-----"
	mem := memFixture(t, map[string]string{
		"k.md": "---\ntype: project\n---\nthe deploy key:\n" + pem + "\nafter the key\n",
	})
	it := memItems(t, repoDir, cache, mem)["k.md"]
	if it.Verdict != "secret" {
		t.Fatalf("verdict = %q", it.Verdict)
	}
	raw, _ := json.Marshal(it)
	for _, got := range []string{it.Body, it.SecretLine, string(raw)} {
		if strings.Contains(got, "MIIEow") || strings.Contains(got, "VTLw7on") {
			t.Fatalf("a key line survived: %q", got)
		}
	}
	for _, want := range []string{"-----BEGIN RSA PRIVATE KEY-----", "-----END RSA PRIVATE KEY-----", "after the key"} {
		if !strings.Contains(it.Body, want) {
			t.Errorf("body lost %q: %q", want, it.Body)
		}
	}
}

// F-0576 crit. 9: the real prefix families of GitHub, Slack and Stripe.
func TestHarvestTokenFamilies(t *testing.T) {
	for _, in := range []string{
		"deploy uses ghs_16C7e42F292c6912E7710c838347Ae178B4a",
		"ghu_16C7e42F292c6912E7710c838347Ae178B4a",
		"ghr_16C7e42F292c6912E7710c838347Ae178B4a",
		"slack xoxa-123456789012-abcdefghij",
		"slack xoxr-123456789012-abcdefghij",
		"slack xoxs-123456789012-abcdefghij",
		"stripe sk_test_abcdefghijklmnop1234",
		"stripe rk_test_abcdefghijklmnop1234",
	} {
		if got, masked := secretLine("a\n" + in + "\nb"); !got || !strings.Contains(masked, "****") {
			t.Errorf("not flagged: %q -> %v %q", in, got, masked)
		}
	}
}

// F-0576 crit. 9: only a real placeholder or code shape is exempt.
func TestHarvestPlaceholdersAreNarrow(t *testing.T) {
	for _, in := range []string{
		"password: $ecr3t!Pass", "password = {Hunter2-9x}", "password: Abc(123)xyz9",
		"password: [Hunter2-9x]", "postgres://bob:pa$$word99@db/x",
	} {
		if got, masked := secretLine("a\n" + in + "\nb"); !got {
			t.Errorf("not flagged: %q -> %q", in, masked)
		}
	}
	for _, in := range []string{
		"password: ${DB_PASSWORD}", "password: <your-password>", `token=os.environ["X"]`,
		"password: $DB_PASSWORD", "password: %DB_PASSWORD%", "password: {{ db_password }}",
		"postgres://bob:${DB_PASS}@db/x", "token: process.env.TOKEN", "api_key: config.get",
	} {
		if got, masked := secretLine("a\n" + in + "\nb"); got {
			t.Errorf("flagged: %q -> %q", in, masked)
		}
	}
}

// F-0576 crit. 9: a hex credential is flagged; a git SHA on a line with no
// credential word is not.
func TestHarvestHexCredential(t *testing.T) {
	if got, _ := secretLine("a\nthe deploy key is 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08\nb"); !got {
		t.Error("hex key not flagged")
	}
	if got, m := secretLine("a\nfixed in 4f1b2c3d4e5f60718293a4b5c6d7e8f901234567 yesterday\nb"); got {
		t.Errorf("SHA flagged: %q", m)
	}
}
