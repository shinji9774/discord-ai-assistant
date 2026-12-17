// Package guildmembertest は guildmember.Directory のインメモリ fake を持つ。
package guildmembertest

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"discord-ai-assistant/internal/guildmember"
)

// Directory は guildmember.Directory のインメモリ実装。
type Directory struct {
	mu      sync.Mutex
	members []guildmember.Member
}

var _ guildmember.Directory = (*Directory)(nil)

// NewDirectory は members を参加者として持つ Directory を返す。
func NewDirectory(members ...guildmember.Member) *Directory {
	return &Directory{members: members}
}

// SetMembers は参加者を差し替える（ロールを外す、参加者を減らすなど）。
func (d *Directory) SetMembers(members ...guildmember.Member) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.members = members
}

func (d *Directory) Member(_ context.Context, userID string) (guildmember.Member, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, m := range d.members {
		if m.UserID == userID {
			return m, nil
		}
	}
	return guildmember.Member{}, guildmember.ErrNotMember
}

func (d *Directory) Search(_ context.Context, query string, limit int) ([]guildmember.Member, error) {
	if limit <= 0 {
		return []guildmember.Member{}, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	lowerQuery := strings.ToLower(query)
	found := []guildmember.Member{}
	for _, m := range d.members {
		if strings.Contains(strings.ToLower(m.DisplayName), lowerQuery) {
			found = append(found, m)
		}
	}
	slices.SortStableFunc(found, func(a, b guildmember.Member) int { return cmp.Compare(a.DisplayName, b.DisplayName) })
	if len(found) > limit {
		found = found[:limit]
	}
	return found, nil
}
