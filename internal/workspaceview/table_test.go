package workspaceview

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"discord-ai-assistant/internal/workspace"
)

const (
	colName     = workspace.ColumnID("c-name")
	colCategory = workspace.ColumnID("c-category")
	colNumber   = workspace.ColumnID("c-number")
)

func salesTable() workspace.Table {
	return workspace.Table{
		ID:   "t1",
		Name: "売上",
		Columns: []workspace.Column{
			{ID: colName, Name: "名前", Type: workspace.ColumnText},
			{ID: colCategory, Name: "区分", Type: workspace.ColumnText},
			{ID: colNumber, Name: "番号", Type: workspace.ColumnText},
		},
	}
}

// 条件: 区分 A が 12 行、区分 B が 2 行ある表。ビューは「区分 = A」で絞り、番号の降順に並べ、名前の列だけを表示する。設定の表示行数は 10。
// 内容: 区分 A の行が番号の降順で先頭 10 行だけ、名前の列だけで返り、全 12 行のうち 10 行の案内とリンクが付く（6.4）。
func TestTableCommand_ViewWithFilterAndSort_ReturnsFirstRowsInOrder(t *testing.T) {
	s := newScenario()
	view := workspace.View{
		ID:               "v1",
		Name:             "A だけ",
		Layout:           workspace.LayoutGrid,
		Filters:          []workspace.Filter{{ColumnID: colCategory, Op: workspace.FilterOpEquals, Value: "A"}},
		Sorts:            []workspace.Sort{{ColumnID: colNumber, Descending: true}},
		VisibleColumnIDs: []workspace.ColumnID{colName},
		Order:            "a1",
	}
	s.addTable(t, salesTable(), view)
	for i := 1; i <= 14; i++ {
		category := "A"
		if i > 12 {
			category = "B"
		}
		s.addRow(t, "t1", fmt.Sprintf("r%02d", i), fmt.Sprintf("a%02d", i), map[workspace.ColumnID]string{
			colName: fmt.Sprintf("n%02d", i), colCategory: category, colNumber: fmt.Sprintf("%02d", i),
		})
	}
	cmd := NewTableCommand(s.deps)
	rows := []string{}
	for i := 12; i >= 3; i-- { // 番号の降順の先頭 10 行（12 から 3）
		rows = append(rows, fmt.Sprintf("- 名前: n%02d", i))
	}
	want := "**売上 / A だけ**\n\n" + joinParagraphs(rows) +
		"\n\n全 12 行のうち先頭 10 行を表示しています" +
		"\n\n[Web で開く](https://web.example/tables/t1)"

	got, err := cmd.Execute(context.Background(), invocation("table", "view", "A だけ"))

	assertReply(t, got, err, want)
}

func joinParagraphs(rows []string) string {
	return strings.Join(rows, "\n\n")
}

// 条件: 表示行数以下の行しかなく、スタッフが開く。
// 内容: 「全 N 行のうち」の案内は付かず、リンクは「編集する」になる。
func TestTableCommand_FewRows_ReturnsAllRowsWithoutNoticeForStaff(t *testing.T) {
	s := newScenario()
	s.addTable(t, salesTable(), workspace.View{ID: "v1", Name: "一覧", Layout: workspace.LayoutGrid, VisibleColumnIDs: []workspace.ColumnID{colName}, Order: "a1"})
	s.addRow(t, "t1", "r1", "a1", map[workspace.ColumnID]string{colName: "山田"})
	cmd := NewTableCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("table", "view", "一覧", testStaffRole))

	assertReply(t, got, err, "**売上 / 一覧**\n\n- 名前: 山田\n\n[編集する](https://web.example/tables/t1)")
}

// 条件: 2 つのビューが部分一致し、完全一致は無い。
// 内容: 件数の案内と、「表名 / ビュー名」のリンクの一覧が返る。
func TestTableCommand_ManyMatches_ReturnsCandidateLinks(t *testing.T) {
	s := newScenario()
	s.addTable(t, salesTable(),
		workspace.View{ID: "v1", Name: "月次", Layout: workspace.LayoutGrid, Order: "a1"},
		workspace.View{ID: "v2", Name: "月別", Layout: workspace.LayoutGrid, Order: "a2"},
	)
	cmd := NewTableCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("table", "view", "月"))

	assertReply(t, got, err, joinLines(
		"一致するビューが 2 件あります",
		"- [売上 / 月次](https://web.example/tables/t1)",
		"- [売上 / 月別](https://web.example/tables/t1)",
	))
}

// 条件: 一致するビューが無い。
// 内容: 「一致するビューがありません」の案内で終わる。
func TestTableCommand_NoMatch_ReturnsGuided(t *testing.T) {
	s := newScenario()
	s.addTable(t, salesTable(), workspace.View{ID: "v1", Name: "一覧", Layout: workspace.LayoutGrid, Order: "a1"})
	cmd := NewTableCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("table", "view", "存在しない"))

	assertGuided(t, got, err, "一致するビューがありません", reasonViewNotFound)
}

// 条件: ワークスペースとは別のサーバから実行する。
// 内容: サーバが違う旨の案内で終わる。
func TestTableCommand_OtherGuild_ReturnsGuided(t *testing.T) {
	s := newScenario()
	cmd := NewTableCommand(s.deps)
	inv := invocation("table", "view", "一覧")
	inv.GuildID = "guild-other"

	got, err := cmd.Execute(context.Background(), inv)

	assertGuided(t, got, err, "このコマンドはワークスペースのサーバでだけ使えます", reasonOtherGuild)
}

// 条件: 別々の表に、同じ名前のビュー「一覧」がある。
// 内容: 完全一致が 2 件あるので、どちらかを選ばず、候補の一覧が返る。
func TestTableCommand_SameViewNameInTwoTables_ReturnsCandidateLinks(t *testing.T) {
	s := newScenario()
	other := salesTable()
	other.ID, other.Name = "t2", "経費"
	s.addTable(t, salesTable(), workspace.View{ID: "v1", Name: "一覧", Layout: workspace.LayoutGrid, Order: "a1"})
	s.addTable(t, other, workspace.View{ID: "v2", Name: "一覧", Layout: workspace.LayoutGrid, Order: "a1"})
	cmd := NewTableCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("table", "view", "一覧"))

	assertReply(t, got, err, joinLines(
		"一致するビューが 2 件あります",
		"- [売上 / 一覧](https://web.example/tables/t1)",
		"- [経費 / 一覧](https://web.example/tables/t2)",
	))
}

// 条件: 検索で一致した後、表の読み出しが ErrNotFound を返す（その間に消えた）。
// 内容: 失敗にせず、一致するビューが無い旨の案内で終わる。
func TestTableCommand_TableGoneAfterSearch_ReturnsGuided(t *testing.T) {
	s := newScenario()
	s.addTable(t, salesTable(), workspace.View{ID: "v1", Name: "一覧", Layout: workspace.LayoutGrid, Order: "a1"})
	s.useStore(afterSearchStore{MemoryStore: s.store, getTable: func(workspace.TableSnapshot, error) (workspace.TableSnapshot, error) {
		return workspace.TableSnapshot{}, workspace.ErrNotFound
	}})
	cmd := NewTableCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("table", "view", "一覧"))

	assertGuided(t, got, err, "一致するビューがありません", reasonViewNotFound)
}

// 条件: 検索で一致した後、表の読み出しがゴミ箱の印の付いた表を返す（その間にゴミ箱へ入った）。
// 内容: 行は出さず、一致するビューが無い旨の案内で終わる。
func TestTableCommand_TableTrashedAfterSearch_ReturnsGuided(t *testing.T) {
	s := newScenario()
	s.addTable(t, salesTable(), workspace.View{ID: "v1", Name: "一覧", Layout: workspace.LayoutGrid, Order: "a1"})
	s.useStore(afterSearchStore{MemoryStore: s.store, getTable: func(snap workspace.TableSnapshot, err error) (workspace.TableSnapshot, error) {
		snap.Table.Trash = trashedMark
		return snap, err
	}})
	cmd := NewTableCommand(s.deps)

	got, err := cmd.Execute(context.Background(), invocation("table", "view", "一覧"))

	assertGuided(t, got, err, "一致するビューがありません", reasonViewNotFound)
}
