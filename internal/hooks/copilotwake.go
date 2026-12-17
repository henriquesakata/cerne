package hooks

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
)

// CopilotWakeRegistry is the file the extension writes in the session folder
// (session.workspacePath) and the channel reads to find its socket (F-0640).
const CopilotWakeRegistry = "cerne-wake.json"

// copilotExtensionFile is where the install writes the extension.
const copilotExtensionFile = ".github/extensions/cerne/extension.mjs"

//go:embed assets/copilot-wake.mjs
var copilotWakeExtension []byte

// SymlinkOnPath returns the first component of rel (slash-separated, under
// projDir) that exists and is a symlink, or "".
func SymlinkOnPath(projDir, rel string) string {
	cur := projDir
	var seen []string
	for _, c := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, c)
		seen = append(seen, c)
		if fi, err := os.Lstat(cur); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return strings.Join(seen, "/")
		}
	}
	return ""
}

const copilotWakeNote = copilotExtensionFile + " opens a turn in an idle Copilot session (CLI and app) for a channel message addressed to it. " +
	"The Copilot CLI runs it only with experimental features on (--experimental or /settings experimental on); the app runs it without. " +
	`Both need a trusted folder and "Yes, and always allow" on its launch prompt. ` +
	"A session in allow-all is not woken (the app turns allow-all on at the first message); --allow-all-tools alone is invisible to the extension, so use --yolo for allow-all with the channel. " +
	"Commit it so app sessions get it."

// installCopilotExtension writes the wake extension whole (F-0640), refusing
// to write through a symlink.
func installCopilotExtension(projDir string) Result {
	r := Result{Asset: "copilot: wake"}
	if link := SymlinkOnPath(projDir, copilotExtensionFile); link != "" {
		r.Status, r.Note = StatusSkipped, link+" is a symlink — not written through; copy the extension there by hand: cerne ships it as "+copilotExtensionFile
		return r
	}
	st, err := writeIfChanged(filepath.Join(projDir, filepath.FromSlash(copilotExtensionFile)), copilotWakeExtension)
	if err != nil {
		r.Status, r.Note = StatusSkipped, "cannot write "+copilotExtensionFile+": "+err.Error()
		return r
	}
	r.Status, r.Note = st, copilotWakeNote
	if st == StatusUpdated {
		r.Note += " cerne-managed file rewritten whole — local edits are not kept."
	}
	return r
}
