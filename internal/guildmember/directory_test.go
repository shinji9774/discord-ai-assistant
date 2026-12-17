package guildmember_test

import (
	"testing"

	"discord-ai-assistant/internal/guildmember"
)

func TestIsStaff_RoleIncluded_ReturnsTrue(t *testing.T) {
	// 条件: ロール一覧にスタッフロール ID が含まれる。
	// 内容: true を返す。
	roles := []string{"r1", "staff", "r3"}

	got := guildmember.IsStaff(roles, "staff")

	if !got {
		t.Error("want true")
	}
}

func TestIsStaff_RoleNotIncluded_ReturnsFalse(t *testing.T) {
	// 条件: ロール一覧にスタッフロール ID が含まれない。
	// 内容: false を返す。
	roles := []string{"r1", "r3"}

	got := guildmember.IsStaff(roles, "staff")

	if got {
		t.Error("want false")
	}
}

func TestIsStaff_EmptyStaffRoleID_ReturnsFalse(t *testing.T) {
	// 条件: スタッフロール ID が空（未設定）。
	// 内容: 空文字のロールがあっても false を返す。
	roles := []string{""}

	got := guildmember.IsStaff(roles, "")

	if got {
		t.Error("want false")
	}
}

func TestDisplayName_NickGlobalNameUsername_PicksFirstNonEmpty(t *testing.T) {
	// 条件: nick、global_name、username の空・非空の組み合わせ。
	// 内容: nick → global_name → username の最初の空でないものを選ぶ。
	cases := map[string]struct{ nick, global, username, want string }{
		"nick":        {"N", "G", "U", "N"},
		"global_name": {"", "G", "U", "G"},
		"username":    {"", "", "U", "U"},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := guildmember.DisplayNameOf(c.nick, c.global, c.username)

			assertEqual(t, c.want, got)
		})
	}
}
