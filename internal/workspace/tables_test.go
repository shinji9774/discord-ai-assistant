package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/workspacetest"
)

const (
	salesTableName = "売上"
	nameColumn     = "名前"
	allViewName    = "すべて"
	firstOrderKey  = "a0"
)

func mustCreateTable(t *testing.T, svc *workspace.Service, name string) workspace.Table {
	t.Helper()
	table, err := svc.CreateTable(context.Background(), editor, name)
	if err != nil {
		t.Fatalf("CreateTable: %v", err)
	}
	return table
}

func mustGetTable(t *testing.T, svc *workspace.Service, id workspace.TableID) workspace.TableSnapshot {
	t.Helper()
	snapshot, err := svc.GetTable(context.Background(), id)
	if err != nil {
		t.Fatalf("GetTable: %v", err)
	}
	return snapshot
}

func assertSnapshotEqual(t *testing.T, got, want workspace.TableSnapshot) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("snapshot = %+v, want %+v", got, want)
	}
}

func assertTableEqual(t *testing.T, got, want workspace.Table) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("table = %+v, want %+v", got, want)
	}
}

// 条件: 名前だけを指定して表を作る。
// 期待: 列「名前」（text）1 つと、ビュー「すべて」（grid）1 つを持つ表が保存される。
func TestCreateTable_New_HasNameColumnAndDefaultView(t *testing.T) {
	svc, _ := newTestService()
	ctx := context.Background()

	created, err := svc.CreateTable(ctx, editor, salesTableName)

	if err != nil {
		t.Fatalf("CreateTable: %v", err)
	}
	snapshot := mustGetTable(t, svc, created.ID)
	want := workspace.TableSnapshot{
		Table: workspace.Table{
			ID:      created.ID,
			Name:    salesTableName,
			Columns: []workspace.Column{{ID: created.Columns[0].ID, Name: nameColumn, Type: workspace.ColumnText}},
			Version: 1,
		},
		Rows:  []workspace.Row{},
		Views: []workspace.View{{ID: snapshot.Views[0].ID, Name: allViewName, Layout: workspace.LayoutGrid, Order: firstOrderKey}},
	}
	assertSnapshotEqual(t, snapshot, want)
	assertTableEqual(t, created, want.Table)
}

// 条件: 読んだ後に他の人がメタ情報を書いて version が進み、1 回目の書き込みが衝突する。
// 期待: 読み直してやり直し、列の追加が反映される。version は先に書かれた分も含めて進む。
func TestChangeColumns_ConcurrentMetaUpdate_RetriesAndApplies(t *testing.T) {
	svc, store := newTestService()
	created := mustCreateTable(t, svc, salesTableName)
	store.ConflictNextPutTableMeta()
	added := workspace.Column{ID: "c-date", Name: "日付", Type: workspace.ColumnDate}
	change := workspace.ColumnChange{Kind: workspace.ColumnChangeKindAdd, Column: added}

	got, err := svc.ChangeColumns(context.Background(), created.ID, change)

	if err != nil {
		t.Fatalf("ChangeColumns: %v", err)
	}
	want := workspace.Table{
		ID:      created.ID,
		Name:    salesTableName,
		Columns: []workspace.Column{created.Columns[0], added},
		Version: 3,
	}
	assertTableEqual(t, got, want)
	assertTableEqual(t, mustGetTable(t, svc, created.ID).Table, want)
}

// addColumnToViewFixture は、表示する列が explicit のビューと、空のビュー（CreateTable が作る既定のビュー）を持つ表に、日付の列を追加し、
// ビューごとの VisibleColumnIDs を返す。
func addColumnToViewFixture(t *testing.T, explicit []workspace.ColumnID) map[workspace.ViewID][]workspace.ColumnID {
	t.Helper()
	svc, _ := newTestService()
	created := mustCreateTable(t, svc, salesTableName)
	view := workspace.View{ID: "v-explicit", Name: "明示", Layout: workspace.LayoutGrid, VisibleColumnIDs: explicit, Order: "a1"}
	if _, err := svc.PutView(context.Background(), created.ID, view); err != nil {
		t.Fatalf("PutView: %v", err)
	}
	added := workspace.Column{ID: "c-date", Name: "日付", Type: workspace.ColumnDate}

	if _, err := svc.ChangeColumns(context.Background(), created.ID, workspace.ColumnChange{Kind: workspace.ColumnChangeKindAdd, Column: added}); err != nil {
		t.Fatalf("ChangeColumns: %v", err)
	}
	got := map[workspace.ViewID][]workspace.ColumnID{}
	for _, v := range mustGetTable(t, svc, created.ID).Views {
		got[v.ID] = v.VisibleColumnIDs
	}
	return got
}

// 条件: 表示する列を明示したビューがある表に、列を追加する。
// 期待: そのビューの末尾に新しい列が足される。
func TestChangeColumns_AddColumnToExplicitView_AppendsColumn(t *testing.T) {
	got := addColumnToViewFixture(t, []workspace.ColumnID{"c-name"})

	if !reflect.DeepEqual(got["v-explicit"], []workspace.ColumnID{"c-name", "c-date"}) {
		t.Errorf("explicit view columns = %v, want [c-name c-date]", got["v-explicit"])
	}
}

// 条件: 表示する列が空（全列を表示する）のビューだけがある表に、列を追加する。
// 期待: ビューの表示する列は空のまま。
func TestChangeColumns_AddColumnToEmptyView_StaysEmpty(t *testing.T) {
	got := addColumnToViewFixture(t, nil)

	for id, visible := range got {
		if len(visible) != 0 {
			t.Errorf("view %s visible columns = %v, want empty", id, visible)
		}
	}
}

// 条件: セルを持つ行がある表から、そのセルの列を削除する。
// 期待: 列は Columns から外れるが、行のセルは消えずに残る。
func TestChangeColumns_DeleteColumn_KeepsCellsInRows(t *testing.T) {
	svc, store := newTestService()
	created := mustCreateTable(t, svc, salesTableName)
	nameColumnID := created.Columns[0].ID
	cells := map[workspace.ColumnID]workspace.Cell{nameColumnID: {Value: json.RawMessage(`"りんご"`), Version: 1}}
	row := workspace.Row{ID: "r-1", Order: firstOrderKey, Cells: cells}
	if err := store.InsertRow(context.Background(), created.ID, row, workspace.MaxRows); err != nil {
		t.Fatalf("InsertRow: %v", err)
	}
	change := workspace.ColumnChange{Kind: workspace.ColumnChangeKindDelete, ColumnID: nameColumnID}

	_, err := svc.ChangeColumns(context.Background(), created.ID, change)

	if err != nil {
		t.Fatalf("ChangeColumns: %v", err)
	}
	got := mustGetTable(t, svc, created.ID)
	if !reflect.DeepEqual(got.Table.Columns, []workspace.Column{}) {
		t.Errorf("columns = %+v, want none", got.Table.Columns)
	}
	if !reflect.DeepEqual(got.Rows, []workspace.Row{row}) {
		t.Errorf("rows = %+v, want %+v", got.Rows, []workspace.Row{row})
	}
}

// 条件: 表を埋め込んだページと、埋め込んでいないページと、埋め込んだがゴミ箱にあるページがある。
// 期待: 埋め込んでいてゴミ箱でないページだけが返る。
func TestPlacements_PageEmbedsTable_ReturnsPage(t *testing.T) {
	svc, store := newTestService()
	created := mustCreateTable(t, svc, salesTableName)
	embedding := mustCreatePage(t, svc, "埋め込みあり", "a0")
	trashed := mustCreatePage(t, svc, "ゴミ箱", "a1")
	mustCreatePage(t, svc, "埋め込みなし", "a2")
	body := json.RawMessage(`[{"id":"1","type":"tableView","props":{"tableId":"` + string(created.ID) + `"},"children":[]}]`)
	for _, p := range []workspace.Page{embedding, trashed} {
		if _, err := svc.SavePage(context.Background(), editor, workspace.SavePageInput{ID: p.ID, Title: p.Title, Content: body, BaseVersion: p.Version}); err != nil {
			t.Fatalf("SavePage: %v", err)
		}
	}
	trashPage(t, store, trashed.ID, &workspace.TrashMark{})

	got, err := svc.Placements(context.Background(), created.ID)

	if err != nil {
		t.Fatalf("Placements: %v", err)
	}
	assertSummariesEqual(t, got, []workspace.PageSummary{{ID: embedding.ID, Title: "埋め込みあり", Order: "a0"}})
}

// 条件: ビューを 2 つ持つ表を、表の名前だけで探す。
// 期待: その表の最初のビュー（Order が先のもの）だけが返る。
func TestFindViews_TableNameOnly_ReturnsFirstView(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreateTable(t, svc, salesTableName)
	firstView := mustGetTable(t, svc, created.ID).Views[0]
	if _, err := svc.PutView(context.Background(), created.ID, workspace.View{Name: "月別", Layout: workspace.LayoutCalendar}); err != nil {
		t.Fatalf("PutView: %v", err)
	}

	got, err := svc.FindViews(context.Background(), salesTableName)

	if err != nil {
		t.Fatalf("FindViews: %v", err)
	}
	want := []workspace.ViewRef{{TableID: created.ID, TableName: salesTableName, ViewID: firstView.ID, ViewName: allViewName}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("views = %+v, want %+v", got, want)
	}
}

// 条件: ゴミ箱にある表の名前を変更する。
// 期待: ErrInTrash が返る。
func TestRenameTable_TrashedTable_ReturnsErrInTrash(t *testing.T) {
	svc, store := newTestService()
	created := mustCreateTable(t, svc, salesTableName)
	trashTable(t, store, created.ID)

	_, err := svc.RenameTable(context.Background(), created.ID, "新しい名前")

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

func trashTable(t *testing.T, store *workspacetest.MemoryStore, id workspace.TableID) {
	t.Helper()
	if err := store.SetTableTrash(context.Background(), id, &workspace.TrashMark{}); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}
}

const (
	unknownColumnType       = "unknown"
	reasonInvalidColumnType = "列の種類が正しくありません"
)

// 条件: 既知でない型の列を、追加または更新として ChangeColumns に渡す。
// 期待: *InvalidValueError（理由は列の種類が正しくない旨）を返し、表は変わらない。
func TestChangeColumns_UnknownColumnType_ReturnsInvalidValueError(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreateTable(t, svc, salesTableName)
	existingID := created.Columns[0].ID
	cases := map[string]workspace.ColumnChange{
		"add":    {Kind: workspace.ColumnChangeKindAdd, Column: workspace.Column{Name: "x", Type: unknownColumnType}},
		"update": {Kind: workspace.ColumnChangeKindUpdate, Column: workspace.Column{ID: existingID, Name: "x", Type: unknownColumnType}},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := svc.ChangeColumns(context.Background(), created.ID, change)

			var invalid *workspace.InvalidValueError
			if !errors.As(err, &invalid) || invalid.Reason != reasonInvalidColumnType {
				t.Fatalf("err = %v, want InvalidValueError(%q)", err, reasonInvalidColumnType)
			}
			assertTableEqual(t, mustGetTable(t, svc, created.ID).Table, created)
		})
	}
}
