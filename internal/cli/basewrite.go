package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/project"
)

// The refusal of a write to an id of a linked base (F-0763).

// errLinkedBaseID refuses a command that is not a read on an id of a base.
var errLinkedBaseID = errors.New("an id of a linked base")

// refuseBaseWrite is the one gate of a write to an id of a linked base: any
// command but the reads that takes such an id as an argument or a flag value.
// A project that links no base is left as it was.
func refuseBaseWrite(cmd *cobra.Command, args []string) error {
	if cmd.Parent() == cmd.Root() && (cmd.Name() == "show" || cmd.Name() == "search") {
		return nil
	}
	// several notes are read one by one, each refused on its own (F-0805)
	if len(args) > 1 && cmd.CommandPath() == "cerne note show" {
		return nil
	}
	// 'note feedback' answers about what the card was shown, a base's notes
	// too, and keeps the answer in this project (F-0765): its note lists pass.
	feedback := cmd.Name() == "feedback" && cmd.Parent() != nil && cmd.Parent().Name() == "note"
	// 'note promote --as' names the note of the base that already says the rule
	// and writes nothing there (F-0767).
	promote := cmd.Name() == "promote" && cmd.Parent() != nil && cmd.Parent().Name() == "note"
	values := slices.Clone(args)
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if promote && f.Name == "as" {
			return
		}
		if feedback && (f.Name == "helped" || f.Name == "star" || f.Name == "noise") {
			return
		}
		if s, ok := f.Value.(pflag.SliceValue); ok {
			values = append(values, s.GetSlice()...)
		} else if f.Name != "dir" {
			values = append(values, f.Value.String())
		}
	})
	for _, v := range values {
		name, id, ok := domain.BaseIDArgument(v)
		if !ok {
			continue
		}
		dir := "."
		if f := cmd.Flag("dir"); f != nil && f.Value.String() != "" {
			dir = f.Value.String()
		}
		bases, err := project.LinkedBases(dir)
		if err != nil || len(bases) == 0 {
			return nil
		}
		i := slices.IndexFunc(bases, func(b project.LinkedBase) bool { return b.Name == name })
		if i < 0 {
			return fmt.Errorf("%w: %s:%s: this project links no base named %s, and it writes only its own ids", errLinkedBaseID, name, id, name)
		}
		return fmt.Errorf("%w: %s:%s belongs to the base %s, which this project only reads: nothing was written. Do it in the project that owns it (backend %s): run the command there, with %s. To read it here: 'cerne show %s:%s'",
			errLinkedBaseID, name, id, name, backendForDisplay(bases[i].Backend), id, name, id)
	}
	return nil
}
