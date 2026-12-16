package server

import (
	"net/http"
	"os"

	"github.com/henriquesakata/cerne/internal/harness"
)

// harnessHome resolves the user layer's home directory; a test overrides it so
// fixtures never read the developer's real ~ (F-0251).
var harnessHome = func() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

// harnessCopilotHome resolves the Copilot user layer (COPILOT_HOME or
// <home>/.copilot); a test overrides it like harnessHome.
var harnessCopilotHome = func() string { return harness.CopilotHomeDir(harnessHome()) }

// handleHarness returns the effective harness inventory of the project
// (F-0251): strictly read-only, degraded layers reported in the payload —
// never an empty error page.
func handleHarness(w http.ResponseWriter, repoDir, projDir string) {
	inv := harness.Inspect(harness.Options{ProjDir: projDir, RepoDir: repoDir, Home: harnessHome(), CopilotHome: harnessCopilotHome()})
	writeJSON(w, http.StatusOK, inv)
}
