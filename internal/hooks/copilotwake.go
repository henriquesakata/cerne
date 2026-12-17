package hooks

import _ "embed"

// CopilotWakeRegistry is the file the extension writes in the session folder
// (session.workspacePath) and the channel reads to find its socket (F-0640).
const CopilotWakeRegistry = "cerne-wake.json"

// copilotExtensionFile is where the install writes the extension.
const copilotExtensionFile = ".github/extensions/cerne/extension.mjs"

//go:embed assets/copilot-wake.mjs
var copilotWakeExtension []byte
