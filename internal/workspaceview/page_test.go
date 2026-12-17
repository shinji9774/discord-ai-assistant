package workspaceview

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/reply"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/workspacetest"
)

// 条件: 「設計」と「設計メモ」の 2 ページがあり、「設計」で探す。
// 内容: タイトルが完全一致する「設計」の本文が返り、末尾に Web へのリンクが付く（6.1）。
func TestPageCommand_ExactTitleAmongMany_ReturnsThatPage(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計メモ", "a1", paragraph("メモの本文"))
	s.addPage(t, "p2", "設計", "a2", paragraph("設計の本文"))
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertReply(t, got, err, "**設計**\n\n設計の本文\n\n[Web で開く](https://web.example/pages/p2)")
}

// 条件: 完全一致が無く、1 件だけ部分一致する。
// 内容: そのページの本文が返る。
func TestPageCommand_SinglePartialMatch_ReturnsThatPage(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計メモ", "a1", paragraph("メモの本文"))
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertReply(t, got, err, "**設計メモ**\n\nメモの本文\n\n[Web で開く](https://web.example/pages/p1)")
}

// 条件: 「議事録」を含むタイトルのページが 11 件あり、完全一致は無い。
// 内容: 件数の案内に続いて、10 件のタイトルとリンクだけが返る（6.3）。
func TestPageCommand_ManyMatches_ReturnsAtMost10Links(t *testing.T) {
	s := newScenario()
	want := []string{"一致するページが 11 件あります（10 件まで表示します）"}
	for i := 1; i <= 11; i++ {
		s.addPage(t, fmt.Sprintf("p%02d", i), fmt.Sprintf("議事録%02d", i), fmt.Sprintf("a%02d", i), "[]")
		if i <= maxCandidates {
			want = append(want, fmt.Sprintf("- [議事録%02d](https://web.example/pages/p%02d)", i, i))
		}
	}
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "議事録"))

	assertReply(t, got, err, joinLines(want...))
}

// 条件: 2 件が部分一致し、完全一致は無い。
// 内容: 10 件以下なので「10 件まで」の注記は付かない。
func TestPageCommand_FewMatches_ReturnsCountWithoutLimitNote(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "議事録A", "a1", "[]")
	s.addPage(t, "p2", "議事録B", "a2", "[]")
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "議事録"))

	assertReply(t, got, err, joinLines(
		"一致するページが 2 件あります",
		"- [議事録A](https://web.example/pages/p1)",
		"- [議事録B](https://web.example/pages/p2)",
	))
}

// 条件: 一致するページが無い。
// 内容: 「一致するページがありません」の案内で終わる。
func TestPageCommand_NoMatch_ReturnsGuided(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", "[]")
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "存在しない"))

	assertGuided(t, got, err, "一致するページがありません", reasonPageNotFound)
}

// 条件: スタッフのロールを持たない実行者と、持つ実行者が同じページを開く。
// 内容: リンクの表示名が、前者は「Web で開く」、後者は「編集する」になる（6.5）。
func TestPageCommand_NonStaff_LinkSaysOpenInWeb(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", paragraph("本文"))
	cmd := NewPageCommand(s.deps)

	viewer, viewerErr := cmd.Execute(context.Background(), invocation("page", "title", "設計", "role-other"))
	staff, staffErr := cmd.Execute(context.Background(), invocation("page", "title", "設計", "role-other", testStaffRole))

	assertReply(t, viewer, viewerErr, "**設計**\n\n本文\n\n[Web で開く](https://web.example/pages/p1)")
	assertReply(t, staff, staffErr, "**設計**\n\n本文\n\n[編集する](https://web.example/pages/p1)")
}

// 条件: ワークスペースとは別のサーバから実行する。
// 内容: ストアを読まずに、サーバが違う旨の案内で終わる。
func TestPageCommand_OtherGuild_ReturnsGuided(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", "[]")
	cmd := NewPageCommand(s.deps)
	inv := invocation("page", "title", "設計")
	inv.GuildID = "guild-other"

	got, err := cmd.Execute(context.Background(), inv)

	assertGuided(t, got, err, "このコマンドはワークスペースのサーバでだけ使えます", reasonOtherGuild)
}

// 条件: 本文が 3000 字を超えるページ。
// 内容: 返信が Discord の上限に収まり、リンクが末尾に残る。
func TestPageCommand_LongBody_FitsLimitKeepingLink(t *testing.T) {
	s := newScenario()
	long := ""
	for i := 0; i < 3000; i++ {
		long += "あ"
	}
	s.addPage(t, "p1", "設計", "a1", paragraph(long))
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	wantFooter := "\n\n[Web で開く](https://web.example/pages/p1)"
	if n := len([]rune(got.Text)); n > reply.DiscordContentLimit || got.Text[len(got.Text)-len(wantFooter):] != wantFooter {
		t.Errorf("rune 数 = %d（上限 %d）、末尾 = %q", n, reply.DiscordContentLimit, got.Text[len(got.Text)-len(wantFooter):])
	}
}

// 条件: ページと表のコマンドを Registry に登録する。
// 内容: どちらも返信が実行者だけに見える（6.6）。
func TestRegistry_PageAndTable_ReplyPrivately(t *testing.T) {
	s := newScenario()
	registry := command.NewRegistry(NewPageCommand(s.deps), NewTableCommand(s.deps))

	got := map[string]bool{"page": registry.RepliesPrivately("page"), "table": registry.RepliesPrivately("table")}

	want := map[string]bool{"page": true, "table": true}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("RepliesPrivately = %v, want %v", got, want)
	}
}

// 条件: 本文が空のページ。
// 内容: タイトルとリンクの間の空行が 1 つだけになる。
func TestPageCommand_EmptyBody_ReturnsTitleAndLinkOnly(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", "[]")
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertReply(t, got, err, "**設計**\n\n[Web で開く](https://web.example/pages/p1)")
}

// 条件: 同じタイトルのページが 2 件ある。
// 内容: どちらかを選ばず、2 件の候補の一覧が返る。
func TestPageCommand_SameTitleTwice_ReturnsCandidateLinks(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", paragraph("一つ目"))
	s.addPage(t, "p2", "設計", "a2", paragraph("二つ目"))
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertReply(t, got, err, joinLines(
		"一致するページが 2 件あります",
		"- [設計](https://web.example/pages/p1)",
		"- [設計](https://web.example/pages/p2)",
	))
}

// failingTableStore は表の読み出しだけを失敗させる MemoryStore。
type failingTableStore struct {
	*workspacetest.MemoryStore
}

var errStoreDown = errors.New("store down")

func (failingTableStore) GetTable(context.Context, workspace.TableID) (workspace.TableSnapshot, error) {
	return workspace.TableSnapshot{}, errStoreDown
}

// 条件: 表を埋め込んだページを開くとき、ストアが表の読み出しに失敗する。
// 内容: 表の名前を空にして続けず、エラーとして返す。
func TestPageCommand_EmbeddedTableStoreFailure_ReturnsError(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", `[{"id":"b1","type":"tableView","props":{"tableId":"t1"},"children":[]}]`)
	s.deps.Service = workspace.NewService(failingTableStore{s.store}, func() time.Time { return fixedNow })
	cmd := NewPageCommand(s.deps)

	_, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	if !errors.Is(err, errStoreDown) {
		t.Errorf("Execute() error = %v, want %v", err, errStoreDown)
	}
}

// 条件: 埋め込まれた表が存在しない。
// 内容: エラーにせず、表の名前なしの表記（「（表）」）で本文が返る。
func TestPageCommand_EmbeddedTableMissing_ReturnsPageWithUnnamedTable(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", `[{"id":"b1","type":"tableView","props":{"tableId":"gone"},"children":[]}]`)
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertReply(t, got, err, "**設計**\n\n（表）\n\n[Web で開く](https://web.example/pages/p1)")
}

// 条件: ゴミ箱に入った表を埋め込んだページを開く。
// 内容: ゴミ箱の表の名前は出さず、名前なしの表記（「（表）」）で本文が返る。
func TestPageCommand_EmbeddedTableInTrash_HidesTableName(t *testing.T) {
	s := newScenario()
	s.addTable(t, salesTable())
	if err := s.store.SetTableTrash(context.Background(), "t1", trashedMark); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}
	s.addPage(t, "p1", "設計", "a1", `[{"id":"b1","type":"tableView","props":{"tableId":"t1"},"children":[]}]`)
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertReply(t, got, err, "**設計**\n\n（表）\n\n[Web で開く](https://web.example/pages/p1)")
}

// 条件: 検索で一致した後、ページの読み出しが ErrNotFound を返す（その間に消えた）。
// 内容: 失敗にせず、一致するページが無い旨の案内で終わる。
func TestPageCommand_PageGoneAfterSearch_ReturnsGuided(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", paragraph("本文"))
	s.useStore(afterSearchStore{MemoryStore: s.store, getPage: func(workspace.Page, error) (workspace.Page, error) {
		return workspace.Page{}, workspace.ErrNotFound
	}})
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertGuided(t, got, err, "一致するページがありません", reasonPageNotFound)
}

// 条件: 検索で一致した後、ページの読み出しがゴミ箱の印の付いたページを返す（その間にゴミ箱へ入った）。
// 内容: 本文は出さず、一致するページが無い旨の案内で終わる。
func TestPageCommand_PageTrashedAfterSearch_ReturnsGuided(t *testing.T) {
	s := newScenario()
	s.addPage(t, "p1", "設計", "a1", paragraph("本文"))
	s.useStore(afterSearchStore{MemoryStore: s.store, getPage: func(p workspace.Page, err error) (workspace.Page, error) {
		p.Trash = trashedMark
		return p, err
	}})
	cmd := NewPageCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("page", "title", "設計"))

	assertGuided(t, got, err, "一致するページがありません", reasonPageNotFound)
}
