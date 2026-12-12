package cli

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/llm"
	"github.com/henriquesakata/cerne/internal/verbs"
)

// runC runs one command line in a fresh Root, output discarded, and returns
// the command cobra resolved with the error.
func runC(t *testing.T, args ...string) (*cobra.Command, error) {
	t.Helper()
	root := Root()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	return root.ExecuteC()
}

// F-0591 crit. 2: each cobra refusal gets its class from the error cobra or
// cerne returned, not from its text; crit. 3: the word is only the name cerne
// did not recognize and the suggestion carries no argument.
func TestClassifyCallCobraErrors(t *testing.T) {
	cases := []struct {
		args                    []string
		class, word, suggestion string
	}{
		{[]string{"statu"}, app.CallUnknownCommand, "statu", "cerne status"},
		{[]string{"stauts"}, app.CallUnknownCommand, "stauts", ""},
		{[]string{"feature", "show", "F-0001-SECRET"}, app.CallUnknownCommand, "show", "cerne show"},
		{[]string{"feature", "aprove"}, app.CallUnknownCommand, "aprove", "cerne feature approve"},
		{[]string{"feature", "help", "approve"}, app.CallUnknownCommand, "help", "cerne help feature"},
		{[]string{"work", "zzqqxx"}, app.CallUnknownCommand, "zzqqxx", ""},
		{[]string{"search", "--bogus=SECRET", "q"}, app.CallUnknownFlag, "--bogus", ""},
		{[]string{"search", "-zSECRET", "q"}, app.CallUnknownFlag, "-z", ""},
		{[]string{"feature", "approve"}, app.CallBadArgs, "", ""},
		{[]string{"search", "--limit", "abc", "q"}, app.CallBadArgs, "", ""},
		{[]string{"search"}, app.CallBadArgs, "", ""},
		{[]string{"settings", "set", "ui.theme", "dark"}, app.CallBadArgs, "", ""},
	}
	for _, c := range cases {
		cmd, err := runC(t, c.args...)
		if err == nil {
			t.Fatalf("%v: no error", c.args)
		}
		class, word, sug := classifyCall(cmd, err)
		if class != c.class || word != c.word || sug != c.suggestion {
			t.Errorf("%v: got (%q, %q, %q), want (%q, %q, %q); err = %v", c.args, class, word, sug, c.class, c.word, c.suggestion, err)
		}
	}
}

// F-0591 crit. 2: the gate refusals by errors.Is, wrapped as deep as the
// commands wrap them; anything else is other.
func TestClassifyCallSentinels(t *testing.T) {
	root := Root()
	cases := []struct {
		err   error
		class string
	}{
		{fmt.Errorf("approve F-1: %w", fmt.Errorf("%w: ask a human", app.ErrHumanGate)), app.CallHumanGate},
		{fmt.Errorf("%w: cerne feature approve", verbs.ErrLifecycleDenied), app.CallHumanGate},
		{fmt.Errorf("approve: %w", domain.ErrGateSpecRequired), app.CallGateDocument},
		{fmt.Errorf("start: %w", domain.ErrGatePlanRequired), app.CallGateDocument},
		{fmt.Errorf("complete: %w", domain.ErrGateResultRequired), app.CallGateDocument},
		{errors.New("unknown command \"x\" for \"cerne\""), app.CallOther}, // the text alone decides nothing
		{errors.New("F-9999 not found"), app.CallOther},
	}
	for _, c := range cases {
		if class, word, sug := classifyCall(root, c.err); class != c.class || word != "" || sug != "" {
			t.Errorf("%v: got (%q, %q, %q), want %q", c.err, class, word, sug, c.class)
		}
	}
}

// F-0591 crit. 2: the agent harness stamp refuses a lifecycle verb through the
// real root pre-run, and the call log reads it as a human gate.
func TestClassifyCallLifecycleDenied(t *testing.T) {
	t.Setenv(llm.DenyLifecycleEnv, "1")
	cmd, err := runC(t, "feature", "approve", "F-0001")
	if !errors.Is(err, verbs.ErrLifecycleDenied) {
		t.Fatalf("err = %v, want the lifecycle refusal", err)
	}
	if class, _, _ := classifyCall(cmd, err); class != app.CallHumanGate {
		t.Fatalf("class = %q, want human-gate", class)
	}
}
