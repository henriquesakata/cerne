package hooks

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// ErrProbeSchema marks a probe matrix that does not match its schema.
var ErrProbeSchema = errors.New("copilot probe matrix does not match its schema")

//go:embed copilot_probes.json
var copilotProbesJSON []byte

//go:embed codex_probes.json
var codexProbesJSON []byte

// ProbeCell is the measured state of one capability on one surface.
type ProbeCell struct {
	State    string `json:"state"`
	Evidence string `json:"evidence"`
	Note     string `json:"note"`
}

// ProbeRun is one live run of a provider probe on one surface.
type ProbeRun struct {
	Surface        string               `json:"surface"`
	SurfaceVersion string               `json:"surface_version"`
	Date           string               `json:"date"`
	CerneVersion   string               `json:"cerne_version"`
	Plan           string               `json:"plan"`
	Partial        bool                 `json:"partial,omitempty"`
	Cells          map[string]ProbeCell `json:"cells"`
}

// probeStates are the four states a cell can hold.
var probeStates = []string{"verified", "degraded", "failed", "not_run"}

// probeSurfaces are the surfaces each provider's matrix covers.
var probeSurfaces = map[Provider][]string{
	ProviderCopilot: {"cli", "vscode", "app", "cloud"},
	ProviderCodex:   {"cli", "exec", "app-server"},
}

// ParseProbes decodes a probe matrix; JSON that is not a list of runs is
// ErrProbeSchema.
func ParseProbes(raw []byte) ([]ProbeRun, error) {
	var ps []ProbeRun
	if err := json.Unmarshal(raw, &ps); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProbeSchema, err)
	}
	return ps, nil
}

// CopilotProbes returns the embedded matrix.
func CopilotProbes() ([]ProbeRun, error) { return ParseProbes(copilotProbesJSON) }

// CodexProbes returns the embedded Codex matrix.
func CodexProbes() ([]ProbeRun, error) { return ParseProbes(codexProbesJSON) }

// LatestBySurface keeps, per surface, the full run with the most recent date
// (the later entry wins a tie); a partial run counts only when the surface has
// no full one.
func LatestBySurface(ps []ProbeRun) map[string]ProbeRun {
	out := map[string]ProbeRun{}
	for _, p := range ps {
		cur, ok := out[p.Surface]
		if !ok || (cur.Partial && !p.Partial) || (cur.Partial == p.Partial && p.Date >= cur.Date) {
			out[p.Surface] = p
		}
	}
	return out
}

// CellAt is a cell with the version (no "+runtime" suffix) and date of the run
// that measured it.
type CellAt struct {
	Cell          ProbeCell
	Version, Date string
}

// currentCells keeps, per surface and key, the cell of the most recent run
// that carries it, in any state (the later entry wins a date tie).
func currentCells(ps []ProbeRun) map[string]map[string]CellAt {
	out := map[string]map[string]CellAt{}
	for _, p := range ps {
		if out[p.Surface] == nil {
			out[p.Surface] = map[string]CellAt{}
		}
		v, _, _ := strings.Cut(p.SurfaceVersion, "+")
		for k, c := range p.Cells {
			if cur, ok := out[p.Surface][k]; !ok || p.Date >= cur.Date {
				out[p.Surface][k] = CellAt{Cell: c, Version: v, Date: p.Date}
			}
		}
	}
	return out
}

// MergeProbe appends a run; only the same surface, version and date replaces.
func MergeProbe(ps []ProbeRun, p ProbeRun) []ProbeRun {
	for i, q := range ps {
		if q.Surface == p.Surface && q.SurfaceVersion == p.SurfaceVersion && q.Date == p.Date {
			out := slices.Clone(ps)
			out[i] = p
			return out
		}
	}
	return append(slices.Clone(ps), p)
}

// capabilities lists the capabilities a provider's column can exercise.
func capabilities(rows []ParityRow, p Provider) []string {
	var out []string
	for _, r := range rows {
		if r.For(p) != NotApplicable {
			out = append(out, r.Capability)
		}
	}
	return out
}

// ValidateProbes checks every run of one provider against the schema; evidence paths resolve
// under root. All problems come back joined, each wrapping ErrProbeSchema.
func ValidateProbes(prov Provider, ps []ProbeRun, rows []ParityRow, root string) error {
	var errs []error
	fail := func(p ProbeRun, key, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%w: %s %s %s [%s]: %s", ErrProbeSchema, p.Surface, p.SurfaceVersion, p.Date, key, fmt.Sprintf(format, a...)))
	}
	required := capabilities(rows, prov)
	for _, p := range ps {
		if !slices.Contains(probeSurfaces[prov], p.Surface) {
			fail(p, "surface", "unknown surface")
		}
		if _, err := time.Parse("2006-01-02", p.Date); err != nil {
			fail(p, "date", "not an ISO date")
		}
		if p.SurfaceVersion == "" || p.CerneVersion == "" || p.Plan == "" {
			fail(p, "run", "surface_version, cerne_version and plan are required")
		}
		if p.Partial {
			if len(p.Cells) == 0 {
				fail(p, "cells", "partial run with no cell")
			}
		} else {
			for _, c := range required {
				if _, ok := p.Cells[c]; !ok {
					fail(p, c, "capability omitted")
				}
			}
		}
		keys := make([]string, 0, len(p.Cells))
		for k := range p.Cells {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !slices.Contains(required, k) && !strings.HasPrefix(k, "source:") && !strings.HasPrefix(k, "payload:") {
				fail(p, k, "key is neither a %s capability nor a source:/payload: key", prov)
				continue
			}
			if msg := checkCell(p.Cells[k], k, root); msg != "" {
				fail(p, k, "%s", msg)
			}
		}
	}
	return errors.Join(errs...)
}

// checkCell returns what is wrong with one cell ("" when nothing is).
func checkCell(c ProbeCell, key, root string) string {
	if !slices.Contains(probeStates, c.State) {
		return fmt.Sprintf("state %q is not one of %v", c.State, probeStates)
	}
	if c.State == "not_run" {
		if strings.TrimSpace(c.Note) == "" {
			return "not_run needs a note with the reason"
		}
		return ""
	}
	path, frag, hasFrag := strings.Cut(c.Evidence, "#")
	abs := filepath.Join(root, filepath.FromSlash(path))
	if rel, err := filepath.Rel(root, abs); path == "" || err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Sprintf("evidence %q is not a path under the repository", c.Evidence)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return fmt.Sprintf("evidence file %q does not exist", path)
	}
	if c.State != "verified" {
		return ""
	}
	if !hasFrag || frag == "" {
		return "verified evidence must be <effects.json>#<key>"
	}
	var effects map[string]struct {
		Seen string `json:"seen"`
	}
	if err := json.Unmarshal(raw, &effects); err != nil {
		return fmt.Sprintf("evidence %q is not an effects file", path)
	}
	if strings.TrimSpace(effects[frag].Seen) == "" {
		return fmt.Sprintf("effects entry %q has no seen proof of the effect on the agent", frag)
	}
	return ""
}

// CheckColumnBacked requires, on the current cells of each surface, at least one
// verified surface for every Copilot capability not degraded in parity.go, and
// every failed surface named in its cell's note.
func CheckColumnBacked(ps []ProbeRun, rows []ParityRow) error {
	latest := currentCells(ps)
	surfaces := make([]string, 0, len(latest))
	for s := range latest {
		surfaces = append(surfaces, s)
	}
	sort.Strings(surfaces)
	var errs []error
	for _, r := range rows {
		if r.Copilot == NotApplicable {
			continue
		}
		verified := false
		for _, s := range surfaces {
			c := latest[s][r.Capability].Cell
			verified = verified || c.State == "verified"
			if c.State == "failed" && !strings.Contains(c.Note, s) {
				errs = append(errs, fmt.Errorf("%w: %q failed on %s but its note does not name the surface", ErrProbeSchema, r.Capability, s))
			}
		}
		if d, _ := r.Degraded(ProviderCopilot); !d && !verified {
			errs = append(errs, fmt.Errorf("%w: %q is not degraded for Copilot but no surface verified it", ErrProbeSchema, r.Capability))
		}
	}
	return errors.Join(errs...)
}

// CheckCodexColumn is the contradiction rule (F-0659 crit. 5): the current
// cell of a surface must not be failed or degraded on a capability that
// parity.go does not degrade for Codex, and a degraded row states its reason.
// A cell that was not reached stays not_run: absence of proof never fails.
func CheckCodexColumn(ps []ProbeRun, rows []ParityRow) error {
	current := currentCells(ps)
	surfaces := make([]string, 0, len(current))
	for s := range current {
		surfaces = append(surfaces, s)
	}
	sort.Strings(surfaces)
	var errs []error
	for _, r := range rows {
		if r.Codex == NotApplicable {
			continue
		}
		if d, reason := r.Degraded(ProviderCodex); d {
			if strings.TrimSpace(reason) == "" {
				errs = append(errs, fmt.Errorf("%w: %q is degraded for Codex without a reason", ErrProbeSchema, r.Capability))
			}
			continue
		}
		for _, s := range surfaces {
			if st := current[s][r.Capability].Cell.State; st == "failed" || st == "degraded" {
				errs = append(errs, fmt.Errorf("%w: %q is covered for Codex but its cell on %s is %s", ErrProbeSchema, r.Capability, s, st))
			}
		}
	}
	return errors.Join(errs...)
}
