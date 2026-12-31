package app

import (
	"strings"
	"testing"
)

// F-0811 crit. 3, 15: the Backlog chat marks with a reason and releases nothing.
func TestChatPromptAsksForTheHoldReason(t *testing.T) {
	for _, want := range []string{`--hold on --reason "<why>"`, "never make one up"} {
		if !strings.Contains(chatCommandContract, want) {
			t.Errorf("the chat prompt lacks %q", want)
		}
	}
}
