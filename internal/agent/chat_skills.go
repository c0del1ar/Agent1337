package agent

import (
	"context"
	"errors"
	"slices"
	"strings"

	"agent1337/internal/skills"
	"agent1337/internal/store"
)

var errChatSkillUnavailable = errors.New("the selected skill is unavailable in this conversation")

// AvailableChatSkills returns catalog metadata. Selecting a skill records a
// reference for the user message without loading or running the skill.
func AvailableChatSkills(ctx context.Context, db *store.DB, convID string, roots []string) ([]skills.Skill, error) {
	if convID != "" {
		conversation, err := db.GetConversation(ctx, convID)
		if err != nil {
			return nil, err
		}
		if conversation.Ephemeral {
			return nil, nil
		}
	}
	value, _, err := db.GetSetting(ctx, skills.SettingDisabled)
	if err != nil {
		return nil, err
	}
	return skills.WithoutDisabled(skills.Discover(roots), skills.ParseDisabled(value)), nil
}

func (r *Runtime) canReferenceSkill(ctx context.Context, convID, name string) bool {
	catalog, err := AvailableChatSkills(ctx, r.db, convID, r.gw.RootsFor(convID))
	return err == nil && slices.ContainsFunc(catalog, func(skill skills.Skill) bool { return skill.Name == name })
}

func draftStartsWithSkill(text, name string) bool {
	fields := strings.Fields(text)
	return len(fields) > 0 && strings.EqualFold(fields[0], "$"+name)
}
