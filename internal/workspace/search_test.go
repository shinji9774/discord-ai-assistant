package workspace_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"discord-ai-assistant/internal/workspace"
)

func assertHitsEqual(t *testing.T, got, want []workspace.SearchHit) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hits = %+v, want %+v", got, want)
	}
}

// mustAddTextRow は表の最初の列（名前）にだけ text を入れた行を追加する。
func mustAddTextRow(t *testing.T, svc *workspace.Service, id workspace.TableID, text string) workspace.Row {
	t.Helper()
	snapshot := mustGetTable(t, svc, id)
	nameColumn := snapshot.Table.Columns[0].ID
	return mustAddRow(t, svc, id, workspace.NewRow{Cells: map[workspace.ColumnID]workspace.CellValue{nameColumn: workspace.CellValue(`"` + text + `"`)}})
}

func mustSavePageBody(t *testing.T, svc *workspace.Service, page workspace.Page, text string) {
	t.Helper()
	body := json.RawMessage(`[{"id":"1","type":"paragraph","content":[{"type":"text","text":"` + text + `","styles":{}}],"children":[]}]`)
	if _, err := svc.SavePage(context.Background(), editor, workspace.SavePageInput{ID: page.ID, Title: page.Title, Content: body, BaseVersion: page.Version}); err != nil {
		t.Fatalf("SavePage: %v", err)
	}
}

// 条件: 同じ語を、ページの本文と、表の行のセルに含む。語の大文字小文字は検索語と異なる。
// 期待: ページ、行の順で両方が返り、Snippet は一致したページの Markdown と、セルの文字列になる。
func TestSearch_MatchesPageBodyAndRowCell_ReturnsBoth(t *testing.T) {
	svc, _ := newTestService()
	page := mustCreatePage(t, svc, "議事録", "a0")
	mustSavePageBody(t, svc, page, "Budget を確認")
	table := mustCreateTable(t, svc, salesTableName)
	row := mustAddTextRow(t, svc, table.ID, "来期の BUDGET")
	mustCreatePage(t, svc, "無関係", "a1")

	got, err := svc.Search(context.Background(), "budget", 10)

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertHitsEqual(t, got, []workspace.SearchHit{
		{PageID: page.ID, Title: "議事録", Snippet: "Budget を確認\n"},
		{TableID: table.ID, RowID: row.ID, Title: salesTableName, Snippet: "来期の BUDGET"},
	})
}

// 条件: 一致する行を持つ表をゴミ箱に移す。
// 期待: その行は検索結果に含まれない。
func TestSearch_TrashedTable_RowsExcluded(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	mustAddTextRow(t, svc, table.ID, "見積もり依頼")
	if err := svc.TrashTable(context.Background(), editor, table.ID); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}

	got, err := svc.Search(context.Background(), "見積もり", 10)

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertHitsEqual(t, got, nil)
}

// 条件: 一致するセルが 3 行あり、limit を 2 にする。
// 期待: Order が先の 2 行だけが返る。
func TestSearch_MoreHitsThanLimit_StopsAtLimit(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	first := mustAddTextRow(t, svc, table.ID, "見積もり1")
	second := mustAddTextRow(t, svc, table.ID, "見積もり2")
	mustAddTextRow(t, svc, table.ID, "見積もり3")

	got, err := svc.Search(context.Background(), "見積もり", 2)

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertHitsEqual(t, got, []workspace.SearchHit{
		{TableID: table.ID, RowID: first.ID, Title: salesTableName, Snippet: "見積もり1"},
		{TableID: table.ID, RowID: second.ID, Title: salesTableName, Snippet: "見積もり2"},
	})
}

// 条件: 一致箇所（「検索」）の前後に 50 文字ずつ日本語が続くセルがある。
// 期待: Snippet は元の文字列の、一致箇所の前 40 文字、一致箇所、後ろ 40 文字になる。
func TestSearch_MatchInMiddle_SnippetIs40RunesEachSide(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	cell := "ああああああああああ" + "ああああああああああああああああああああああああああああああああああああああああ" + "検索" +
		"いいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいい" + "いいいいいいいいいい"
	row := mustAddTextRow(t, svc, table.ID, cell)

	got, err := svc.Search(context.Background(), "検索", 10)

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	wantSnippet := "ああああああああああああああああああああああああああああああああああああああああ" + "検索" +
		"いいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいいい"
	assertHitsEqual(t, got, []workspace.SearchHit{{TableID: table.ID, RowID: row.ID, Title: salesTableName, Snippet: wantSnippet}})
}

// 条件: セルの先頭に、小文字にすると長さが変わる 'İ'（U+0130）を含み、その後ろに検索語がある。
// 期待: panic せず、検索語を含む Snippet（セルの全文）が返る。
func TestSearch_CellWithDottedCapitalI_ReturnsSnippetContainingNeedle(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	row := mustAddTextRow(t, svc, table.ID, "İİ budget 確認")

	got, err := svc.Search(context.Background(), "budget", 10)

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertHitsEqual(t, got, []workspace.SearchHit{{TableID: table.ID, RowID: row.ID, Title: salesTableName, Snippet: "İİ budget 確認"}})
}

// 条件: 大文字小文字だけが違う文字列、内容が違う文字列。
// 内容: 前者は完全一致、後者は不一致と判定する（FindPages の完全一致と同じ正規化）。
func TestMatchesExactly_CaseDifferenceAndDifferentText_MatchesOnlyCaseDifference(t *testing.T) {
	got := []bool{
		workspace.MatchesExactly("Design", "design"),
		workspace.MatchesExactly("Design", "designs"),
	}

	want := []bool{true, false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MatchesExactly = %v, want %v", got, want)
	}
}
