package hooks

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/henriquesakata/cerne/internal/gitback"
)

// Setup-step scripts of the Copilot cloud agent's copilot-setup-steps.yml
// (F-0627). Each one is the exact text of a step's `run: |` block. Per-backend
// values arrive through the step's env: (CERNE_VERSION, CERNE_BACKEND_AUTH,
// CERNE_BACKEND_HOST, CERNE_BACKEND_PORT and the secrets), never by splicing
// text. CERNE_CLOUD_ROOT exists for tests only: the generated file never sets
// it. They run under `bash --noprofile --norc -eo pipefail` and stay bash 3.2
// compatible.

// cloudGitHubHostKey is the github.com ed25519 host key line, the same one
// .github/workflows/pin.yml writes.
const cloudGitHubHostKey = "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"

// cloudInstallScript puts the cerne release in /usr/local/bin/cerne. install.sh
// never uses sudo, so it installs into a temp dir first.
const cloudInstallScript = `ref=${CERNE_VERSION:-main}
tmp=$(mktemp -d "${RUNNER_TEMP:-/tmp}/cerne.XXXXXX")
curl -fsSL -o "$tmp/install.sh" "https://raw.githubusercontent.com/henriquesakata/cerne/$ref/install.sh"
CERNE_INSTALL_DIR="$tmp/bin" sh "$tmp/install.sh"
sudo install -m 0755 "$tmp/bin/cerne" /usr/local/bin/cerne
`

// cloudCredentialScript mounts the backend credential under /opt/cerne.
const cloudCredentialScript = `root=${CERNE_CLOUD_ROOT:-/opt/cerne}
sudo mkdir -p "$root"
sudo chown "$(id -u):$(id -g)" "$root"
if [ "${CERNE_BACKEND_AUTH:-ssh}" = ssh ]; then
  secret=CERNE_DOCS_DEPLOY_KEY
  value=${CERNE_DOCS_DEPLOY_KEY:-}
else
  secret=CERNE_GIT_TOKEN
  value=${CERNE_GIT_TOKEN:-}
fi
if [ -z "$value" ]; then
  echo "::notice::$secret is not set: add it under Settings → Secrets and variables → Agents; .docs/ stays empty"
  exit 0
fi
if [ "${CERNE_BACKEND_AUTH:-ssh}" = ssh ]; then
  umask 077
  mkdir -p "$root/ssh"
  printf '%s\n' "$CERNE_DOCS_DEPLOY_KEY" > "$root/ssh/id_ed25519"
  chmod 600 "$root/ssh/id_ed25519"
  if [ "$CERNE_BACKEND_HOST" = github.com ] && [ "$CERNE_BACKEND_PORT" = 22 ]; then
    echo '` + cloudGitHubHostKey + `' > "$root/ssh/known_hosts"
  else
    ssh-keyscan -p "$CERNE_BACKEND_PORT" "$CERNE_BACKEND_HOST" > "$root/ssh/known_hosts"
    if [ ! -s "$root/ssh/known_hosts" ]; then
      echo "::error::ssh-keyscan returned no host key for $CERNE_BACKEND_HOST:$CERNE_BACKEND_PORT"
      exit 1
    fi
  fi
  echo "CERNE_SSH_DIR=$root/ssh" >> "$GITHUB_ENV"
fi
`

// cloudPullScript materializes .docs/ and puts back every tracked file the
// pull touched (docs.lock, renewed copies), so only .docs/ and ignored files
// change. Before that restore it writes the agent guide, so a renewed copy of
// a committed guide goes back to the project's version: Copilot's
// .github/instructions, and the skills where the project's agents read them,
// in .claude/skills when the repository commits Claude Code's settings and in
// .github/skills when it does not (F-0630). It excludes the new files in this
// checkout only (NUL-separated, so no path comes out quoted, and anchored at
// the root): the agent reads the guide from its first turn and its commits
// never carry it.
const cloudPullScript = `[ -n "${CERNE_SSH_DIR:-}${CERNE_GIT_TOKEN:-}" ] || exit 0
root=${CERNE_CLOUD_ROOT:-/opt/cerne}
export CERNE_CACHE_DIR="$root/cache" CERNE_DATA_DIR="$root/data"
mkdir -p "$CERNE_CACHE_DIR" "$CERNE_DATA_DIR"
echo "CERNE_CACHE_DIR=$CERNE_CACHE_DIR" >> "$GITHUB_ENV"
echo "CERNE_DATA_DIR=$CERNE_DATA_DIR" >> "$GITHUB_ENV"
cerne pull
cerne skill install
git checkout -- .
exclude=$(git rev-parse --git-path info/exclude)
mkdir -p "$(dirname "$exclude")"
git ls-files -z --others --exclude-standard | tr '\0' '\n' | sed 's|^|/|' >> "$exclude"
`

const cloudRoot = "/opt/cerne"

const (
	cloudWorkflowFile = ".github/workflows/copilot-setup-steps.yml"
	cloudMarker       = "# Managed by cerne hook install --cloud"
)

// cloudWorkflowTmpl is the workflow. The job must be named copilot-setup-steps
// and takes only the keys below (R-0227); the scripts are spliced in by
// indent, never rendered.
var cloudWorkflowTmpl = template.Must(template.New("cloud").Funcs(template.FuncMap{
	"indent": func(s string) string {
		return "          " + strings.ReplaceAll(strings.TrimSuffix(s, "\n"), "\n", "\n          ") + "\n"
	},
}).Parse(cloudMarker + `
# Rewritten whole by "cerne hook install --provider copilot --cloud". Remove the marker line to keep your own edits.
name: Copilot Setup Steps
on:
  workflow_dispatch:
  push:
    paths:
      - ` + cloudWorkflowFile + `
  pull_request:
    paths:
      - ` + cloudWorkflowFile + `
jobs:
  copilot-setup-steps:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@v4
      - name: Install cerne
        shell: bash
{{- if .Tag}}
        env:
          CERNE_VERSION: {{.Tag}}
{{- end}}
        run: |
{{indent .Install}}
      - name: Mount the backend credential
        shell: bash
        env:
          CERNE_BACKEND_AUTH: {{.Auth}}
{{- if eq .Auth "ssh"}}
          CERNE_BACKEND_HOST: {{.Host}}
          CERNE_BACKEND_PORT: "{{.Port}}"
          CERNE_DOCS_DEPLOY_KEY: ${{"{{"}} secrets.CERNE_DOCS_DEPLOY_KEY {{"}}"}}
{{- else}}
          CERNE_GIT_TOKEN: ${{"{{"}} secrets.CERNE_GIT_TOKEN {{"}}"}}
{{- end}}
        run: |
{{indent .Credential}}
      - name: Materialize .docs/
        shell: bash
{{- if ne .Auth "ssh"}}
        env:
          CERNE_GIT_TOKEN: ${{"{{"}} secrets.CERNE_GIT_TOKEN {{"}}"}}
{{- end}}
        run: |
{{indent .Pull}}`))

// copilotCloudWorkflow renders the cloud agent's setup-steps workflow for
// backend. tag, when not empty, pins the cerne release the steps install.
func copilotCloudWorkflow(backend, tag string) ([]byte, error) {
	data := map[string]string{
		"Tag": tag, "Auth": "https",
		"Install": cloudInstallScript, "Credential": cloudCredentialScript, "Pull": cloudPullScript,
	}
	if hp := gitback.SSHHostPort(backend); hp != "" {
		host, port, err := net.SplitHostPort(hp)
		if err != nil {
			return nil, err
		}
		data["Auth"], data["Host"], data["Port"] = "ssh", host, port
	}
	var b bytes.Buffer
	if err := cloudWorkflowTmpl.Execute(&b, data); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// InstallCopilotCloud writes the cloud agent's setup-steps workflow and returns
// the install lines for it: the file's own, the MCP block for the repository
// settings, the firewall and the sandbox notes. backend and tag come from the
// caller (the hooks package reads neither .cernerc nor the build version).
func InstallCopilotCloud(projDir, backend, tag string) []Result {
	const asset = "copilot: cloud setup steps"
	dst := filepath.Join(projDir, filepath.FromSlash(cloudWorkflowFile))
	out, err := copilotCloudWorkflow(backend, tag)
	var file Result
	switch raw, rErr := os.ReadFile(dst); {
	case err != nil:
		file = Result{Asset: asset, Status: StatusSkipped, Note: "cannot render the workflow: " + err.Error()}
	case rErr == nil && !bytes.HasPrefix(raw, []byte(cloudMarker+"\n")):
		steps := string(out)
		if i := strings.Index(steps, "    steps:\n"); i >= 0 {
			steps = steps[i:]
		}
		file = Result{Asset: asset, Status: StatusSkipped, Note: cloudWorkflowFile + " exists without the cerne marker, so it is left as it is — merge these steps (Install cerne, Mount the backend credential, Materialize .docs/) into its copilot-setup-steps job by hand:\n" + steps}
	default:
		st, wErr := writeIfChanged(dst, out)
		file = Result{Asset: asset, Status: st}
		if wErr != nil {
			file = Result{Asset: asset, Status: StatusSkipped, Note: "cannot write: " + wErr.Error()}
		} else if st == StatusUpdated {
			file.Note = "cerne-managed file rewritten whole — local edits are not kept; remove its first line to keep your own"
		}
	}

	host := gitback.RemoteHost(backend)
	ssh := gitback.SSHHostPort(backend) != ""
	secrets := "create the secret CERNE_DOCS_DEPLOY_KEY (a deploy key with write access to the backend, because the agent also writes notes and work) under Settings → Secrets and variables → Agents"
	if !ssh {
		secrets = "create the secrets COPILOT_MCP_CERNE_GIT_TOKEN (read by the MCP server) and CERNE_GIT_TOKEN (read by the setup steps) with a token that can write to the backend, under Settings → Secrets and variables → Agents"
	}
	firewall := "the cloud agent's firewall does not cover the setup steps or the MCP server, so " + host + " needs the allowlist (Settings → Copilot → Internet access → Custom allowlist, under Copilot in the cloud) only for the cerne commands the agent runs through Bash, such as push and work start."
	if ssh && host != "github.com" {
		firewall += " The setup steps read the host key of " + host + " with ssh-keyscan, which trusts the first answer."
	}
	return []Result{
		file,
		{Asset: "copilot: cloud agent MCP", Status: StatusSkipped, Note: "paste this block in the repository settings (Settings → Copilot → MCP servers); its env points at the clone the setup steps mount under " + cloudRoot + ". " + secrets + ":\n" + copilotCloudMCPBlock(backend)},
		{Asset: "copilot: cloud firewall", Status: StatusSkipped, Note: firewall},
		{Asset: "copilot: cloud sandbox", Status: StatusSkipped, Note: "the setup steps run only in GitHub Actions sessions: pick Actions, not Cloud, in the environment selector when you start the session; a session in the default cloud sandbox starts without cerne"},
	}
}

// copilotCloudMCPBlock is the settings block for the cloud agent: the server
// the .mcp.json carries, as a local one, with the env that finds the clone and
// the credential the setup steps mount (the cloud passes a secret to the MCP
// server only as COPILOT_MCP_*, R-0228).
func copilotCloudMCPBlock(backend string) string {
	server := copilotMCPServer()
	server["type"] = "local"
	env := map[string]any{"CERNE_CACHE_DIR": cloudRoot + "/cache", "CERNE_DATA_DIR": cloudRoot + "/data"}
	if gitback.SSHHostPort(backend) != "" {
		env["CERNE_SSH_DIR"] = cloudRoot + "/ssh"
	} else {
		env["CERNE_GIT_TOKEN"] = "$COPILOT_MCP_CERNE_GIT_TOKEN"
	}
	server["env"] = env
	raw, _ := marshalIndentNoHTML(map[string]any{"mcpServers": map[string]any{"cerne": server}}, "", "  ")
	return string(raw)
}
