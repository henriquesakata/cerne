package hooks

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestInstall_CreatesWhenAbsent (C7): with no .claude/, install writes the
// script and a fresh settings.json wiring the hook; both report created.
func TestInstall_CreatesWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "hooks", hookScript)); err != nil {
		t.Fatalf("script not installed: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), hookScript) {
		t.Fatalf("settings.json missing hook wiring:\n%s", b)
	}
	if !isValidJSON(b) {
		t.Fatalf("settings.json is not valid JSON:\n%s", b)
	}
	for _, r := range results {
		if gitHookAsset(r.Asset) {
			continue // skipped outside a real git repo (F-0173) — has its own test
		}
		if r.Status != StatusCreated {
			t.Errorf("%s: status=%s, want created", r.Asset, r.Status)
		}
	}
}

// TestInstall_MergesPreservingExisting (C7): a user's existing hooks and other
// top-level keys survive the merge; our PostToolUse entry is added.
func TestInstall_MergesPreservingExisting(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	pre := `{
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {
    "SessionStart": [{"hooks":[{"type":"command","command":"echo hi"}]}],
    "PreToolUse": [{"matcher":"Write","hooks":[{"type":"command","command":"echo w"}]}]
  }
}`
	if err := os.WriteFile(filepath.Join(claude, "settings.json"), []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(filepath.Join(claude, "settings.json"))
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("merged settings.json invalid: %v\n%s", err, b)
	}
	if _, ok := got["permissions"]; !ok {
		t.Errorf("top-level 'permissions' key lost:\n%s", b)
	}
	hooks, _ := got["hooks"].(map[string]any)
	if _, ok := hooks["SessionStart"]; !ok {
		t.Errorf("existing SessionStart hook lost:\n%s", b)
	}
	if _, ok := hooks["PreToolUse"]; !ok {
		t.Errorf("existing PreToolUse hook lost:\n%s", b)
	}
	if !strings.Contains(string(b), hookScript) {
		t.Errorf("our hook not added:\n%s", b)
	}
	// preserved the user's command payloads
	if !strings.Contains(string(b), "echo hi") || !strings.Contains(string(b), "echo w") {
		t.Errorf("user hook commands lost:\n%s", b)
	}
}

// TestInstall_Idempotent (C7): a second install changes nothing and never
// duplicates the wiring.
func TestInstall_Idempotent(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if gitHookAsset(r.Asset) {
			continue // skipped outside a real git repo (F-0173) — has its own test
		}
		if r.Status != StatusUnchanged {
			t.Errorf("second install %s: status=%s, want unchanged", r.Asset, r.Status)
		}
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if n := strings.Count(string(b), hookScript); n != 1 {
		t.Errorf("hook wired %d times, want 1:\n%s", n, b)
	}
}

// TestInstall_FailsOnCorruptJSON (C7): a corrupt settings.json is fail-closed —
// install errors and leaves the file untouched.
func TestInstall_FailsOnCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("{ this is not json ")
	sp := filepath.Join(claude, "settings.json")
	if err := os.WriteFile(sp, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err == nil {
		t.Fatalf("expected error on corrupt settings.json")
	}
	b, _ := os.ReadFile(sp)
	if string(b) != string(corrupt) {
		t.Errorf("corrupt settings.json was modified (not fail-closed):\n%s", b)
	}
}

// TestInstall_MinimalDiff_AppendsToExistingPostToolUse (F-0106, env merge
// F-0131): merging into a rich, tracked settings.json must append ONLY the
// new Bash entry and the CERNE_ACTOR env key — every other byte (key order,
// inline objects, indentation, &/non-ASCII escaping) stays identical.
// Asserted by exact-string equality against the surgically-inserted
// expectation.
func TestInstall_MinimalDiff_AppendsToExistingPostToolUse(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	// Keys deliberately out of alphabetical order (permissions, env, hooks);
	// an inline object; a value with '&'; a non-ASCII value ("Olá").
	pre := `{
  "permissions": {"allow": ["Bash(ls:*)"], "deny": ["Read(./secret&stuff)"]},
  "env": {"GREETING": "Olá & tchau"},
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Write",
        "hooks": [
          {
            "type": "command",
            "command": "echo existing"
          }
        ]
      }
    ]
  }
}
`
	sp := filepath.Join(claude, "settings.json")
	if err := os.WriteFile(sp, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(sp)

	// The new Bash entries (provenance + work-bind), indented as siblings
	// (6 spaces) of the Write entry.
	bashBlock := `      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/register-reference-reminder.sh\""
          }
        ]
      }`
	bindBlock := `      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh\""
          }
        ]
      }`
	// The Cursor-only after-tool notes block (F-0457), after work-bind.
	afterBlock := `      {
        "matcher": "Bash|Edit|Write|Skill",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-after-tool-notes.sh\""
          }
        ]
      }`
	// The SessionStart reminder block (F-0139), inserted as a new member of the
	// hooks object after PostToolUse.
	ssBlock := `    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-register-reminder.sh\""
          }
        ]
      }
    ]`
	// The SubagentStart context block (F-0150), appended after SessionStart.
	sbBlock := `    "SubagentStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-subagent-context.sh\""
          }
        ]
      }
    ]`
	// The PreToolUse work-gate block (F-0151), appended after SubagentStart.
	preBlock := `    "PreToolUse": [
      {
        "matcher": "Edit|Write",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-gate.sh\""
          }
        ]
      },
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-tool-notes.sh\""
          }
        ]
      }
    ]`
	// The Stop closeout block (F-0171), appended after PreToolUse.
	stopBlock := `    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-stop-closeout.sh\""
          }
        ]
      }
    ]`
	// The PreCompact block (F-0368), appended after Stop.
	pcBlock := `    "PreCompact": [
      {
        "matcher": "manual|auto",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-precompact.sh\""
          }
        ]
      }
    ]`
	// The UserPromptSubmit block (B-0020), appended after PreCompact.
	upBlock := `    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-prompt-notes.sh\"",
            "timeout": 5
          }
        ]
      }
    ]`
	// The PostToolUseFailure binder (F-0642), appended after UserPromptSubmit.
	pfBlock := `    "PostToolUseFailure": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh\""
          }
        ]
      }
    ]`
	// Minimal diff: the Write entry's closing brace gains a comma; the Bash
	// blocks (provenance + work-bind) are inserted before PostToolUse's closing
	// bracket; the SessionStart, SubagentStart and PreToolUse members are
	// appended to the hooks object; the CERNE_ACTOR key is appended inside the
	// existing inline env object. Nothing else moves.
	want := strings.Replace(pre, "\n      }\n    ]", "\n      },\n"+bashBlock+",\n"+bindBlock+",\n"+afterBlock+"\n    ]", 1)
	want = strings.Replace(want, "\n    ]\n  }\n}", "\n    ],\n"+ssBlock+",\n"+sbBlock+",\n"+preBlock+",\n"+stopBlock+",\n"+pcBlock+",\n"+upBlock+",\n"+pfBlock+"\n  }\n}", 1)
	want = strings.Replace(want, `"env": {"GREETING": "Olá & tchau"},`,
		"\"env\": {\"GREETING\": \"Olá & tchau\",\n    \"CERNE_ACTOR\": \"agent\"},", 1)

	if string(got) != want {
		t.Fatalf("merge was not a minimal diff.\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if !isValidJSON(got) {
		t.Fatalf("merged settings.json is not valid JSON:\n%s", got)
	}
	// Escaping preserved: literal '&' and non-ASCII survive untouched (a map
	// round-trip through json.MarshalIndent would HTML-escape '&' to &).
	if strings.Contains(string(got), "\\u0026") {
		t.Errorf("'&' was HTML-escaped to \\u0026:\n%s", got)
	}
	if !strings.Contains(string(got), "secret&stuff") || !strings.Contains(string(got), "Olá & tchau") {
		t.Errorf("literal '&' / non-ASCII not preserved:\n%s", got)
	}
	// Key order preserved (would be reordered alphabetically by a map round-trip).
	permIdx := strings.Index(string(got), `"permissions"`)
	envIdx := strings.Index(string(got), `"env"`)
	hooksIdx := strings.Index(string(got), `"hooks"`)
	if !(permIdx < envIdx && envIdx < hooksIdx) {
		t.Errorf("top-level key order not preserved (perm=%d env=%d hooks=%d):\n%s", permIdx, envIdx, hooksIdx, got)
	}
}

// TestInstall_MinimalDiff_ScenarioB (F-0106): hooks exists without PostToolUse —
// the PostToolUse key is inserted into the hooks object, every other byte
// (including an inline PreToolUse entry) preserved.
func TestInstall_MinimalDiff_ScenarioB(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	pre := `{
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {
    "PreToolUse": [{"matcher":"Write","hooks":[{"type":"command","command":"echo w"}]}]
  }
}
`
	sp := filepath.Join(claude, "settings.json")
	if err := os.WriteFile(sp, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(sp)

	want := `{
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {
    "PreToolUse": [{"matcher":"Write","hooks":[{"type":"command","command":"echo w"}]},
      {
        "matcher": "Edit|Write",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-gate.sh\""
          }
        ]
      },
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-tool-notes.sh\""
          }
        ]
      }],
    "PostToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/register-reference-reminder.sh\""
          }
        ]
      },
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh\""
          }
        ]
      },
      {
        "matcher": "Bash|Edit|Write|Skill",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-after-tool-notes.sh\""
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-register-reminder.sh\""
          }
        ]
      }
    ],
    "SubagentStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-subagent-context.sh\""
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-stop-closeout.sh\""
          }
        ]
      }
    ],
    "PreCompact": [
      {
        "matcher": "manual|auto",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-precompact.sh\""
          }
        ]
      }
    ],
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-prompt-notes.sh\"",
            "timeout": 5
          }
        ]
      }
    ],
    "PostToolUseFailure": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh\""
          }
        ]
      }
    ]
  },
  "env": {
    "CERNE_ACTOR": "agent"
  }
}
`
	if string(got) != want {
		t.Fatalf("scenario B not a minimal diff.\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	// The pre-existing inline PreToolUse entry survives verbatim (its line only
	// gains the comma before the appended work-gate entry).
	if !strings.Contains(string(got), `    "PreToolUse": [{"matcher":"Write","hooks":[{"type":"command","command":"echo w"}]},`) {
		t.Errorf("inline PreToolUse entry not preserved verbatim:\n%s", got)
	}
}

// TestInstall_MinimalDiff_ScenarioC (F-0106): no hooks key — the hooks object is
// inserted into the root, other keys preserved.
func TestInstall_MinimalDiff_ScenarioC(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	pre := `{
  "permissions": {"allow": ["Bash(ls:*)"]}
}
`
	sp := filepath.Join(claude, "settings.json")
	if err := os.WriteFile(sp, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(sp)

	want := `{
  "permissions": {"allow": ["Bash(ls:*)"]},
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/register-reference-reminder.sh\""
          }
        ]
      },
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh\""
          }
        ]
      },
      {
        "matcher": "Bash|Edit|Write|Skill",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-after-tool-notes.sh\""
          }
        ]
      }
    ],
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-register-reminder.sh\""
          }
        ]
      }
    ],
    "SubagentStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-subagent-context.sh\""
          }
        ]
      }
    ],
    "PreToolUse": [
      {
        "matcher": "Edit|Write",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-gate.sh\""
          }
        ]
      },
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-tool-notes.sh\""
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-stop-closeout.sh\""
          }
        ]
      }
    ],
    "PreCompact": [
      {
        "matcher": "manual|auto",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-precompact.sh\""
          }
        ]
      }
    ],
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-prompt-notes.sh\"",
            "timeout": 5
          }
        ]
      }
    ],
    "PostToolUseFailure": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh\""
          }
        ]
      }
    ]
  },
  "env": {
    "CERNE_ACTOR": "agent"
  }
}
`
	if string(got) != want {
		t.Fatalf("scenario C not a minimal diff.\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if !strings.Contains(string(got), `  "permissions": {"allow": ["Bash(ls:*)"]},`) {
		t.Errorf("permissions line not preserved verbatim:\n%s", got)
	}
}

// TestInstall_FailsOnNonArrayPostToolUse (F-0106): a PostToolUse that is not an
// array is malformed — fail closed rather than clobber it.
func TestInstall_FailsOnNonArrayPostToolUse(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	pre := []byte(`{"hooks":{"PostToolUse":{}}}`)
	sp := filepath.Join(claude, "settings.json")
	if err := os.WriteFile(sp, pre, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err == nil {
		t.Fatalf("expected error on non-array PostToolUse")
	}
	if b, _ := os.ReadFile(sp); string(b) != string(pre) {
		t.Errorf("settings.json was modified (not fail-closed):\n%s", b)
	}
}

// TestInstall_IdempotentAfterRichMerge (F-0106): re-installing over an
// already-merged rich settings.json changes nothing (byte-identical, unchanged).
func TestInstall_IdempotentAfterRichMerge(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	pre := `{
  "env": {"GREETING": "Olá & tchau"},
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Write",
        "hooks": [{"type":"command","command":"echo existing"}]
      }
    ]
  }
}
`
	sp := filepath.Join(claude, "settings.json")
	if err := os.WriteFile(sp, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(sp)
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if gitHookAsset(r.Asset) {
			continue // skipped outside a real git repo (F-0173) — has its own test
		}
		if r.Asset == "settings.json" && r.Status != StatusUnchanged {
			t.Errorf("second install settings.json: status=%s, want unchanged", r.Status)
		}
	}
	second, _ := os.ReadFile(sp)
	if string(first) != string(second) {
		t.Errorf("second install rewrote the file:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

func isValidJSON(b []byte) bool {
	var v any
	return json.Unmarshal(b, &v) == nil
}

// TestInstall_WritesActorEnv (F-0131 crit. 11): a fresh install (no
// .claude/settings.json) writes env.CERNE_ACTOR=agent alongside the hook
// wiring — the marker `internal/app.EventActor`/`CheckHumanGate` read to tell
// an agent session apart from a human terminal.
func TestInstall_WritesActorEnv(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("settings.json invalid: %v\n%s", err, b)
	}
	env, _ := got["env"].(map[string]any)
	if env == nil || env["CERNE_ACTOR"] != "agent" {
		t.Fatalf("settings.json missing env.CERNE_ACTOR=agent:\n%s", b)
	}
}

// TestInstall_ActorEnvPreservesExistingEnvKeys (F-0131 crit. 11): installing
// over a settings.json that already has its own env keys adds CERNE_ACTOR
// without disturbing them.
func TestInstall_ActorEnvPreservesExistingEnvKeys(t *testing.T) {
	dir := t.TempDir()
	claude := filepath.Join(dir, ".claude")
	if err := os.MkdirAll(claude, 0o755); err != nil {
		t.Fatal(err)
	}
	pre := `{
  "env": {"MY_VAR": "keep-me", "OTHER": "also-keep"}
}
`
	sp := filepath.Join(claude, "settings.json")
	if err := os.WriteFile(sp, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(sp)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("merged settings.json invalid: %v\n%s", err, b)
	}
	env, _ := got["env"].(map[string]any)
	if env == nil {
		t.Fatalf("env key lost:\n%s", b)
	}
	if env["MY_VAR"] != "keep-me" || env["OTHER"] != "also-keep" {
		t.Errorf("existing env keys not preserved: %+v", env)
	}
	if env["CERNE_ACTOR"] != "agent" {
		t.Errorf("CERNE_ACTOR not added: %+v", env)
	}
}

// TestInstall_ActorEnvIdempotent: a second install over an already-marked
// settings.json changes nothing (byte-identical, unchanged status).
func TestInstall_ActorEnvIdempotent(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	sp := filepath.Join(dir, ".claude", "settings.json")
	first, _ := os.ReadFile(sp)

	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if gitHookAsset(r.Asset) {
			continue // skipped outside a real git repo (F-0173) — has its own test
		}
		if r.Asset == "settings.json" && r.Status != StatusUnchanged {
			t.Errorf("second install settings.json: status=%s, want unchanged", r.Status)
		}
	}
	second, _ := os.ReadFile(sp)
	if string(first) != string(second) {
		t.Errorf("second install rewrote the file:\n--- first ---\n%s\n--- second ---\n%s", first, second)
	}
}

// TestInstall_NoLifecycleReminder (F-0426 crit. 6): the retired lifecycle
// reminder is neither installed nor wired — the CLI prints that guidance —
// and a settings.json wired before F-0426 keeps its old entry untouched (the
// install only appends; the entry calls a silent no-op), idempotently.
func TestInstall_NoLifecycleReminder(t *testing.T) {
	const retired = "cerne-lifecycle-reminder.sh"
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "hooks", retired)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("retired lifecycle script installed: %v", err)
	}
	settings := filepath.Join(dir, ".claude", "settings.json")
	b, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), retired) {
		t.Fatalf("settings.json still wires the retired reminder:\n%s", b)
	}

	old := t.TempDir()
	oldSettings := filepath.Join(old, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(oldSettings), 0o755); err != nil {
		t.Fatal(err)
	}
	pre := `{"hooks": {"PostToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/` + retired + `\""}]}]}}`
	if err := os.WriteFile(oldSettings, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(old); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(oldSettings); strings.Count(string(b), retired) != 1 {
		t.Fatalf("install touched the pre-F-0426 entry (want it once, untouched):\n%s", b)
	}
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if gitHookAsset(r.Asset) {
			continue // skipped outside a real git repo (F-0173) — has its own test
		}
		if r.Status != StatusUnchanged {
			t.Errorf("%s: status=%s, want up to date", r.Asset, r.Status)
		}
	}
}

// TestInstall_WiresStopCloseout (F-0171 crit. 6): the Stop closeout script is
// installed and wired as a Stop event entry, idempotently.
func TestInstall_WiresStopCloseout(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude", "hooks", stopScript)); err != nil {
		t.Fatalf("stop script not installed: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), stopScript) || !strings.Contains(string(b), `"Stop"`) {
		t.Fatalf("settings.json missing Stop wiring:\n%s", b)
	}
	results, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if gitHookAsset(r.Asset) {
			continue // skipped outside a real git repo (F-0173) — has its own test
		}
		if r.Status != StatusUnchanged {
			t.Errorf("%s: status=%s, want up to date", r.Asset, r.Status)
		}
	}
}

// TestInstall_CommitTrailerGitHook (F-0173 crit. 5): the prepare-commit-msg
// wrapper is written only into a free slot of a git repo without a custom
// core.hooksPath; a foreign hook or a custom hooksPath is never clobbered
// (skipped, with the integration snippet as the note); a second install is
// idempotent.
func TestInstall_CommitTrailerGitHook(t *testing.T) {
	find := func(rs []Result, asset string) (Result, bool) {
		for _, r := range rs {
			if r.Asset == asset {
				return r, true
			}
		}
		return Result{}, false
	}

	t.Run("free slot", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
			t.Fatal(err)
		}
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, ".git", "hooks", "prepare-commit-msg")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("git hook not written: %v", err)
		}
		if !strings.Contains(string(b), `cerne hook commit-trailer "$1"`) {
			t.Fatalf("git hook missing delegation:\n%s", b)
		}
		// Windows has no unix exec bits (git runs hooks via sh regardless);
		// everything else about the hook is still asserted there (F-0185).
		if runtime.GOOS != "windows" {
			info, _ := os.Stat(p)
			if info.Mode()&0o111 == 0 {
				t.Fatalf("git hook not executable: %v", info.Mode())
			}
		}
		r, ok := find(results, "prepare-commit-msg")
		if !ok || r.Status != StatusCreated {
			t.Fatalf("result = %+v, want created", r)
		}
		// Idempotent.
		results, err = Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		if r, _ := find(results, "prepare-commit-msg"); r.Status != StatusUnchanged {
			t.Fatalf("second install = %+v, want unchanged", r)
		}
	})

	t.Run("foreign hook preserved", func(t *testing.T) {
		dir := t.TempDir()
		hooks := filepath.Join(dir, ".git", "hooks")
		if err := os.MkdirAll(hooks, 0o755); err != nil {
			t.Fatal(err)
		}
		foreign := "#!/bin/sh\necho husky\n"
		p := filepath.Join(hooks, "prepare-commit-msg")
		if err := os.WriteFile(p, []byte(foreign), 0o755); err != nil {
			t.Fatal(err)
		}
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(p); string(b) != foreign {
			t.Fatalf("foreign hook clobbered:\n%s", b)
		}
		r, _ := find(results, "prepare-commit-msg")
		if r.Status != StatusSkipped || !strings.Contains(r.Note, `cerne hook commit-trailer "$1"`) {
			t.Fatalf("result = %+v, want skipped with snippet note", r)
		}
	})

	t.Run("custom hooksPath skipped", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
			t.Fatal(err)
		}
		gitConfig := "[core]\n\thooksPath = .husky\n"
		if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(gitConfig), 0o644); err != nil {
			t.Fatal(err)
		}
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", "prepare-commit-msg")); !os.IsNotExist(err) {
			t.Fatal("hook written despite custom hooksPath")
		}
		if r, _ := find(results, "prepare-commit-msg"); r.Status != StatusSkipped {
			t.Fatalf("result = %+v, want skipped", r)
		}
	})

	t.Run("not a git repo", func(t *testing.T) {
		dir := t.TempDir()
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		if r, ok := find(results, "prepare-commit-msg"); !ok || r.Status != StatusSkipped {
			t.Fatalf("result = %+v, want skipped", r)
		}
	})
}

// TestInstall_GuardCommitMsgGitHook (F-0225 crit. 4): the commit-msg guard is
// written into a free slot; a foreign hook is preserved and gains the guard
// appended below a marker (never clobbered, unlike the trailer hook, which
// only ever skips); a second install is idempotent either way.
func TestInstall_GuardCommitMsgGitHook(t *testing.T) {
	find := func(rs []Result, asset string) (Result, bool) {
		for _, r := range rs {
			if r.Asset == asset {
				return r, true
			}
		}
		return Result{}, false
	}

	t.Run("free slot", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
			t.Fatal(err)
		}
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, ".git", "hooks", "commit-msg")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("git hook not written: %v", err)
		}
		if !strings.Contains(string(b), `cerne guard commit-msg "$1"`) {
			t.Fatalf("git hook missing delegation:\n%s", b)
		}
		if runtime.GOOS != "windows" {
			info, _ := os.Stat(p)
			if info.Mode()&0o111 == 0 {
				t.Fatalf("git hook not executable: %v", info.Mode())
			}
		}
		r, ok := find(results, "commit-msg")
		if !ok || r.Status != StatusCreated {
			t.Fatalf("result = %+v, want created", r)
		}
		results, err = Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		if r, _ := find(results, "commit-msg"); r.Status != StatusUnchanged {
			t.Fatalf("second install = %+v, want unchanged", r)
		}
	})

	t.Run("foreign hook gets the guard appended", func(t *testing.T) {
		dir := t.TempDir()
		hooksDir := filepath.Join(dir, ".git", "hooks")
		if err := os.MkdirAll(hooksDir, 0o755); err != nil {
			t.Fatal(err)
		}
		foreign := "#!/bin/sh\necho husky\n"
		p := filepath.Join(hooksDir, "commit-msg")
		if err := os.WriteFile(p, []byte(foreign), 0o755); err != nil {
			t.Fatal(err)
		}
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		if !strings.HasPrefix(string(b), foreign) {
			t.Fatalf("foreign hook content not preserved at the top:\n%s", b)
		}
		if !strings.Contains(string(b), `cerne guard commit-msg "$1"`) {
			t.Fatalf("guard not appended:\n%s", b)
		}
		r, _ := find(results, "commit-msg")
		if r.Status != StatusUpdated {
			t.Fatalf("result = %+v, want updated", r)
		}
		// Idempotent: a second install must not double-append.
		results, err = Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		b2, _ := os.ReadFile(p)
		if strings.Count(string(b2), `cerne guard commit-msg "$1"`) != 1 {
			t.Fatalf("guard appended more than once:\n%s", b2)
		}
		if r, _ := find(results, "commit-msg"); r.Status != StatusUnchanged {
			t.Fatalf("second install = %+v, want unchanged", r)
		}
	})

	t.Run("custom hooksPath skipped", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".git", "hooks"), 0o755); err != nil {
			t.Fatal(err)
		}
		gitConfig := "[core]\n\thooksPath = .husky\n"
		if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(gitConfig), 0o644); err != nil {
			t.Fatal(err)
		}
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".git", "hooks", "commit-msg")); !os.IsNotExist(err) {
			t.Fatal("hook written despite custom hooksPath")
		}
		if r, _ := find(results, "commit-msg"); r.Status != StatusSkipped {
			t.Fatalf("result = %+v, want skipped", r)
		}
	})

	t.Run("not a git repo", func(t *testing.T) {
		dir := t.TempDir()
		results, err := Install(dir)
		if err != nil {
			t.Fatal(err)
		}
		if r, ok := find(results, "commit-msg"); !ok || r.Status != StatusSkipped {
			t.Fatalf("result = %+v, want skipped", r)
		}
	})
}

// TestInstall_WiresPrecompact (F-0368 crit. 11): the PreCompact script is
// installed and wired under PreCompact with matcher manual|auto, idempotently,
// and the asset table (the harness inventory) lists it.
func TestInstall_WiresPrecompact(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, ".claude", "hooks", "cerne-precompact.sh"))
	if err != nil {
		t.Fatalf("precompact script not installed: %v", err)
	}
	for _, want := range []string{"cerne hook precompact", "exit 0", "CERNE_NO_AGENT_HOOKS"} {
		if !strings.Contains(string(script), want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	pc := s.Hooks["PreCompact"]
	if len(pc) != 1 || pc[0].Matcher != "manual|auto" || !strings.Contains(pc[0].Hooks[0].Command, "cerne-precompact.sh") {
		t.Fatalf("PreCompact wiring = %+v\n%s", pc, b)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.json")); string(again) != string(b) {
		t.Fatalf("second install changed settings.json:\n%s", again)
	}
	found := false
	for _, a := range Assets() {
		found = found || (a.Script == "cerne-precompact.sh" && a.Event == "PreCompact" && a.Matcher == "manual|auto")
	}
	if !found {
		t.Fatal("Assets() does not list the PreCompact hook")
	}
}

// TestInstall_WiresPromptNotes (B-0020): the UserPromptSubmit script is
// installed and wired under UserPromptSubmit (no matcher), idempotently, and
// the asset table (the harness inventory) lists it.
func TestInstall_WiresPromptNotes(t *testing.T) {
	dir := t.TempDir()
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(dir, ".claude", "hooks", "cerne-prompt-notes.sh"))
	if err != nil {
		t.Fatalf("prompt-notes script not installed: %v", err)
	}
	for _, want := range []string{"cerne hook prompt-notes", "exit 0", "CERNE_NO_AGENT_HOOKS"} {
		if !strings.Contains(string(script), want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	up := s.Hooks["UserPromptSubmit"]
	if len(up) != 1 || up[0].Matcher != "" || !strings.Contains(up[0].Hooks[0].Command, "cerne-prompt-notes.sh") {
		t.Fatalf("UserPromptSubmit wiring = %+v\n%s", up, b)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.json")); string(again) != string(b) {
		t.Fatalf("second install changed settings.json:\n%s", again)
	}
	found := false
	for _, a := range Assets() {
		found = found || (a.Script == "cerne-prompt-notes.sh" && a.Event == "UserPromptSubmit" && a.Matcher == "")
	}
	if !found {
		t.Fatal("Assets() does not list the UserPromptSubmit hook")
	}
}

// TestInstall_PromptNotesSplice (B-0020): an existing user UserPromptSubmit
// array keeps its entry and gets ours appended once (a reinstall adds no
// duplicate); the wrong type is refused, not overwritten.
func TestInstall_PromptNotesSplice(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	user := `{
  "hooks": {
    "UserPromptSubmit": [
      {"hooks": [{"type": "command", "command": "echo mine"}]}
    ]
  }
}
`
	if err := os.WriteFile(settings, []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	first, _ := os.ReadFile(settings)
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(first, &s); err != nil {
		t.Fatalf("%v\n%s", err, first)
	}
	up := s.Hooks["UserPromptSubmit"]
	if len(up) != 2 || up[0].Hooks[0].Command != "echo mine" || !strings.Contains(up[1].Hooks[0].Command, "cerne-prompt-notes.sh") || up[1].Hooks[0].Timeout != 5 {
		t.Fatalf("UserPromptSubmit = %+v\n%s", up, first)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(settings); string(again) != string(first) {
		t.Fatalf("reinstall changed settings.json:\n%s", again)
	}

	bad := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bad, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	wrong := `{"hooks": {"UserPromptSubmit": "oops"}}`
	if err := os.WriteFile(filepath.Join(bad, ".claude", "settings.json"), []byte(wrong), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Install(bad)
	if err == nil {
		for _, r := range res {
			if r.Asset == "settings.json" && r.Status != StatusSkipped {
				t.Fatalf("wrong-type settings.json was %s", r.Status)
			}
		}
	}
	if b, _ := os.ReadFile(filepath.Join(bad, ".claude", "settings.json")); string(b) != wrong {
		t.Fatalf("wrong-type settings.json rewritten: %s", b)
	}
}

// F-0642 crit. 12: the work binder is wired under PostToolUseFailure too (a
// Bash call that exits non-zero fires that event, not PostToolUse), once, on a
// fresh install, on an upgrade of settings that only carry the PostToolUse
// entry, and idempotently; the harness inventory lists it.
func TestInstall_WiresBindOnToolFailure(t *testing.T) {
	failureEntries := func(t *testing.T, b []byte) (n int) {
		t.Helper()
		var s struct {
			Hooks map[string][]struct {
				Matcher string `json:"matcher"`
				Hooks   []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal(b, &s); err != nil {
			t.Fatal(err)
		}
		for _, e := range s.Hooks["PostToolUseFailure"] {
			for _, h := range e.Hooks {
				if e.Matcher == "Bash" && strings.Contains(h.Command, "cerne-work-bind.sh") {
					n++
				}
			}
		}
		return n
	}
	t.Run("fresh install, then again", func(t *testing.T) {
		dir := t.TempDir()
		for i := 0; i < 2; i++ {
			if _, err := Install(dir); err != nil {
				t.Fatal(err)
			}
		}
		b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		if n := failureEntries(t, b); n != 1 {
			t.Fatalf("PostToolUseFailure binder entries = %d, want 1\n%s", n, b)
		}
	})
	t.Run("upgrade of a settings with only the PostToolUse entry", func(t *testing.T) {
		old := `{"hooks":{"PostToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"bash \"$CLAUDE_PROJECT_DIR/.claude/hooks/cerne-work-bind.sh\""}]}]}}`
		merged, changed, err := mergeSettings([]byte(old))
		if err != nil || !changed {
			t.Fatalf("merge: changed=%v err=%v", changed, err)
		}
		if n := failureEntries(t, merged); n != 1 {
			t.Fatalf("PostToolUseFailure binder entries = %d, want 1\n%s", n, merged)
		}
		if _, changed, _ := mergeSettings(merged); changed {
			t.Fatal("a second merge changed the settings")
		}
	})
	t.Run("the inventory lists it", func(t *testing.T) {
		for _, a := range Assets() {
			if a.Script == "cerne-work-bind.sh" && a.Event == "PostToolUseFailure" && a.Matcher == "Bash" {
				return
			}
		}
		t.Fatal("Assets() does not list the PostToolUseFailure binder")
	})
}
