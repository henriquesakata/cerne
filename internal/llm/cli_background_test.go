package llm

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/henriquesakata/cerne/internal/project"
)

// F-0781 crit. 4: the cerne commands of an agent cerne runs for itself are in
// no card's time.
func TestAgentRunMarksItsChildBackground(t *testing.T) {
	if os.Getenv("GO_WANT_BACKGROUND_CHILD") == "1" {
		fmt.Printf("BG:%s\n", os.Getenv(project.BackgroundEnv))
		os.Exit(0)
	}
	t.Setenv("GO_WANT_BACKGROUND_CHILD", "1")
	out, _, err := agentRun(context.Background(), "", os.Args[0], []string{"-test.run=TestAgentRunMarksItsChildBackground$"}, "")
	if err != nil || !strings.Contains(out, "BG:1") {
		t.Fatalf("child env %q, %v, want BG:1", out, err)
	}
}
