// Package skills holds the canonical skill tree at the repo root, where the
// Claude Code and Agent Plugins plugins load it from, and embeds it so the
// binary ships the very same files (F-0626).
package skills

import "embed"

// FS is the embedded skill tree.
//
//go:embed cerne-authoring/SKILL.md cerne-authoring/reference/*.md cerne-self-learning/SKILL.md superpowers
var FS embed.FS
