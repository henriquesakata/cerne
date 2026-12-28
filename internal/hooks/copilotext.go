package hooks

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// CopilotExtensionAsset names the install line about the wake extension older
// releases wrote (F-0769).
const CopilotExtensionAsset = "copilot: extension"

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

// copilotExtensionFile is the extension releases up to 0.23.1 wrote.
const copilotExtensionFile = ".github/extensions/cerne/extension.mjs"

// copilotExtensionSums are the sha256 of every content cerne published for it.
// refresh's tests tie them to its known contents (refresh imports this
// package).
var copilotExtensionSums = []string{
	"528f3333e5fdd4f2daba62e0c114af390e24541c1b49a19d8d58d1b7c36949e6",
	"682137dccce44d4a31cd3d769694caa96932f0e05a451f8a91cca36b2bcc646f",
}

// CopilotExtensionSums returns the published hashes of the retired extension.
func CopilotExtensionSums() []string { return slices.Clone(copilotExtensionSums) }

// removeCopilotExtension deletes the extension an older release wrote, or says
// why it stays; no result when the project has none. Deleting cannot be
// undone, so any doubt keeps the file.
func removeCopilotExtension(projDir string) []Result {
	file := filepath.Join(projDir, filepath.FromSlash(copilotExtensionFile))
	if _, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	tracked, gitErr := gitback.TrackedUnder(projDir, copilotExtensionFile)
	command := "rm " + copilotExtensionFile
	if tracked {
		command = "git rm " + copilotExtensionFile
	}
	reason := ""
	switch link, edited := SymlinkOnPath(projDir, copilotExtensionFile), extensionContent(file); {
	case link != "":
		reason = link + " is a symlink"
	case edited != "":
		reason = edited
	case tracked:
		reason = "it is tracked by git"
	case gitErr != nil:
		reason = "cannot tell whether git tracks it (" + gitErr.Error() + ")"
	case gitback.NestedRepo(projDir, path.Dir(copilotExtensionFile)):
		reason = "it is inside another git repository"
	default:
		if err := os.Remove(file); err != nil {
			reason = "could not delete it (" + err.Error() + ")"
			break
		}
		_ = os.Remove(filepath.Dir(file)) // only when the delete emptied it
		return []Result{{Asset: CopilotExtensionAsset, Status: StatusRemoved, Note: "deleted " + copilotExtensionFile + ": cerne no longer uses it"}}
	}
	return []Result{{Asset: CopilotExtensionAsset, Status: StatusSkipped,
		Note: "cerne no longer uses " + copilotExtensionFile + ", kept because " + reason + "; to remove it by hand: " + command}}
}

// extensionContent is why the file is not a published, untouched copy, "" when
// it is one.
func extensionContent(path string) string {
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return "it is not a regular file cerne can read"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "cannot read it (" + err.Error() + ")"
	}
	sum := sha256.Sum256(raw)
	if !slices.Contains(copilotExtensionSums, hex.EncodeToString(sum[:])) {
		return "it is not a version cerne published"
	}
	return ""
}
