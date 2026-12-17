package workspaceai_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/guildmember/guildmembertest"
	"discord-ai-assistant/internal/llm"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/workspacetest"
	"discord-ai-assistant/internal/workspaceai"
)

const (
	staffUserID = "u-staff"
	tableName   = "売上"

	toolProposeAddRow     = "propose_add_row"
	toolProposeUpdateRow  = "propose_update_row"
	toolProposeCreatePage = "propose_create_page"
	toolReadPage          = "read_page"
	toolReadTable         = "read_table"
	toolSearchWorkspace   = "search_workspace"

	columnTitle  = "名前"
	columnOwner  = "担当"
	columnDue    = "期限"
	columnStatus = "状態"
)

var (
	toolsNow = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	actor    = workspace.Actor{UserID: "u-1", Name: "編集者"}
)

// toolsFixture は 1 回の /workspace の実行に相当する、ツールの一式と部品。
type toolsFixture struct {
	svc     *workspace.Service
	store   *workspacetest.MemoryStore
	members *guildmembertest.Directory
	session *workspaceai.Session
	tools   []llm.Tool
	run     llm.ToolRunner
	table   workspace.Table
}

func newFixture(t *testing.T, isStaff bool) *toolsFixture {
	t.Helper()
	store := workspacetest.NewMemoryStore()
	svc := workspace.NewService(store, func() time.Time { return toolsNow })
	members := guildmembertest.NewDirectory(
		guildmember.Member{UserID: "u-sato", DisplayName: "佐藤"},
		guildmember.Member{UserID: "u-tanaka1", DisplayName: "田中太郎"},
		guildmember.Member{UserID: "u-tanaka2", DisplayName: "田中花子"},
	)
	session := workspaceai.NewSession(staffUserID, isStaff)
	tools, run := workspaceai.NewTools(svc, members, session, func() time.Time { return toolsNow }, slog.New(slog.DiscardHandler))
	f := &toolsFixture{svc: svc, store: store, members: members, session: session, tools: tools, run: run}
	f.table = f.createTable(t)
	return f
}

func (f *toolsFixture) createTable(t *testing.T) workspace.Table {
	t.Helper()
	ctx := context.Background()
	table, err := f.svc.CreateTable(ctx, actor, tableName)
	if err != nil {
		t.Fatalf("CreateTable: %v", err)
	}
	for _, c := range []workspace.Column{
		{ID: "c-owner", Name: columnOwner, Type: workspace.ColumnPerson},
		{ID: "c-due", Name: columnDue, Type: workspace.ColumnDate},
		{ID: "c-status", Name: columnStatus, Type: workspace.ColumnSelect, Options: []workspace.SelectOption{{Label: "未着手", Color: "gray"}}},
	} {
		table, err = f.svc.ChangeColumns(ctx, table.ID, workspace.ColumnChange{Kind: workspace.ColumnChangeKindAdd, Column: c})
		if err != nil {
			t.Fatalf("ChangeColumns: %v", err)
		}
	}
	return table
}

// columnID は表の列名から列 ID を引く。
func (f *toolsFixture) columnID(t *testing.T, name string) workspace.ColumnID {
	t.Helper()
	for _, c := range f.table.Columns {
		if c.Name == name {
			return c.ID
		}
	}
	t.Fatalf("列 %q がない", name)
	return ""
}

func (f *toolsFixture) call(name string, input map[string]string) llm.ToolOutput {
	return f.run(context.Background(), llm.ToolCall{Name: name, Input: input})
}

func (f *toolsFixture) addRow(t *testing.T, cells map[workspace.ColumnID]workspace.CellValue) workspace.Row {
	t.Helper()
	row, err := f.svc.AddRow(context.Background(), f.table.ID, workspace.NewRow{Cells: cells})
	if err != nil {
		t.Fatalf("AddRow: %v", err)
	}
	return row
}

func toolNames(tools []llm.Tool) map[string]bool {
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.Name] = true
	}
	return names
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	return string(b)
}

func assertEqual[T any](t *testing.T, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got = %+v\nwant = %+v", got, want)
	}
}

// 条件: スタッフが、列名をキーにした cells_json で行の追加を提案する。担当は表示名で指定し、期限は YYYY/M/D で指定する。
// 期待: 列名が列 ID に、人の名前が参加者（ID と表示名）に、日付が YYYY-MM-DD に変わった提案が、ID・提案者・期限つきで記録される。
func TestProposeAddRow_ColumnNamesAndPerson_ResolvesToIDs(t *testing.T) {
	f := newFixture(t, true)
	input := map[string]string{
		"table_id":   string(f.table.ID),
		"cells_json": `{"名前":"資料作成","担当":"佐藤","期限":"2026/12/20"}`,
	}

	out := f.call(toolProposeAddRow, input)

	got := f.session.Proposal()
	if got == nil {
		t.Fatalf("提案が記録されていない: %+v", out)
	}
	want := workspaceai.Proposal{
		ID:      got.ID,
		UserID:  staffUserID,
		Kind:    workspaceai.KindAddRow,
		TableID: string(f.table.ID),
		Cells: map[workspace.ColumnID]workspace.CellValue{
			f.columnID(t, columnTitle): workspace.CellValue(`"資料作成"`),
			"c-owner":                  workspace.CellValue(`[{"id":"u-sato","name":"佐藤"}]`),
			"c-due":                    workspace.CellValue(`"2026-12-20"`),
		},
		ExpiresAt: toolsNow.Add(workspaceai.ProposalTTL),
	}
	assertEqual(t, *got, want)
	assertEqual(t, out.Failed, false)
}

// 条件: スタッフが、日付の形式でない値を含む行の追加を提案する。
// 期待: 理由がツールの結果（失敗）として返り、提案は記録されない。
func TestProposeAddRow_InvalidDate_ReturnsReasonWithoutProposal(t *testing.T) {
	f := newFixture(t, true)
	input := map[string]string{"table_id": string(f.table.ID), "cells_json": `{"期限":"来週"}`}

	out := f.call(toolProposeAddRow, input)

	assertEqual(t, out, llm.ToolOutput{Text: "列「期限」: 日付は YYYY-MM-DD か YYYY/M/D の形式で入力してください", Failed: true})
	assertEqual(t, f.session.Proposal() == nil, true)
}

// 条件: 表示名に「田中」を含む人が 2 人いるとき、担当を「田中」で指定して行の追加を提案する。
// 期待: 「田中 を 1 人に決められません」が失敗として返り、提案は記録されない。
func TestProposeAddRow_AmbiguousPerson_ReturnsErrorWithoutProposal(t *testing.T) {
	f := newFixture(t, true)
	input := map[string]string{"table_id": string(f.table.ID), "cells_json": `{"担当":"田中"}`}

	out := f.call(toolProposeAddRow, input)

	assertEqual(t, out, llm.ToolOutput{Text: "田中 を 1 人に決められません", Failed: true})
	assertEqual(t, f.session.Proposal() == nil, true)
}

// 条件: 表示名が「鈴木」の人と「鈴木一郎」の人がいるとき、担当を「鈴木」で指定して行の追加を提案する。
// 期待: 表示名が完全に一致する「鈴木」の人に決まり、提案が記録される。
func TestProposeAddRow_ExactNameAlsoPartOfAnother_ResolvesToExactMatch(t *testing.T) {
	f := newFixture(t, true)
	f.members.SetMembers(
		guildmember.Member{UserID: "u-suzuki", DisplayName: "鈴木"},
		guildmember.Member{UserID: "u-suzuki-ichiro", DisplayName: "鈴木一郎"},
	)
	input := map[string]string{"table_id": string(f.table.ID), "cells_json": `{"担当":"鈴木"}`}

	f.call(toolProposeAddRow, input)

	got := f.session.Proposal()
	if got == nil {
		t.Fatalf("提案が記録されていない")
	}
	want := map[workspace.ColumnID]workspace.CellValue{"c-owner": workspace.CellValue(`[{"id":"u-suzuki","name":"鈴木"}]`)}
	assertEqual(t, got.Cells, want)
}

// 条件: ゴミ箱にある表への行の追加を提案する。
// 期待: 「見つかりません」が失敗として返り、提案は記録されない。
func TestProposeAddRow_TableInTrash_ReturnsNotFoundWithoutProposal(t *testing.T) {
	f := newFixture(t, true)
	if err := f.svc.TrashTable(context.Background(), actor, f.table.ID); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}
	input := map[string]string{"table_id": string(f.table.ID), "cells_json": `{"名前":"x"}`}

	out := f.call(toolProposeAddRow, input)

	assertEqual(t, out, llm.ToolOutput{Text: "見つかりません", Failed: true})
	assertEqual(t, f.session.Proposal() == nil, true)
}

// 条件: スタッフが、選択肢にないラベルを状態に指定し、担当に佐藤を指定して行の追加を提案する。
// 期待: 確認メッセージに、変更の種類・表の名前・「列名: 値」の一覧（人は表示名）・選択肢を加える旨が含まれる。
func TestProposeAddRow_NewSelectLabel_ConfirmationListsValuesAndNewOption(t *testing.T) {
	f := newFixture(t, true)
	input := map[string]string{
		"table_id":   string(f.table.ID),
		"cells_json": `{"名前":"資料作成","担当":"佐藤","状態":"完了"}`,
	}

	f.call(toolProposeAddRow, input)

	want := strings.Join([]string{
		"表「売上」に行を追加します。",
		"- 名前: 資料作成",
		"- 担当: 佐藤",
		"- 状態: 完了",
		"列「状態」の選択肢に「完了」を加えます。",
	}, "\n")
	assertEqual(t, f.session.Confirmation(), want)
}

// 条件: セルが 2 つある行の、1 つだけを変更する提案をする。
// 期待: Cells には変更する列だけが入り、BaseCells には行の全セルの現在の version が入る（7.8）。
func TestProposeUpdateRow_RecordsVersionsOfAllCells(t *testing.T) {
	f := newFixture(t, true)
	titleID := f.columnID(t, columnTitle)
	row := f.addRow(t, map[workspace.ColumnID]workspace.CellValue{
		titleID:    workspace.CellValue(`"資料作成"`),
		"c-status": workspace.CellValue(`"未着手"`),
	})
	input := map[string]string{
		"table_id":   string(f.table.ID),
		"row_id":     string(row.ID),
		"cells_json": `{"状態":"未着手","名前":"資料作成（改）"}`,
	}

	f.call(toolProposeUpdateRow, input)

	got := f.session.Proposal()
	if got == nil {
		t.Fatal("提案が記録されていない")
	}
	want := workspaceai.Proposal{
		ID:      got.ID,
		UserID:  staffUserID,
		Kind:    workspaceai.KindUpdateRow,
		TableID: string(f.table.ID),
		RowID:   string(row.ID),
		Cells: map[workspace.ColumnID]workspace.CellValue{
			titleID:    workspace.CellValue(`"資料作成（改）"`),
			"c-status": workspace.CellValue(`"未着手"`),
		},
		BaseCells: map[workspace.ColumnID]int{titleID: row.Cells[titleID].Version, "c-status": row.Cells["c-status"].Version},
		ExpiresAt: toolsNow.Add(workspaceai.ProposalTTL),
	}
	assertEqual(t, *got, want)
}

// 条件: 存在しない行の変更を提案する。
// 期待: 「見つかりません」が失敗として返り、提案は記録されない。
func TestProposeUpdateRow_UnknownRow_ReturnsNotFoundWithoutProposal(t *testing.T) {
	f := newFixture(t, true)
	input := map[string]string{"table_id": string(f.table.ID), "row_id": "no-such-row", "cells_json": `{"名前":"x"}`}

	out := f.call(toolProposeUpdateRow, input)

	assertEqual(t, out, llm.ToolOutput{Text: "見つかりません", Failed: true})
	assertEqual(t, f.session.Proposal() == nil, true)
}

// 条件: 1 件目の提案を記録した後で、同じ実行の中で 2 件目の提案をする。
// 期待: 「提案は 1 回の依頼で 1 件だけです」が失敗として返り、記録済みの提案は 1 件目のまま。
func TestPropose_SecondProposal_Rejected(t *testing.T) {
	f := newFixture(t, true)
	f.call(toolProposeCreatePage, map[string]string{"title": "議事録", "markdown": "本文"})
	first := *f.session.Proposal()

	out := f.call(toolProposeCreatePage, map[string]string{"title": "別のページ", "markdown": "本文"})

	assertEqual(t, out, llm.ToolOutput{Text: "提案は 1 回の依頼で 1 件だけです", Failed: true})
	assertEqual(t, *f.session.Proposal(), first)
}

// 条件: スタッフでない人が、提案ツールを呼ぶ。
// 期待: 「スタッフだけが変更できます」が失敗として返り、提案は記録されず、denied が立つ。
func TestPropose_NonStaff_DeniedWithoutRecording(t *testing.T) {
	f := newFixture(t, false)

	out := f.call(toolProposeCreatePage, map[string]string{"title": "議事録", "markdown": "本文"})

	assertEqual(t, out, llm.ToolOutput{Text: "スタッフだけが変更できます", Failed: true})
	assertEqual(t, f.session.Proposal() == nil, true)
	assertEqual(t, f.session.Denied(), true)
}

// 条件: スタッフでない人が、検証に失敗する内容（存在しない表）で提案ツールを呼ぶ。
// 期待: 内容より先にスタッフかどうかが判定され、「スタッフだけが変更できます」が返る。
func TestPropose_NonStaffWithInvalidInput_DeniedBeforeValidation(t *testing.T) {
	f := newFixture(t, false)

	out := f.call(toolProposeAddRow, map[string]string{"table_id": "no-such-table", "cells_json": `{}`})

	assertEqual(t, out, llm.ToolOutput{Text: "スタッフだけが変更できます", Failed: true})
	assertEqual(t, f.session.Denied(), true)
}

// 条件: 8,000 字を超える本文のページを読む。
// 期待: 本文は rune で 8,000 字までに切られ、省略を示す文が付く。読んだページが根拠に加わる。
func TestReadPage_LongBody_TruncatedTo8000Chars(t *testing.T) {
	f := newFixture(t, true)
	body := strings.Repeat("あ", workspaceai.MaxPageChars+500)
	content := json.RawMessage(`[{"id":"1","type":"paragraph","props":{},"content":[{"type":"text","text":"` + body + `","styles":{}}],"children":[]}]`)
	page, err := f.svc.CreatePage(context.Background(), actor, workspace.NewPage{Title: "長いページ", Content: content})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}

	out := f.call(toolReadPage, map[string]string{"page_id": string(page.ID)})

	want := llm.ToolOutput{Text: "# 長いページ\n\n" + strings.Repeat("あ", workspaceai.MaxPageChars) + workspaceai.TruncatedNotice}
	assertEqual(t, out, want)
	assertEqual(t, f.session.Read(), []workspaceai.Source{{Kind: "page", ID: string(page.ID), Title: "長いページ"}})
}

// 条件: ゴミ箱にあるページを読む。
// 期待: 「見つかりません」が失敗として返り、根拠には加わらない。
func TestReadPage_PageInTrash_ReturnsNotFoundAndNotRecorded(t *testing.T) {
	f := newFixture(t, true)
	page, err := f.svc.CreatePage(context.Background(), actor, workspace.NewPage{Title: "古いページ"})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if err := f.svc.TrashPage(context.Background(), actor, page.ID); err != nil {
		t.Fatalf("TrashPage: %v", err)
	}

	out := f.call(toolReadPage, map[string]string{"page_id": string(page.ID)})

	assertEqual(t, out, llm.ToolOutput{Text: "見つかりません", Failed: true})
	assertEqual(t, len(f.session.Read()), 0)
}

// 条件: 行のある表を読む。
// 期待: 表の名前、列（型と選択肢）、行（row_id と「列名: 値」）が返り、読んだ表が根拠に加わる。
func TestReadTable_TableWithRow_ListsColumnsAndRows(t *testing.T) {
	f := newFixture(t, true)
	row := f.addRow(t, map[workspace.ColumnID]workspace.CellValue{
		f.columnID(t, columnTitle): workspace.CellValue(`"資料作成"`),
		"c-owner":                  workspace.CellValue(`[{"id":"u-sato","name":"佐藤"}]`),
	})

	out := f.call(toolReadTable, map[string]string{"table_id": string(f.table.ID)})

	want := strings.Join([]string{
		"表: 売上",
		"列:",
		"- 名前 (text)",
		"- 担当 (person)",
		"- 期限 (date)",
		"- 状態 (select) 選択肢: 未着手",
		"行（1 件中 1 件を表示）:",
		"- row_id=" + string(row.ID) + " | 名前: 資料作成 | 担当: 佐藤 | 期限:  | 状態: ",
	}, "\n")
	assertEqual(t, out, llm.ToolOutput{Text: want})
	assertEqual(t, f.session.Read(), []workspaceai.Source{{Kind: "table", ID: string(f.table.ID), Title: tableName}})
}

// 条件: AI に渡すツールの一覧を作る。
// 期待: 検索・読み取り 3 つと提案 3 つの 6 つだけで、削除・列・ビューのツールはない（7.5）。
func TestNewTools_HasNoDeleteOrSchemaTools(t *testing.T) {
	f := newFixture(t, true)

	got := toolNames(f.tools)

	want := map[string]bool{
		toolSearchWorkspace: true, toolReadPage: true, toolReadTable: true,
		toolProposeAddRow: true, toolProposeUpdateRow: true, toolProposeCreatePage: true,
	}
	assertEqual(t, got, want)
}

// getTableFailingStore は GetTable だけが失敗する Store（DynamoDB の障害の再現）。
type getTableFailingStore struct{ workspace.Store }

func (getTableFailingStore) GetTable(context.Context, workspace.TableID) (workspace.TableSnapshot, error) {
	return workspace.TableSnapshot{}, errors.New("dynamodb unavailable")
}

// 条件: ストアの失敗（ドメインの誤りではない内部エラー）で、表を読むツールが失敗する。
// 期待: AI には原因を見せない固定の文が失敗として返り、読んだ根拠には加わらない（原因はログに残る）。
func TestReadTable_StoreFailure_ReturnsGenericFailure(t *testing.T) {
	svc := workspace.NewService(getTableFailingStore{workspacetest.NewMemoryStore()}, func() time.Time { return toolsNow })
	session := workspaceai.NewSession(staffUserID, true)
	_, run := workspaceai.NewTools(svc, guildmembertest.NewDirectory(), session, func() time.Time { return toolsNow }, slog.New(slog.DiscardHandler))

	out := run(context.Background(), llm.ToolCall{Name: toolReadTable, Input: map[string]string{"table_id": "t-1"}})

	assertEqual(t, out, llm.ToolOutput{Text: "内部エラーのため処理できませんでした", Failed: true})
	assertEqual(t, len(session.Read()), 0)
}
