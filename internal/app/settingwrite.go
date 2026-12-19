package app

import (
	"fmt"
	"path/filepath"

	"github.com/henriquesakata/cerne/internal/hooks"
	"github.com/henriquesakata/cerne/internal/project"
	"github.com/henriquesakata/cerne/internal/skills"
)

// superpowersSetting is the one registry key whose value moves files: the
// optional skill folders follow it (F-0544).
const superpowersSetting = "skills.superpowers"

// learnedSetting is the other one: the learned-* folders follow it (F-0663).
const learnedSetting = "skills.learned"

// SetSetting writes the CLI literal raw as setting id in scope, as
// project.SetSetting does, except skills.superpowers in the project scope,
// which goes through the choice's own path so the .cernerc and the skill
// folders never disagree (F-0544). The results are the skill folders it
// wrote or removed: nil for every other key.
func SetSetting(projDir, id, scope, raw string) ([]skills.Result, error) {
	if id == superpowersSetting && scope == project.ScopeProject && (raw == "true" || raw == "false") {
		return applySuperpowers(projDir, raw == "true")
	}
	if id == learnedSetting && scope == project.ScopeProject {
		return writeLearned(projDir, raw == "false", func() error { return project.SetSetting(projDir, id, scope, raw) })
	}
	return nil, project.SetSetting(projDir, id, scope, raw)
}

// SetSettingValue is SetSetting for a typed value (the /settings endpoint).
func SetSettingValue(projDir, id, scope string, v any) ([]skills.Result, error) {
	if on, ok := v.(bool); ok && id == superpowersSetting && scope == project.ScopeProject {
		return applySuperpowers(projDir, on)
	}
	if id == learnedSetting && scope == project.ScopeProject {
		return writeLearned(projDir, v == false, func() error { return project.SetSettingValue(projDir, id, scope, v) })
	}
	return nil, project.SetSettingValue(projDir, id, scope, v)
}

// UnsetSetting removes id from scope, as project.UnsetSetting does; removing
// skills.superpowers from the project turns it off, folders first. An unset
// of a choice never stored still deletes leftover folders, then answers
// ErrSettingNotSet like any other key.
func UnsetSetting(projDir, id, scope string) ([]skills.Result, error) {
	if id == learnedSetting && scope == project.ScopeProject {
		return writeLearned(projDir, false, func() error { return project.UnsetSetting(projDir, id, scope) })
	}
	if id != superpowersSetting || scope != project.ScopeProject {
		return nil, project.UnsetSetting(projDir, id, scope)
	}
	_, root, err := project.LoadConfig(projDir)
	if err != nil {
		return nil, err
	}
	stored := project.SuperpowersSkills(root) // only true is ever stored: off drops the line
	res, err := applySuperpowers(root, false)
	if err == nil && !stored {
		err = fmt.Errorf("%w: %s is not set in %s scope", project.ErrSettingNotSet, id, scope)
	}
	return res, err
}

// applySuperpowers records the choice at the project root above projDir and
// makes the disk match it with the same install `cerne skill install` runs.
func applySuperpowers(projDir string, on bool) ([]skills.Result, error) {
	_, root, err := project.LoadConfig(projDir)
	if err != nil {
		return nil, err
	}
	res, err := skills.SetSuperpowers(root, on)
	if err != nil {
		return res, err
	}
	installed, err := skills.InstallAgents(root, hooks.DefaultProviders(root)...)
	return append(res, installed...), err
}

// writeLearned applies skills.learned (F-0663): off deletes the generated
// learned-* folders first and then stores the choice; anything else stores the
// choice and then syncs the promoted entities, so a refused write leaves the
// disk as it was.
func writeLearned(projDir string, off bool, write func() error) ([]skills.Result, error) {
	cfg, root, err := project.LoadConfig(projDir)
	if err != nil {
		return nil, err
	}
	if off {
		res, err := skills.RemoveLearned(root)
		if err != nil {
			return res, err
		}
		return res, write()
	}
	if err := write(); err != nil {
		return nil, err
	}
	cache, err := project.CacheDir(cfg.ProjectID)
	if err != nil {
		return nil, err
	}
	items, err := skills.LoadPromoted(filepath.Join(cache, "repo"))
	if err != nil {
		return nil, err
	}
	return skills.SyncLearned(root, items)
}
