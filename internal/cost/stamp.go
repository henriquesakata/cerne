package cost

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/henriquesakata/cerne/internal/doccheck"
	"github.com/henriquesakata/cerne/internal/domain"
)

var (
	// ErrStampNeedsImplemented: the stamp records the closed cost, so it runs
	// after `cerne feature complete` and before the human accept.
	ErrStampNeedsImplemented = errors.New("the cost stamp needs an implemented feature")
	// ErrNothingToStamp: no session bound and no stamped child — a zero stamp
	// would hide the gap in the epic rollup.
	ErrNothingToStamp = errors.New("nothing to stamp: no session bound and no stamped child")
	// ErrStampWouldLower: the durable record never goes down (the snapshot is
	// gone after the first stamp; a re-stamp after pruning would shrink it).
	ErrStampWouldLower = errors.New("the stamp would lower the recorded cost")
)

// Rollup is an epic's descendants share, at every depth: the sum of their
// stamped anchors' own counters, and the descendants stamped and missing (with
// their state).
type Rollup struct {
	Counters Counters `json:"counters"`
	// ByModel splits Counters for the children's weighted sum (F-0776).
	ByModel map[string]Counters `json:"by_model,omitempty"`
	// CopilotPremium sums the children's Copilot premium requests, apart from
	// the tokens (F-0629).
	CopilotPremium float64  `json:"copilot_premium,omitempty"`
	Stamped        []string `json:"stamped"`
	Missing        []string `json:"missing"` // "F-0003 (implemented)"
}

var (
	custoHeadingRe = regexp.MustCompile(`(?m)^##[ \t]+Custo[ \t]*$`)
	nextSectionRe  = regexp.MustCompile(`(?m)^##[ \t]`)
	anchorRe       = regexp.MustCompile(`(?m)^<!-- cerne:cost v1 (\{.*\}) -->$`)
)

// share is an entity's own token cost — and the v1 anchor schema, a type of
// its own so a change to Report never moves the stamped format (C14).
type share struct {
	ID           string              `json:"id"`
	Counters     Counters            `json:"counters"`
	Sidechain    Counters            `json:"sidechain"`
	ByModel      map[string]Counters `json:"by_model"`
	ByRole       map[string]Counters `json:"by_role,omitempty"`       // additive (F-0384): absent from older anchors
	ByEffort     map[string]Counters `json:"by_effort,omitempty"`     // additive (B-0024): absent from older anchors
	ModelEfforts map[string][]string `json:"model_efforts,omitempty"` // additive (B-0024): which model ran at which effort
	Messages     int                 `json:"messages"`
	Sessions     int                 `json:"sessions"`
	First        string              `json:"first"`
	Last         string              `json:"last"`
	Unattributed Counters            `json:"unattributed"`
	Timing       *Timing             `json:"time,omitempty"`     // additive (F-0528): nil is not measured, never zero
	Tools        *ToolUse            `json:"tools,omitempty"`    // additive (F-0685): nil is not measured, never zero
	Friction     *Friction           `json:"friction,omitempty"` // additive (F-0687): nil is not measured, never zero
	Cerne        *CerneUse           `json:"cerne,omitempty"`    // additive (F-0689): nil is not measured, never zero
	// The split by model of the parts above (F-0776), additive.
	ByRoleModel         map[string]map[string]Counters `json:"by_role_model,omitempty"`
	ByEffortModel       map[string]map[string]Counters `json:"by_effort_model,omitempty"`
	UnattributedByModel map[string]Counters            `json:"unattributed_by_model,omitempty"`
	// Role → model → effort (F-0829), additive.
	ByRoleModelEffort map[string]map[string]map[string]Counters `json:"by_role_model_effort,omitempty"`
	rereads           map[string]int                            // the paths behind Friction.TopRereads while shares fold
	files             map[string]bool                           // the distinct files behind Friction.DistinctFiles while shares fold
	noFriction        bool                                      // a file lacked the measure: Friction would undercount
	// Copilot premium requests (F-0629), additive and apart from the tokens: a
	// request multiplier, never tokens or money.
	CopilotPremium        float64            `json:"copilot_premium,omitempty"`
	CopilotPremiumByModel map[string]float64 `json:"copilot_premium_by_model,omitempty"`
}

func shareOf(r Report) share {
	s := share{ID: r.ID, Counters: r.Counters, Sidechain: r.Sidechain, ByModel: r.ByModel, ByRole: r.ByRole, ByEffort: r.ByEffort, ModelEfforts: r.ModelEfforts, Messages: r.Messages, Timing: r.Timing, Tools: r.Tools, Friction: r.Friction, Cerne: r.Cerne,
		Sessions: r.Sessions, First: r.First, Last: r.Last, Unattributed: r.Unattributed,
		ByRoleModel: r.ByRoleModel, ByEffortModel: r.ByEffortModel, UnattributedByModel: r.UnattributedByModel,
		ByRoleModelEffort: r.ByRoleModelEffort}
	if c := r.Copilot; c != nil && c.PremiumRequests > 0 {
		s.CopilotPremium, s.CopilotPremiumByModel = c.PremiumRequests, c.ByModel
	}
	return s
}

// FormatPremium prints a premium-request sum without the binary remainder of
// adding fractions (0.1 + 0.2).
// ponytail: rounds to 3 decimals; the multipliers seen are 0, 0.33, 1, 3, 15.
func FormatPremium(v float64) string {
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
}

// anchor reads the v1 share a stamped result carries: the last anchor line of
// its real "## Custo" section.
func anchor(result string) (share, bool) {
	_, _, raw, ok := custoSection(result)
	if !ok || raw == "" {
		return share{}, false
	}
	var a share
	return a, json.Unmarshal([]byte(raw), &a) == nil
}

// AnchorReport reads the v1 cost anchor of result — the process panel's one
// reader (F-0321), which shows its coverage from the unattributed counters:
// false with no real "## Custo" anchor.
func AnchorReport(result string) (Report, bool) {
	a, ok := anchor(result)
	return Report{Counters: a.Counters, ByModel: a.ByModel, Unattributed: a.Unattributed, UnattributedByModel: a.UnattributedByModel}, ok
}

// CustoSpan is the [start, end) of result's real "## Custo" block: what a
// stamp replaces.
func CustoSpan(result string) (start, end int, ok bool) {
	start, end, _, ok = custoSection(result)
	return start, end, ok
}

// custoSection locates the real "## Custo" section of result, ignoring fenced
// code blocks by the CommonMark rule (a quoted example, nested blocks included,
// must not hijack the stamp, C7, F-0561): the first such
// heading outside a fence, up to its last anchor line, where the block cerne
// writes ends (F-0770: what follows is a person's text), else up to the next
// "## " heading outside a fence or the end, as [start, end) byte offsets, plus
// that anchor.
func custoSection(result string) (start, end int, anchorJSON string, ok bool) {
	start, end = -1, len(result)
	var fence doccheck.Fence
	off, anchorEnd := 0, 0
	for _, line := range strings.SplitAfter(result, "\n") {
		text := strings.TrimRight(line, "\r\n")
		switch {
		case fence.Line(text):
		case start < 0:
			if custoHeadingRe.MatchString(text) {
				start = off
			}
		case nextSectionRe.MatchString(text):
			end = off
		default:
			if m := anchorRe.FindStringSubmatch(text); m != nil {
				anchorJSON, anchorEnd = m[1], off+len(line)
			}
		}
		if end < len(result) {
			break
		}
		off += len(line)
	}
	if anchorEnd > 0 {
		end = anchorEnd
	}
	return start, end, anchorJSON, start >= 0
}

// Stamp writes r's "## Custo" block into result: replacing the real existing
// block in place (custoSection), else appended at the end. The block carries no date, so the same report stamps byte-identically.
// A report with fewer messages than the anchor already recorded is
// ErrStampWouldLower and result comes back unchanged.
func Stamp(result string, r Report) (string, error) {
	if old, ok := anchor(result); ok && r.Messages < old.Messages {
		return result, fmt.Errorf("%w: kept the stamped cost (%d messages), the transcripts now hold fewer (%d)", ErrStampWouldLower, old.Messages, r.Messages)
	}
	blk, err := block(r)
	if err != nil {
		return result, err
	}
	start, end, _, ok := custoSection(result)
	if !ok {
		return strings.TrimRight(result, "\n") + "\n\n" + blk, nil
	}
	if rest := strings.TrimLeft(result[end:], "\n"); rest != "" {
		return result[:start] + blk + "\n" + rest, nil
	}
	return result[:start] + blk, nil
}

func countersLine(c Counters) string {
	return fmt.Sprintf("input %d · cache_creation %d · cache_read %d · output %d", c.Input, c.CacheCreation, c.CacheRead, c.Output)
}

// block renders the "## Custo" section — document content, so pt-BR like the
// authoring prompts.
func block(r Report) (string, error) {
	anchorJSON, err := json.Marshal(shareOf(r))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("## Custo\n\n")
	fmt.Fprintf(&b, "Tokens lidos dos %s (`cerne cost %s --stamp`), atribuídos pela ligação sessão→entidade vigente em cada mensagem. Sem valor monetário.\n\n", stampSources(r), r.ID)
	b.WriteString("| Parte | Tokens | O que é |\n|---|---:|---|\n")
	fmt.Fprintf(&b, "| input | %d | entrada nova, cobrada a preço cheio |\n", r.Counters.Input)
	fmt.Fprintf(&b, "| cache_creation | %d | gravação no cache de prompt |\n", r.Counters.CacheCreation)
	fmt.Fprintf(&b, "| cache_read | %d | leitura do cache de prompt |\n", r.Counters.CacheRead)
	fmt.Fprintf(&b, "| output | %d | gerados pelo modelo |\n\n", r.Counters.Output)
	fmt.Fprintf(&b, "Subagentes (sidechain, já incluídos acima): %s.\n", countersLine(r.Sidechain))
	models := make([]string, 0, len(r.ByModel))
	for m := range r.ByModel {
		models = append(models, m)
	}
	sort.Strings(models)
	for i, m := range models {
		models[i] = m + " (" + countersLine(r.ByModel[m]) + ")"
	}
	if len(models) == 0 {
		models = []string{"—"}
	}
	fmt.Fprintf(&b, "Por modelo: %s.\n", strings.Join(models, "; "))
	if len(r.ByEffort) > 0 {
		b.WriteString(breakdownLine("Por esforço", r.ByEffort))
	}
	if r.Roles() != nil {
		b.WriteString(breakdownLine("Por papel", r.ByRole))
	}
	if c := r.Copilot; c != nil && c.PremiumRequests > 0 {
		var parts []string
		for _, m := range slices.Sorted(maps.Keys(c.ByModel)) {
			parts = append(parts, m+" "+FormatPremium(c.ByModel[m]))
		}
		fmt.Fprintf(&b, "Requisições premium do Copilot (multiplicador de requisição, não tokens nem dinheiro): %s, por modelo: %s.\n", FormatPremium(c.PremiumRequests), strings.Join(parts, "; "))
	}
	if c := r.Codex; c != nil {
		fmt.Fprintf(&b, "Sessões do Codex (tokens observados; o Codex não informa valor monetário e o cerne não infere nenhum): %d; rollouts: %s.\n", c.Sessions, listOrNone(c.Files))
		for _, l := range []struct {
			label string
			items []string
		}{
			{"Versões do Codex sem fixture, lidas do mesmo jeito", c.UnverifiedVersions},
			{"Totais do Codex que divergem das respostas lidas", c.Mismatch},
			{"Linhas do Codex ignoradas, malformadas ou incompletas (rollout: quantidade)", c.Skipped},
		} {
			if len(l.items) > 0 {
				fmt.Fprintf(&b, "%s: %s.\n", l.label, strings.Join(l.items, ", "))
			}
		}
	}
	window := "—"
	if r.First != "" {
		window = r.First + " → " + r.Last
	}
	fmt.Fprintf(&b, "Sessões: %d (%d sem transcript, %d recuperada(s) do snapshot) · mensagens: %d · janela: %s.\n",
		r.Sessions, r.SessionsWithoutTranscript, r.SessionsRecovered, r.Messages, window)
	b.WriteString(timeLine(r.Timing))
	fmt.Fprintf(&b, "Não atribuído (mensagens dessas sessões do ledger fora de qualquer ligação): %s.\n", countersLine(r.Unattributed))
	if lost := r.SessionsWithoutTranscript - r.SessionsRecovered; lost > 0 {
		fmt.Fprintf(&b, "Atenção: %d sessão(ões) sem transcript nem snapshot; total parcial.\n", lost)
	}
	if r.Children != nil && r.Total != nil {
		premium := ""
		if r.Children.CopilotPremium > 0 {
			premium = "; requisições premium do Copilot: " + FormatPremium(r.Children.CopilotPremium)
		}
		fmt.Fprintf(&b, "Filhos, em qualquer profundidade (âncoras somadas): %s%s; carimbados: %s; sem âncora: %s.\n",
			countersLine(r.Children.Counters), premium, listOrNone(r.Children.Stamped), listOrNone(r.Children.Missing))
		fmt.Fprintf(&b, "Total (próprio + filhos): %s.\n", countersLine(*r.Total))
	}
	fmt.Fprintf(&b, "\n<!-- cerne:cost v1 %s -->\n", anchorJSON)
	return b.String(), nil
}

// stampSources names what the block's tokens were read from, as the harnesses
// the report read: the Claude Code transcripts, the Copilot CLI session logs, the Codex rollouts.
func stampSources(r Report) string {
	var parts []string
	for _, h := range r.Harnesses() {
		switch h {
		case HarnessCopilot:
			parts = append(parts, "logs de sessão do Copilot CLI")
		case HarnessCodex:
			parts = append(parts, "rollouts do Codex")
		default:
			parts = append(parts, "transcripts do Claude Code")
		}
	}
	return strings.Join(parts, " e dos ")
}

// breakdownLine is one "<label>: key (counters); …." line of the block, keys
// sorted — the stamp and the backfills write it alike.
func breakdownLine(label string, m map[string]Counters) string {
	parts := make([]string, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		parts = append(parts, k+" ("+countersLine(m[k])+")")
	}
	return label + ": " + strings.Join(parts, "; ") + ".\n"
}

func listOrNone(ids []string) string {
	if len(ids) == 0 {
		return "—"
	}
	return strings.Join(ids, ", ")
}

// DropSnapshot removes id's snapshot once its cost is stamped (the temporary
// file of F-0309's clarification); a missing one is fine.
func DropSnapshot(cacheDir, id string) error {
	err := os.Remove(snapshotPath(cacheDir, id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Unstamped reports whether id has a harvested cost snapshot its result never
// received: the snapshot exists and the result carries no anchor (C12 — the
// accept warns, since the stamp needs an implemented feature).
func Unstamped(cacheDir, repoDir, id string) bool {
	if _, err := os.Stat(snapshotPath(cacheDir, id)); err != nil {
		return false
	}
	_, stamped := readAnchor(repoDir, id)
	return !stamped
}

// PrecheckStamp is the precheck of `cerne cost <id> --stamp` (F-0371): the
// stamp needs an implemented feature and something to stamp — a bound session
// whose transcripts still hold messages, or a stamped child. It returns the
// report the stamp writes. `--stamp` and `cerne next <id>` both call it, so the
// next step never names a stamp the command refuses.
func PrecheckStamp(in Inputs, state domain.FeatureState, id string) (Report, error) {
	if state == domain.StateDone { // B-0090: complete cannot be run again on it
		return Report{}, fmt.Errorf("%w: %s is done — its cost can no longer be stamped; the stamp records the closed cost, before the accept",
			ErrStampNeedsImplemented, id)
	}
	if state != domain.StateImplemented {
		return Report{}, fmt.Errorf("%w: %s is %s — run 'cerne feature complete %s' first; the stamp records the closed cost, before the human accept",
			ErrStampNeedsImplemented, id, state, id)
	}
	r, err := Compute(in, id)
	if err != nil {
		return Report{}, err
	}
	if r.Sessions == 0 && (r.Children == nil || len(r.Children.Stamped) == 0) {
		return Report{}, fmt.Errorf("%w for %s", ErrNothingToStamp, id)
	}
	return r, nil
}

// Stamped reports whether id's result already carries a cost anchor.
func Stamped(repoDir, id string) bool {
	_, ok := readAnchor(repoDir, id)
	return ok
}

// StampedReport reads id's newest v1 cost anchor — the last erratum carrying
// one, else the result's (newestCusto, F-0448) — as the Report `cerne cost <id>
// --json` shows when it reads from the stamp (Source "stamp"), the share no
// role covers named "unknown" — the costs screen's reader (F-0391): the
// durable record, never the transcripts. false with no real anchor.
func StampedReport(repoDir, id string) (Report, bool) {
	a, ok := readAnchor(repoDir, id)
	return stampedReport(a, ok)
}

// StampedReportFrom is StampedReport for a caller that already read id's
// result (nil with none).
func StampedReportFrom(repoDir, id string, result []byte) (Report, bool) {
	_, a, _, ok := newestCustoIn(repoDir, id, func() ([]byte, error) { return result, nil })
	return stampedReport(a, ok)
}

func stampedReport(a share, ok bool) (Report, bool) {
	if !ok {
		return Report{}, false
	}
	r := Report{ID: a.ID, Source: "stamp", ByModel: map[string]Counters{}, Sessions: a.Sessions, Unattributed: a.Unattributed, UnattributedByModel: a.UnattributedByModel}
	r.addShare(&a)
	r.unknownRole()
	return r, true
}

// timeLine is the "## Custo" line of the active time (F-0528 crit. 11, 12),
// in the project's document language; sem medida for a cost read before the
// time existed.
func timeLine(t *Timing) string {
	if t == nil {
		return "Tempo ativo: sem medida.\n"
	}
	side := "—"
	if t.Sidechain != nil {
		side = FormatDuration(t.Sidechain.ActiveSeconds) + " (" + strings.Join(Breakdown(t.Sidechain.ByActivity, nil), "; ") + ")"
	}
	return fmt.Sprintf("Tempo ativo: %s · relógio: %s · por fase: %s · por atividade: %s · subagentes: %s · espera (pessoa, outra sessão ou aviso): %s.\n",
		FormatDuration(t.ActiveSeconds), FormatDuration(t.WallSeconds), orDash(Breakdown(t.ByPhase, PhaseOrder)),
		orDash(Breakdown(t.ByActivity, nil)), side, FormatDuration(t.HumanWaitSeconds))
}

func orDash(parts []string) string {
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, "; ")
}
