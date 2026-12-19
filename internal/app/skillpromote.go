package app

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henriquesakata/cerne/internal/domain"
	"github.com/henriquesakata/cerne/internal/gitback"
	"github.com/henriquesakata/cerne/internal/skills"
	"github.com/henriquesakata/cerne/internal/store"
)

var (
	// ErrSkillNameTaken: another promoted entity already holds the skill name.
	ErrSkillNameTaken = errors.New("skill name already used by another entity")
	// ErrSkillEntity: only an active note or runbook can be promoted to a skill.
	ErrSkillEntity = errors.New("only an active note or runbook can become a skill")
)

// ErrSkillName: a promotion name with a control character or a newline.
var ErrSkillName = errors.New("skill name has a control character")

// maxSkillNameRunes caps the raw name before it is normalized.
const maxSkillNameRunes = 200

var (
	noteIDShape    = regexp.MustCompile(`^N-[0-9]+$`)
	runbookIDShape = regexp.MustCompile(`^RB-[0-9]+$`)
)

// PromoteEntitySkill promotes the active note or runbook id to an agent skill
// under the short name (F-0663). The name is checked as a skill folder name
// and against every other promoted entity before any write; an empty one is
// refused, never read as a demotion; repeating the current name writes
// nothing. An agent is refused with the command a person runs, built from the
// normalized name alone.
func PromoteEntitySkill(repoDir, projDir, id, name string) error {
	if err := checkSkillID(id); err != nil {
		return err
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("%w: use letters, digits and spaces", ErrSkillName)
	}
	if utf8.RuneCountInString(name) > maxSkillNameRunes {
		return fmt.Errorf("%w: a name is at most %d characters", ErrSkillName, maxSkillNameRunes)
	}
	name = strings.TrimSpace(name)
	folder, err := skills.LearnedName(name)
	if err != nil {
		return err
	}
	if isAgentActor(actorEnv()) {
		return fmt.Errorf("%w: promoting a note to a skill is a person's call — ask them to run: cerne skill promote %s --name '%s'%s", ErrHumanGate, id, strings.TrimPrefix(folder, skills.LearnedPrefix), humanEscape)
	}
	return setEntitySkill(repoDir, projDir, id, name, folder)
}

// DemoteEntitySkill clears the skill name of id; the entity stays.
func DemoteEntitySkill(repoDir, projDir, id string) error {
	if err := checkSkillID(id); err != nil {
		return err
	}
	return setEntitySkill(repoDir, projDir, id, "", "")
}

// checkSkillID refuses an id that is not N-/RB- digits before anything else
// reads it, so a hostile id never reaches a printed command.
func checkSkillID(id string) error {
	if !noteIDShape.MatchString(id) && !runbookIDShape.MatchString(id) {
		return fmt.Errorf("%w: id must be N-<digits> or RB-<digits>", ErrSkillEntity)
	}
	return nil
}

// setEntitySkill records name (empty: demote) on id; folder is name's folder.
func setEntitySkill(repoDir, projDir, id, name, folder string) error {
	err := MutateAndSnapshot(repoDir, projDir, func() (string, error) {
		cur, title, err := promotableSkill(repoDir, id)
		if err != nil {
			return "", err
		}
		if cur == name {
			return "", nil
		}
		if folder != "" {
			if strings.TrimSpace(title) == "" {
				return "", fmt.Errorf("%w: %s has no title, give it one first", ErrSkillEntity, id)
			}
			if curFolder, err := skills.LearnedName(cur); err == nil && curFolder == folder {
				return "", nil // same folder under another spelling
			}
			if err := skillNameFree(repoDir, id, folder); err != nil {
				return "", err
			}
		}
		now := time.Now().UTC()
		var kind string
		switch {
		case strings.HasPrefix(id, "N-"):
			n, _ := store.LoadNote(repoDir, id)
			n.Skill, n.UpdatedAt, kind = name, now, "note.skill"
			err = store.SaveNote(repoDir, n)
		default:
			rb, _ := store.LoadRunbook(repoDir, id)
			rb.Skill, rb.UpdatedAt, kind = name, now, "runbook.skill"
			err = store.SaveRunbook(repoDir, rb)
		}
		if err != nil {
			return "", err
		}
		if err := store.AppendEvent(repoDir, domain.NewEvent(id, kind, map[string]string{"skill": name}, EventActor())); err != nil {
			return "", err
		}
		verb := "promote"
		if name == "" {
			verb = "demote"
		}
		return fmt.Sprintf("cerne: %s %s", verb, id), nil
	})
	if errors.Is(err, gitback.ErrNothingToCommit) {
		return nil
	}
	return err
}

// promotableSkill returns the current skill name and the title of id, or
// ErrSkillEntity when id is not an active note or runbook.
func promotableSkill(repoDir, id string) (string, string, error) {
	switch {
	case strings.HasPrefix(id, "N-"):
		n, err := store.LoadNote(repoDir, id)
		if err == nil && n.State == domain.NoteActive {
			return n.Skill, n.Title, nil
		}
	case strings.HasPrefix(id, "RB-"):
		rb, err := store.LoadRunbook(repoDir, id)
		if err == nil && rb.State == domain.RunbookActive {
			return rb.Skill, rb.Title, nil
		}
	}
	return "", "", fmt.Errorf("%w: %s", ErrSkillEntity, id)
}

// skillNameFree refuses folder when another promoted entity maps to it.
func skillNameFree(repoDir, id, folder string) error {
	items, err := skills.LoadPromoted(repoDir)
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.ID == id {
			continue
		}
		if other, err := skills.LearnedName(it.Skill); err == nil && other == folder {
			return fmt.Errorf("%w: %s is %s", ErrSkillNameTaken, it.ID, folder)
		}
	}
	return nil
}
