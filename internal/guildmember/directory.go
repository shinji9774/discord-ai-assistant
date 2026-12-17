// Package guildmember は Discord サーバーの参加者を引く。
package guildmember

import (
	"context"
	"errors"
	"slices"
	"time"
)

// MemberCacheTTL は Search が参加者一覧をメモリに持つ時間。
const MemberCacheTTL = 5 * time.Minute

// ErrNotMember は、対象がサーバーの参加者ではないことを表す。
var ErrNotMember = errors.New("not a guild member")

// Member はサーバー参加者。
type Member struct {
	UserID      string
	DisplayName string
	RoleIDs     []string
}

// Directory はサーバー参加者の参照元。
type Directory interface {
	// Member は参加者を返す。参加していなければ ErrNotMember を返す。
	Member(ctx context.Context, userID string) (Member, error)
	// Search は表示名に query を含む参加者を、DisplayName 順に最大 limit 件返す。
	Search(ctx context.Context, query string, limit int) ([]Member, error)
}

// IsStaff は roleIDs に staffRoleID が含まれるかを返す。staffRoleID が空なら false。
func IsStaff(roleIDs []string, staffRoleID string) bool {
	if staffRoleID == "" {
		return false
	}
	return slices.Contains(roleIDs, staffRoleID)
}

// displayName は nick、global_name、username の最初の空でないものを返す。
func displayName(nick, globalName, username string) string {
	for _, name := range []string{nick, globalName, username} {
		if name != "" {
			return name
		}
	}
	return ""
}
