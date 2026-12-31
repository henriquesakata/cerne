package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/henriquesakata/cerne/internal/app"
)

// runCallStats prints where the agents' wait on cerne was (F-0805), from the
// same calculation as the usage screen.
func runCallStats(cmd *cobra.Command, dir, since string, asJSON bool) error {
	ctx, err := resolveProject(dir)
	if err != nil {
		return err
	}
	sinceTime, err := parseSince(since)
	if err != nil {
		return err
	}
	got, err := app.CallSpeed(filepath.Dir(ctx.repoDir), ctx.repoDir, sinceTime, time.Now())
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	if asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(got)
	}
	renderCallStats(out, got)
	return nil
}

// fmtWait is a waiting time (F-0805 crit. 7): under 1 s in milliseconds, under
// 10 s with one decimal, then 59s, 59m59s, 23h59m59s and 2d23h59m59s. The
// screen's fmtMs (ui/src/costFormat.ts) says the same.
func fmtWait(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	if tenths := math.Round(float64(ms) / 100); tenths < 100 {
		return fmt.Sprintf("%.1fs", tenths/10)
	}
	d := (time.Duration(ms) * time.Millisecond).Round(time.Second)
	if days := d / (24 * time.Hour); days > 0 {
		rest := d % (24 * time.Hour)
		return fmt.Sprintf("%dd%dh%dm%ds", days, int(rest.Hours()), int(rest.Minutes())%60, int(rest.Seconds())%60)
	}
	return d.String()
}

// fmtMeasured is a time that may not have been measured.
func fmtMeasured(ms *int64) string {
	if ms == nil {
		return "-"
	}
	return fmtWait(*ms)
}

var targetText = map[string]string{"off": "off", "ok": "ok", "few": "too few"}
var compareText = map[string]string{"worse": "worse", "same": "no worse", "few": "can't yet"}

func renderCallStats(out io.Writer, st app.CallTimes) {
	fmt.Fprintln(out, "Where the agents wait on cerne — this machine's logs, agent calls only")
	if st.Version != "" {
		fmt.Fprintln(out, "Release in use: "+st.Version)
	}
	renderQueueTimes(out, st.Queue)
	empty := len(st.Commands) == 0 && len(st.Hooks) == 0
	if !empty || len(st.Worse) > 0 { // read from the whole log, whatever the period
		renderWorse(out, st)
	}
	if empty {
		fmt.Fprintln(out, "\nNo agent calls logged in this period.")
		return
	}
	renderOffTarget(out, st)
	renderNotNeeded(out, st)
	renderCallRows(out, st)
	renderWeeks(out, st.Weeks)
}

// renderQueueTimes says what the write queue did (F-0806), a person's
// requests included.
func renderQueueTimes(out io.Writer, q *app.QueueTimes) {
	if q == nil {
		return
	}
	fmt.Fprintf(out, "\nWrite queue: %s written, waited median %s, p90 %s; %d tried more than once; %d set aside\n",
		plural(q.Written, "request"), fmtWait(q.Median), fmtWait(q.P90), q.Retried, q.SetAside)
}

func renderWorse(out io.Writer, st app.CallTimes) {
	fmt.Fprintln(out, "\nGot worse (median own time and CPU both up 30% or more on an earlier release):")
	compared := 0
	for _, r := range st.Commands {
		if r.Compare != "few" {
			compared++
		}
	}
	for _, w := range st.Worse {
		fmt.Fprintf(out, "  %s: median own %s -> %s, CPU %s -> %s (since %s); grew most: %s %s -> %s\n", w.Command,
			fmtWait(w.OwnBefore), fmtWait(w.OwnAfter), fmtWait(w.CPUBefore), fmtWait(w.CPUAfter), w.Before,
			w.Part, fmtWait(w.PartBefore), fmtWait(w.PartAfter))
	}
	switch {
	case len(st.Worse) > 0:
	case compared > 0:
		fmt.Fprintln(out, "  none")
	default:
		fmt.Fprintln(out, "  cannot be compared yet: it takes 50 measured calls of a command in the release in use and in an earlier one")
	}
}

func renderOffTarget(out io.Writer, st app.CallTimes) {
	fmt.Fprintln(out, "\nOff target (own time: median under 1.0s, at most 5% of calls over 1.0s):")
	off, few, all := 0, 0, len(st.Commands)+len(st.Hooks)
	list := func(rows []app.CallRow, prefix string) {
		for _, r := range rows {
			switch r.Target {
			case "off":
				off++
				fmt.Fprintf(out, "  %s%s: median own %s, %d of %d calls over 1.0s\n", prefix, r.Name, fmtWait(r.JudgedOwn), r.Over, r.Judged)
			case "few":
				few++
			}
		}
	}
	list(st.Commands, "")
	list(st.Hooks, "hook ")
	if off == 0 && few < all {
		fmt.Fprintln(out, "  none")
	}
	if few > 0 {
		fmt.Fprintf(out, "  %d commands or hooks with too few calls to tell (under 20 measured)\n", few)
	}
}

func renderNotNeeded(out io.Writer, st app.CallTimes) {
	fmt.Fprintln(out, "\nCalls that were not needed:")
	total, parts := 0, make([]string, 0, len(st.NoEffect))
	for _, c := range st.NoEffect {
		total += c.Count
		parts = append(parts, fmt.Sprintf("%s %d", c.Command, c.Count))
	}
	if total > 0 {
		fmt.Fprintf(out, "  %d calls that changed nothing: %s\n", total, strings.Join(parts, ", "))
	}
	if st.ReadsInARow > 0 {
		fmt.Fprintf(out, "  %d reads that one call would have done (show and note show in a row)\n", st.ReadsInARow)
	}
	if total+st.ReadsInARow == 0 {
		fmt.Fprintln(out, "  none")
	}
}

func renderCallRows(out io.Writer, st app.CallTimes) {
	fmt.Fprintln(out)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "COMMAND\tCALLS\tMEDIAN\tP90\tSUM\tOWN\tGIT\tNET\tLOCK\tINDEX\tTARGET\tVS EARLIER")
	row := func(r app.CallRow) {
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", cmp.Or(r.Name, "(unknown command)"), r.Calls,
			fmtWait(r.Median), fmtWait(r.P90), fmtWait(r.Sum), fmtMeasured(r.Own), fmtMeasured(r.Git),
			fmtMeasured(r.Net), fmtMeasured(r.Lock), fmtMeasured(r.Index), targetText[r.Target], compareText[r.Compare])
	}
	for _, r := range st.Commands {
		row(r)
	}
	if len(st.Hooks) > 0 {
		fmt.Fprintln(w, "\nHOOK\tCALLS\tMEDIAN\tP90\tSUM\tOWN\tGIT\tNET\tLOCK\tINDEX\tTARGET\t")
		for _, r := range st.Hooks {
			row(r)
		}
	}
	w.Flush()
	fmt.Fprintln(out, "OWN is the median of the time less the other programs; GIT, NET, LOCK and INDEX are sums; - is not measured.")
	if st.Unmeasured > 0 {
		fmt.Fprintf(out, "%d call(s) logged by an older cerne have a duration and nothing on where it went: OWN, GIT, NET, LOCK and INDEX leave them out.\n", st.Unmeasured)
	}
	if len(st.Hooks) > 0 {
		fmt.Fprintln(out, "A hook run under 1.0s that handed over nothing is not logged: a hook's median and its share of calls over 1.0s read higher than they are.")
	}
}

func renderWeeks(out io.Writer, weeks []app.WeekWait) {
	if len(weeks) == 0 {
		return
	}
	fmt.Fprintln(out, "\nWait per delivered card (commands only, not hooks)")
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "WEEK OF\tWAIT\tCARDS\tPER CARD\t")
	for _, x := range weeks {
		open := ""
		if x.Open {
			open = "not over"
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\n", x.Week, fmtWait(x.WaitMs), x.Cards, fmtMeasured(x.PerCard), open)
	}
	w.Flush()
}
