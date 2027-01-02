package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/henriquesakata/cerne/internal/app"
	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitaddr"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/store"
)

// cerne status --person (F-0832): the board and the card page a person reads
// from a chat on the phone. Read-only.

const (
	boardShown    = 5  // cards of a group, the person's excepted
	boardTitleMax = 60 // characters
)

// plain is s on one line with no control or direction character: titles and
// reasons are text an agent wrote, and none of it may draw a line (B-0207).
func plain(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)), " ")
}

func runPersonStatus(out io.Writer, ctx projCtx, id string) error {
	// Each card's step reads the whole event log: once for all of them.
	defer store.Remember()()
	if id != "" {
		c, err := app.BoardCardOf(ctx.repoDir, ctx.projDir, id)
		if err != nil {
			return err
		}
		printBoardCard(out, ctx, c)
		return nil
	}
	cards, err := app.PersonBoard(ctx.repoDir, ctx.projDir)
	if err != nil {
		return err
	}
	printBoard(out, cards)
	return nil
}

func printBoard(out io.Writer, cards []app.BoardCard) {
	groups := map[string][]app.BoardCard{}
	for _, c := range cards {
		groups[c.Group] = append(groups[c.Group], c)
	}
	first := true
	for _, name := range app.BoardGroups {
		all := groups[name]
		if len(all) == 0 && name != app.BoardYourTurn {
			continue
		}
		if !first {
			fmt.Fprintln(out)
		}
		first = false
		if len(all) == 0 {
			fmt.Fprintf(out, "%s\n  nothing waits for you\n", name)
			continue
		}
		fmt.Fprintf(out, "%s (%d)\n", name, len(all))
		shown := all
		if name != app.BoardYourTurn {
			shown = all[:min(len(all), boardShown)]
		}
		for _, c := range shown {
			fmt.Fprintln(out, boardLineOf(c))
		}
		if more := len(all) - len(shown); more > 0 {
			fmt.Fprintf(out, "  and %d more\n", more)
		}
	}
}

// boardLineOf is a card's one line: the reason on the person's turn and on a
// hold, and the links of the PRs where their merge is the turn.
func boardLineOf(c app.BoardCard) string {
	line := "  " + c.ID + "  " + capRunes(plain(c.Title), boardTitleMax)
	if c.Group != app.BoardYourTurn && c.Group != app.BoardOnHold {
		return line
	}
	line += " — " + app.CutLine(plain(c.Why))
	for _, mr := range c.MRs {
		line += " — " + prLink(mr)
	}
	return line
}

// prLink is the address of a PR as the person gets it, with no credential.
func prLink(mr string) string { return plain(gitaddr.Redact(mr)) }

func printBoardCard(out io.Writer, ctx projCtx, c app.BoardCard) {
	fmt.Fprintf(out, "%s  %s\n", c.ID, plain(c.Title))
	fmt.Fprintf(out, "state: %s\n", c.State)
	// The agent's step is cut: it can be a page of checks and commands.
	whose, why := "the agent's", app.CutLine(plain(c.Why))
	switch c.Group {
	case "":
		whose = "nobody's"
	case app.BoardYourTurn:
		whose, why = "yours", plain(c.Why)
	case app.BoardOnHold:
		whose, why = "nobody's, on hold", plain(c.Why)
	}
	if why != "" {
		whose += " — " + why
	}
	fmt.Fprintf(out, "turn: %s\n", whose)
	printBoardDoc(out, ctx.cfg, c)
	switch {
	case len(c.MRs) > 0:
		for _, mr := range c.MRs {
			fmt.Fprintln(out, "PR: "+prLink(mr))
		}
		if len(c.MRs) == 1 {
			fmt.Fprintln(out, "merging it is the acceptance")
		}
	case c.Group == app.BoardYourTurn:
		fmt.Fprintf(out, "to decide: %s\n", howToDecide(c))
	}
}

// howToDecide is what a person does today to decide c. The second delivery of
// F-0832 puts the phrase to send from the chat here.
func howToDecide(c app.BoardCard) string {
	switch {
	case c.Answer:
		return "answer the question in this chat"
	case len(c.Commands) == 0:
		return "as the reason above says"
	}
	return "today this is done on the computer: `" + strings.Join(c.Commands, "` or `") +
		"` in your own terminal, or in cerne ui. The agent does not run it."
}

// printBoardDoc points at the document to read: the result of a delivered
// card, the spec otherwise. A work has none.
func printBoardDoc(out io.Writer, cfg project.Config, c app.BoardCard) {
	doc := "spec"
	switch domain.FeatureState(c.State) {
	case domain.StateImplemented, domain.StateDone:
		doc = "result"
	}
	if !strings.HasPrefix(c.ID, "W-") {
		fmt.Fprintln(out, boardDocLine(cfg, c.ID, doc))
	}
}
