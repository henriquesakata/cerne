package hooks

import (
	"bytes"
	"os"
	"path/filepath"
)

// CopilotHooksState compares .github/hooks/cerne.json with what the install
// writes (FileOK / FileDivergent / FileMissing); an unreadable file counts as
// ok — the check never flags what it cannot read.
func CopilotHooksState(projDir string) string {
	disk, err := os.ReadFile(filepath.Join(projDir, filepath.FromSlash(copilotHooksFile)))
	if os.IsNotExist(err) {
		return FileMissing
	}
	want, wErr := copilotHooksBytes()
	if err != nil || wErr != nil || bytes.Equal(disk, want) {
		return FileOK
	}
	return FileDivergent
}

// CopilotMCPState compares the cerne server of the root .mcp.json with the one
// the install writes.
func CopilotMCPState(projDir string) string {
	return mcpServerState(filepath.Join(projDir, ".mcp.json"), copilotMCPServer())
}
