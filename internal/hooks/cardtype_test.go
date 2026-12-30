package hooks

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

// sessionRulesBeforeF0804 is the session text's size, in characters, without
// the card-type item (gauntlet on, no docs language).
const sessionRulesBeforeF0804 = 5709

// F-0804 crit. 10: the session rules name the five types and when to use each,
// and grew by at most 600 characters.
func TestSessionRulesChooseTheCardType(t *testing.T) {
	asset, err := os.ReadFile("assets/cerne-register-reminder.sh")
	if err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{"rules": SessionRules(true, "", false), "script": string(asset)} {
		for _, want := range []string{"WHICH CARD?", "bug (B-", "task (T-", "epic (E-", "feature (F-", "work (W-"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
	if grew := utf8.RuneCountInString(SessionRules(true, "", false)) - sessionRulesBeforeF0804; grew > 600 {
		t.Errorf("the session rules grew %d characters, at most 600", grew)
	} else {
		t.Logf("grew %d", grew)
	}
}
