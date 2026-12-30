package hooks

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/henriquesakata/cerne/internal/telemetry"
)

// TrustState is whether the Copilot trusts a project folder (F-0638).
type TrustState int

const (
	// TrustUnknown: config.json is missing, unreadable, invalid or has no
	// trustedFolders key — nothing can be said.
	TrustUnknown TrustState = iota
	TrustUntrusted
	TrustTrusted
)

// CopilotHomeDir resolves the Copilot user layer: $COPILOT_HOME when set,
// else <home>/.copilot, else "" (no home to anchor it).
func CopilotHomeDir(home string) string {
	if v := os.Getenv("COPILOT_HOME"); v != "" {
		return v
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".copilot")
}

// CopilotTrust reads the folder trust the Copilot keeps in
// <copilotHome>/config.json and returns the state with the file it read. It
// only reads: the file also holds the logged-in users, so only trustedFolders
// is decoded and nothing else leaves this function. A doubt between trusted
// and untrusted is trusted: a false warning teaches to ignore the warning.
func CopilotTrust(projDir, copilotHome string) (TrustState, string) {
	path := filepath.Join(copilotHome, "config.json")
	if os.Getenv("COPILOT_ALLOW_ALL") == "true" {
		return TrustTrusted, path
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return TrustUnknown, path
	}
	var doc struct {
		TrustedFolders *[]string `json:"trustedFolders"`
	}
	if json.Unmarshal(dropLineComments(raw), &doc) != nil || doc.TrustedFolders == nil {
		return TrustUnknown, path
	}
	folders := trustCandidates(projDir)
	for _, e := range *doc.TrustedFolders {
		e = resolveDir(e)
		for _, f := range folders {
			if rel, err := filepath.Rel(e, f); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return TrustTrusted, path
			}
		}
	}
	return TrustUntrusted, path
}

// CopilotTrustFix is the manual step shared by the install line, the harness
// item and the agent shell notice.
func CopilotTrustFix() string {
	return `trust the folder yourself: in the Copilot app choose "Always trust" for it; in the Copilot CLI pick the option of the trust prompt that remembers the folder for future sessions`
}

// dropLineComments removes the lines whose first non-blank text is "//": the
// Copilot starts config.json with them.
func dropLineComments(raw []byte) []byte {
	var out [][]byte
	for _, l := range bytes.Split(raw, []byte("\n")) {
		if !bytes.HasPrefix(bytes.TrimSpace(l), []byte("//")) {
			out = append(out, l)
		}
	}
	return bytes.Join(out, []byte("\n"))
}

func resolveDir(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// trustCandidates are the folders whose trust counts: the project, its git
// worktree root and the main worktree (the parent of the git common dir),
// from one git process. A git failure leaves the project alone.
func trustCandidates(projDir string) []string {
	proj := resolveDir(projDir)
	out := []string{proj}
	cmd := exec.Command("git", "rev-parse", "--show-toplevel", "--git-common-dir")
	cmd.Dir = proj
	done := telemetry.Git()
	b, err := cmd.Output()
	done()
	if err != nil {
		return out
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 {
		return out
	}
	out = append(out, resolveDir(strings.TrimSpace(lines[0])))
	common := strings.TrimSpace(lines[1])
	if !filepath.IsAbs(common) {
		common = filepath.Join(proj, common)
	}
	return append(out, filepath.Dir(resolveDir(common)))
}
