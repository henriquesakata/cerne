package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/verbs"
)

func newBackendCmd() *cobra.Command {
	var dir string
	cmd := &cobra.Command{
		Use:   "backend",
		Short: "Manage the project's documentation backend and the linked bases it reads",
	}
	cmd.PersistentFlags().StringVar(&dir, "dir", "", "project directory (defaults to cwd)")
	_ = cmd.PersistentFlags().MarkHidden("dir")
	cmd.AddCommand(verbs.MarkLocal(newBackendMoveCmd(&dir)), verbs.MarkLocal(newBackendLinkCmd(&dir)),
		verbs.MarkLocal(newBackendUnlinkCmd(&dir)), verbs.MarkLocal(newBackendListCmd(&dir)))
	return cmd
}

func newBackendMoveCmd(dir *string) *cobra.Command {
	return &cobra.Command{
		Use:   "move <url>",
		Short: "Move a local backend to an empty git repository",
		Long: "Pushes every branch and tag of the project's local backend to <url>, an EMPTY git repository you created " +
			"(no README, no license), then points the project at it: the cache clone's origin, the backend in .cernerc and " +
			"the one in docs.lock. Nothing is forced and nothing is deleted: a destination with a history of its own is " +
			"refused, the old backend folder stays as it was, and an interrupted run finishes when you run it again with " +
			"the same URL. It does not commit: commit .cernerc and docs.lock in the project repository afterwards. " +
			"Run 'cerne push' first when .docs/ holds edits.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := app.MoveBackend(*dir, args[0])
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			fmt.Fprintf(w, "Backend moved to %s.\n", res.URL)
			fmt.Fprintf(w, "The old backend at %s no longer receives writes and was not deleted: delete it when you are sure the remote holds everything.\n", res.OldPath)
			fmt.Fprintf(w, "Commit %s and %s in the project repository so other checkouts and clones find the new backend.\n", res.Files[0], res.Files[1])
			return nil
		},
	}
}
