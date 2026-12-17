package workspaceai_test

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/guildmember/guildmembertest"
	"discord-ai-assistant/internal/llm"
	"discord-ai-assistant/internal/llm/llmtest"
	"discord-ai-assistant/internal/reply"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/blocknote"
	"discord-ai-assistant/internal/workspaceai"
	"discord-ai-assistant/internal/workspaceai/workspaceaitest"
)

const (
	staffRoleID = "role-staff"
	otherUserID = "u-other"
	webBaseURL  = "https://web.example"

	runButtonPrefix    = "workspace:run:"
	cancelButtonPrefix = "workspace:cancel:"

	expiredText = "確認の期限が切れたか、すでに処理しました"
)

// commandFixture は /workspace の Command と、それが使う本物・fake の部品。
type commandFixture struct {
	*toolsFixture
	cmd     *workspaceai.Command
	gen     *llmtest.Generator
	pending *workspaceaitest.PendingStore
	now     time.Time
}

func newCommandFixture(t *testing.T) *commandFixture {
	t.Helper()
	f := &commandFixture{toolsFixture: newFixture(t, true), gen: &llmtest.Generator{}, now: toolsNow}
	clock := func() time.Time { return f.now }
	f.pending = workspaceaitest.NewPendingStore(clock)
	members := guildmembertest.NewDirectory(
		guildmember.Member{UserID: staffUserID, DisplayName: "スタッフ花子"},
		guildmember.Member{UserID: otherUserID, DisplayName: "別の人"},
	)
	f.cmd = workspaceai.NewCommand(workspaceai.Deps{
		Service: f.svc, Members: members, Pending: f.pending, Generator: f.gen,
		WebBaseURL: webBaseURL, StaffRoleID: staffRoleID,
		MaxOutputTokens: 1000, MaxToolTurns: 5, SystemPrompt: "system",
		Clock: clock, Logger: slog.New(slog.DiscardHandler),
	})
	return f
}

func staffInvocation(customID string) command.Invocation {
	return command.Invocation{
		UserID:            staffUserID,
		MemberRoleIDs:     []string{staffRoleID},
		Options:           map[string]string{"request": "依頼"},
		ComponentCustomID: customID,
	}
}

// propose は、AI が行の追加を提案した状態にして Execute を実行し、結果を返す。
func (f *commandFixture) proposeAddRow(t *testing.T) command.Result {
	t.Helper()
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolProposeAddRow, Input: map[string]string{
		"table_id": string(f.table.ID), "cells_json": `{"名前":"資料作成"}`,
	}}}
	f.gen.Result = llm.Result{Text: "追加を提案します。"}
	got, err := f.cmd.Execute(context.Background(), staffInvocation(""))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return got
}

func proposalIDOf(t *testing.T, r command.Result) string {
	t.Helper()
	if len(r.Buttons) != 2 {
		t.Fatalf("ボタンが 2 つない: %+v", r.Buttons)
	}
	return strings.TrimPrefix(r.Buttons[0].CustomID, runButtonPrefix)
}

func (f *commandFixture) rows(t *testing.T) []workspace.Row {
	t.Helper()
	snapshot, err := f.svc.GetTable(context.Background(), f.table.ID)
	if err != nil {
		t.Fatalf("GetTable: %v", err)
	}
	return snapshot.Rows
}

func (f *commandFixture) handle(t *testing.T, userID, customID string) command.Result {
	t.Helper()
	inv := staffInvocation(customID)
	inv.UserID = userID
	got, err := f.cmd.HandleComponent(context.Background(), inv)
	if err != nil {
		t.Fatalf("HandleComponent: %v", err)
	}
	return got
}

// 条件: スタッフが依頼し、AI が行の追加を提案する。
// 期待: AI の文、確認メッセージの順の本文に、「実行」「やめる」のボタンが付き、提案が期限つきで確認待ちに保存される。
func TestExecute_StaffProposesRow_ReturnsRunAndCancelButtons(t *testing.T) {
	f := newCommandFixture(t)

	got := f.proposeAddRow(t)

	id := proposalIDOf(t, got)
	want := command.Result{
		Text:   "追加を提案します。\n\n表「売上」に行を追加します。\n- 名前: 資料作成",
		Format: command.TextFormatMarkdown,
		Buttons: []command.Button{
			{Label: "実行", CustomID: runButtonPrefix + id, Style: command.ButtonPrimary},
			{Label: "やめる", CustomID: cancelButtonPrefix + id, Style: command.ButtonSecondary},
		},
	}
	assertEqual(t, got, want)
	saved, err := f.pending.Take(context.Background(), id)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	assertEqual(t, saved, workspaceai.Proposal{
		ID: id, UserID: staffUserID, Kind: workspaceai.KindAddRow, TableID: string(f.table.ID),
		Cells:     map[workspace.ColumnID]workspace.CellValue{f.columnID(t, columnTitle): workspace.CellValue(`"資料作成"`)},
		ExpiresAt: toolsNow.Add(workspaceai.ProposalTTL),
	})
}

// 条件: スタッフでない人が依頼し、AI が行の追加を提案する。
// 期待: 本文が「スタッフだけが変更できます」になり、ボタンは付かない。
func TestExecute_NonStaffAsksForChange_ReturnsStaffOnlyWithoutButtons(t *testing.T) {
	f := newCommandFixture(t)
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolProposeAddRow, Input: map[string]string{
		"table_id": string(f.table.ID), "cells_json": `{"名前":"資料作成"}`,
	}}}
	f.gen.Result = llm.Result{Text: "追加します。"}
	inv := staffInvocation("")
	inv.MemberRoleIDs = nil

	got, err := f.cmd.Execute(context.Background(), inv)

	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	assertEqual(t, got, command.Result{Text: "スタッフだけが変更できます", Format: command.TextFormatMarkdown})
}

// 条件: スタッフが依頼し、AI がページを読んで答える。同じページを 2 回読む。
// 期待: 回答の末尾に、AI の文とは別の一覧として、そのページのリンクが 1 件だけ付く（スタッフには「編集する」）。
func TestExecute_ReadPage_AppendsSourceLinks(t *testing.T) {
	f := newCommandFixture(t)
	content, err := blocknote.FromMarkdown("本文")
	if err != nil {
		t.Fatalf("FromMarkdown: %v", err)
	}
	page, err := f.svc.CreatePage(context.Background(), actor, workspace.NewPage{Title: "議事録", Content: content})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	readPage := llm.ToolCall{Name: toolReadPage, Input: map[string]string{"page_id": string(page.ID)}}
	f.gen.ToolCalls = []llm.ToolCall{readPage, readPage}
	f.gen.Result = llm.Result{Text: "回答です。"}

	got, err := f.cmd.Execute(context.Background(), staffInvocation(""))

	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	want := command.Result{
		Text:   "回答です。\n\n根拠:\n- ページ「議事録」 [編集する](" + webBaseURL + "/pages/" + string(page.ID) + ")",
		Format: command.TextFormatMarkdown,
	}
	assertEqual(t, got, want)
}

// 条件: スタッフでない人が依頼し、AI が表を読んで答える。
// 期待: 根拠のリンクの表示名が「Web で開く」になる。
func TestExecute_NonStaffReadsTable_LabelsLinkAsViewer(t *testing.T) {
	f := newCommandFixture(t)
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolReadTable, Input: map[string]string{"table_id": string(f.table.ID)}}}
	f.gen.Result = llm.Result{Text: "回答です。"}
	inv := staffInvocation("")
	inv.MemberRoleIDs = nil

	got, err := f.cmd.Execute(context.Background(), inv)

	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	want := command.Result{
		Text:   "回答です。\n\n根拠:\n- 表「売上」 [Web で開く](" + webBaseURL + "/tables/" + string(f.table.ID) + ")",
		Format: command.TextFormatMarkdown,
	}
	assertEqual(t, got, want)
}

// 条件: 行の追加の提案に対し、提案した本人（スタッフ）が「実行」を押す。
// 期待: 行が 1 件追加され、「実行しました」と変更内容、表のリンクを返す。ボタンは付かない。
func TestHandleComponent_Run_AppliesAndRemovesButtons(t *testing.T) {
	f := newCommandFixture(t)
	id := proposalIDOf(t, f.proposeAddRow(t))

	got := f.handle(t, staffUserID, runButtonPrefix+id)

	want := command.Result{
		Text:   "表「売上」に行を追加しました。\n- 名前: 資料作成\n\n[編集する](" + webBaseURL + "/tables/" + string(f.table.ID) + ")",
		Format: command.TextFormatMarkdown,
	}
	assertEqual(t, got, want)
	cells := map[workspace.ColumnID]workspace.Cell{f.columnID(t, columnTitle): {Value: workspace.CellValue(`"資料作成"`), Version: 1}}
	rows := f.rows(t)
	if len(rows) != 1 {
		t.Fatalf("行が 1 件ではない: %+v", rows)
	}
	assertEqual(t, rows[0].Cells, cells)
}

// 条件: ページ作成の提案に対し、提案した本人（スタッフ）が「実行」を押す。
// 期待: 押した人の表示名を作成者にしたページが作られ、そのページのリンクを返す。
func TestHandleComponent_RunCreatePage_CreatesPageWithLink(t *testing.T) {
	f := newCommandFixture(t)
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolProposeCreatePage, Input: map[string]string{"title": "議事録", "markdown": "本文"}}}
	f.gen.Result = llm.Result{Text: "作成を提案します。"}
	proposed, err := f.cmd.Execute(context.Background(), staffInvocation(""))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	id := proposalIDOf(t, proposed)

	got := f.handle(t, staffUserID, runButtonPrefix+id)

	pages, err := f.svc.ListPages(context.Background())
	if err != nil || len(pages) != 1 {
		t.Fatalf("ページが 1 件ではない: %+v, %v", pages, err)
	}
	want := command.Result{
		Text:   "ページ「議事録」を作成しました。\n\n[編集する](" + webBaseURL + "/pages/" + string(pages[0].ID) + ")",
		Format: command.TextFormatMarkdown,
	}
	assertEqual(t, got, want)
}

// 条件: 既存の行の値の変更の提案に、新しい選択肢のラベルが含まれる。提案した本人（スタッフ）が「実行」を押す。
// 期待: 行の値が変わり、変更した内容と、追加した選択肢、表のリンクを過去形で返す。
func TestHandleComponent_RunUpdateRow_AppliesAndShowsAddedOption(t *testing.T) {
	f := newCommandFixture(t)
	titleID := f.columnID(t, columnTitle)
	row := f.addRow(t, map[workspace.ColumnID]workspace.CellValue{titleID: workspace.CellValue(`"旧"`)})
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolProposeUpdateRow, Input: map[string]string{
		"table_id": string(f.table.ID), "row_id": string(row.ID), "cells_json": `{"状態":"完了"}`,
	}}}
	f.gen.Result = llm.Result{Text: "変更を提案します。"}
	proposed, err := f.cmd.Execute(context.Background(), staffInvocation(""))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	got := f.handle(t, staffUserID, runButtonPrefix+proposalIDOf(t, proposed))

	want := command.Result{
		Text:   "表「売上」の行を変更しました。\n- 状態: 完了\n列「状態」の選択肢に「完了」を加えました。\n\n[編集する](" + webBaseURL + "/tables/" + string(f.table.ID) + ")",
		Format: command.TextFormatMarkdown,
	}
	assertEqual(t, got, want)
	statusID := f.columnID(t, columnStatus)
	assertEqual(t, f.rows(t)[0].Cells[statusID], workspace.Cell{Value: workspace.CellValue(`"完了"`), Version: 1})
}

// longTitle は text 列の上限（MaxTextLength）以内で、Discord の 1 通の上限（2000）を超える値。
var longTitle = strings.Repeat("あ", 3*reply.DiscordContentLimit)

// 条件: 長い text セルを含む行の追加を、AI が提案する。確認メッセージだけで 2000 字を超える。
// 期待: 返信全体が Discord の上限（2000 UTF-16 コード単位）以内に収まり、ボタンが付き、提案が保存される。
func TestExecute_LongProposal_FitsDiscordLimit(t *testing.T) {
	f := newCommandFixture(t)
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolProposeAddRow, Input: map[string]string{
		"table_id": string(f.table.ID), "cells_json": mustJSON(t, map[string]string{columnTitle: longTitle}),
	}}}
	f.gen.Result = llm.Result{Text: "追加を提案します。"}

	got, err := f.cmd.Execute(context.Background(), staffInvocation(""))

	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	_, takeErr := f.pending.Take(context.Background(), proposalIDOf(t, got))
	type observed struct {
		FitsLimit     bool
		ProposalSaved bool
	}
	assertEqual(t, observed{reply.UTF16Length(got.Text) <= reply.DiscordContentLimit, takeErr == nil}, observed{true, true})
}

// 条件: 長い text セルを含む行の追加の提案に対し、提案した本人が「実行」を押す。
// 期待: 実行後の返信全体が Discord の上限（2000 UTF-16 コード単位）以内に収まり、行は追加される。
func TestHandleComponent_RunLongProposal_FitsDiscordLimit(t *testing.T) {
	f := newCommandFixture(t)
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolProposeAddRow, Input: map[string]string{
		"table_id": string(f.table.ID), "cells_json": mustJSON(t, map[string]string{columnTitle: longTitle}),
	}}}
	f.gen.Result = llm.Result{Text: "追加を提案します。"}
	proposed, err := f.cmd.Execute(context.Background(), staffInvocation(""))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	got := f.handle(t, staffUserID, runButtonPrefix+proposalIDOf(t, proposed))

	type observed struct {
		FitsLimit bool
		Rows      int
	}
	assertEqual(t, observed{reply.UTF16Length(got.Text) <= reply.DiscordContentLimit, len(f.rows(t))}, observed{true, 1})
}

// 条件: 行の追加の提案に対し、「やめる」を押す。
// 期待: 「取りやめました」を返し、行は追加されない。
func TestHandleComponent_Cancel_DoesNotApply(t *testing.T) {
	f := newCommandFixture(t)
	id := proposalIDOf(t, f.proposeAddRow(t))

	got := f.handle(t, staffUserID, cancelButtonPrefix+id)

	assertEqual(t, got, command.Result{Text: "取りやめました", Format: command.TextFormatMarkdown})
	assertEqual(t, len(f.rows(t)), 0)
}

// 条件: 行の変更の提案のあと、別の人がその行の別のセルを変更してから、「実行」を押す。
// 期待: 「対象の行が変更されたため実行しませんでした」を返し、提案の値は書かれない。
func TestHandleComponent_RunAfterOtherCellChanged_DoesNotApply(t *testing.T) {
	f := newCommandFixture(t)
	titleID := f.columnID(t, columnTitle)
	row := f.addRow(t, map[workspace.ColumnID]workspace.CellValue{titleID: workspace.CellValue(`"旧"`)})
	f.gen.ToolCalls = []llm.ToolCall{{Name: toolProposeUpdateRow, Input: map[string]string{
		"table_id": string(f.table.ID), "row_id": string(row.ID), "cells_json": `{"状態":"未着手"}`,
	}}}
	f.gen.Result = llm.Result{Text: "変更を提案します。"}
	proposed, err := f.cmd.Execute(context.Background(), staffInvocation(""))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	_, err = f.svc.ChangeCells(context.Background(), f.table.ID, []workspace.CellChange{{RowID: row.ID, ColumnID: titleID, Value: workspace.CellValue(`"新"`), BaseVersion: 1}})
	if err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}

	got := f.handle(t, staffUserID, runButtonPrefix+proposalIDOf(t, proposed))

	assertEqual(t, got, command.Result{Text: "対象の行が変更されたため実行しませんでした", Format: command.TextFormatMarkdown})
	assertEqual(t, f.rows(t)[0].Cells[f.columnID(t, columnStatus)], workspace.Cell{})
}

// 条件: 同じ提案の「実行」を 2 回押す。
// 期待: 1 回目だけが行を追加し、2 回目は「確認の期限が切れたか、すでに処理しました」を返す。
func TestHandleComponent_RunTwice_AppliesOnce(t *testing.T) {
	f := newCommandFixture(t)
	id := proposalIDOf(t, f.proposeAddRow(t))
	f.handle(t, staffUserID, runButtonPrefix+id)

	got := f.handle(t, staffUserID, runButtonPrefix+id)

	assertEqual(t, got, command.Result{Text: expiredText, Format: command.TextFormatMarkdown})
	assertEqual(t, len(f.rows(t)), 1)
}

// 条件: 提案した人とは別の人が「実行」を押し、そのあと本人が「実行」を押す。
// 期待: 別の人には「依頼した本人だけが実行できます」を返して実行しない。確認待ちはそこで消えるので、本人には期限切れと同じ文が出る。
func TestHandleComponent_RunByOtherUser_DoesNotApply(t *testing.T) {
	f := newCommandFixture(t)
	id := proposalIDOf(t, f.proposeAddRow(t))

	byOther := f.handle(t, otherUserID, runButtonPrefix+id)
	byOwner := f.handle(t, staffUserID, runButtonPrefix+id)

	assertEqual(t, byOther, command.Result{Text: "依頼した本人だけが実行できます", Format: command.TextFormatMarkdown})
	assertEqual(t, byOwner, command.Result{Text: expiredText, Format: command.TextFormatMarkdown})
	assertEqual(t, len(f.rows(t)), 0)
}

// 条件: 提案から 15 分（ProposalTTL）たってから「実行」を押す。
// 期待: 「確認の期限が切れたか、すでに処理しました」を返し、行は追加されない。
func TestHandleComponent_RunAfter15Minutes_ReturnsExpired(t *testing.T) {
	f := newCommandFixture(t)
	id := proposalIDOf(t, f.proposeAddRow(t))
	f.now = f.now.Add(workspaceai.ProposalTTL)

	got := f.handle(t, staffUserID, runButtonPrefix+id)

	assertEqual(t, got, command.Result{Text: expiredText, Format: command.TextFormatMarkdown})
	assertEqual(t, len(f.rows(t)), 0)
}

// 条件: 行の追加の提案のあと、対象の表がゴミ箱に入ってから「実行」を押す。
// 期待: 「対象が見つからないため実行しませんでした」を返す。
func TestHandleComponent_RunAfterTableTrashed_DoesNotApply(t *testing.T) {
	f := newCommandFixture(t)
	id := proposalIDOf(t, f.proposeAddRow(t))
	if err := f.svc.TrashTable(context.Background(), actor, f.table.ID); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}

	got := f.handle(t, staffUserID, runButtonPrefix+id)

	assertEqual(t, got, command.Result{Text: "対象が見つからないため実行しませんでした", Format: command.TextFormatMarkdown})
}
