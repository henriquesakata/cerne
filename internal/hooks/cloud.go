package hooks

import (
	"bytes"
	"net"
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
// change.
const cloudPullScript = `[ -n "${CERNE_SSH_DIR:-}${CERNE_GIT_TOKEN:-}" ] || exit 0
root=${CERNE_CLOUD_ROOT:-/opt/cerne}
export CERNE_CACHE_DIR="$root/cache" CERNE_DATA_DIR="$root/data"
mkdir -p "$CERNE_CACHE_DIR" "$CERNE_DATA_DIR"
echo "CERNE_CACHE_DIR=$CERNE_CACHE_DIR" >> "$GITHUB_ENV"
echo "CERNE_DATA_DIR=$CERNE_DATA_DIR" >> "$GITHUB_ENV"
cerne pull
git checkout -- .
`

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
