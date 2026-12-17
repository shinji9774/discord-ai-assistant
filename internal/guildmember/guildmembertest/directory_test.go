package guildmembertest_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/guildmember/guildmembertest"
)

func TestDirectorySearch_MoreMatchesThanLimit_ReturnsDisplayNameOrderTruncated(t *testing.T) {
	// 条件: 部分一致する人が limit より多い。
	// 内容: DisplayName 順に limit 件へ切り詰めて返す。大文字小文字は区別しない。
	dir := guildmembertest.NewDirectory(
		guildmember.Member{UserID: "u3", DisplayName: "Carol"},
		guildmember.Member{UserID: "u1", DisplayName: "alice"},
		guildmember.Member{UserID: "u2", DisplayName: "Bob"},
	)

	got, err := dir.Search(context.Background(), "O", 1)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, []guildmember.Member{{UserID: "u2", DisplayName: "Bob"}}, got)
}

func TestDirectorySearch_NonPositiveLimit_ReturnsEmpty(t *testing.T) {
	// 条件: limit が 0 以下。
	// 内容: panic せず空のスライスを返す。
	dir := guildmembertest.NewDirectory(guildmember.Member{UserID: "u1", DisplayName: "alice"})

	got, err := dir.Search(context.Background(), "", 0)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, []guildmember.Member{}, got)
}

func TestDirectoryMember_AfterSetMembersRemoved_ReturnsErrNotMember(t *testing.T) {
	// 条件: 作成後に SetMembers で参加者を差し替え、元の参加者を外す。
	// 内容: 外された人は Member が ErrNotMember を返す。
	dir := guildmembertest.NewDirectory(guildmember.Member{UserID: "u1", DisplayName: "alice", RoleIDs: []string{"staff"}})
	dir.SetMembers(guildmember.Member{UserID: "u2", DisplayName: "bob"})

	_, err := dir.Member(context.Background(), "u1")

	if !errors.Is(err, guildmember.ErrNotMember) {
		t.Errorf("want ErrNotMember, got %v", err)
	}
}

func TestDirectorySearch_AfterSetMembers_ReturnsReplacedMembers(t *testing.T) {
	// 条件: 作成後に SetMembers で参加者を差し替える。
	// 内容: Search は差し替え後の参加者だけを返す。
	dir := guildmembertest.NewDirectory(guildmember.Member{UserID: "u1", DisplayName: "alice"})
	dir.SetMembers(guildmember.Member{UserID: "u2", DisplayName: "bob"})

	got, err := dir.Search(context.Background(), "", 10)

	if err != nil {
		t.Fatal(err)
	}
	assertEqual(t, []guildmember.Member{{UserID: "u2", DisplayName: "bob"}}, got)
}

func assertEqual(t *testing.T, want, got any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Errorf("want %#v, got %#v", want, got)
	}
}
