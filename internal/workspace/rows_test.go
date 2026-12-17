package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/orderkey"
	"discord-ai-assistant/internal/workspace/workspacetest"
)

const (
	memoColumnID    workspace.ColumnID = "c-memo"
	dateColumnID    workspace.ColumnID = "c-date"
	statusColumnID  workspace.ColumnID = "c-status"
	firstRowID      workspace.RowID    = "r-1"
	secondRowID     workspace.RowID    = "r-2"
	invalidDateMsg                     = "日付は YYYY-MM-DD か YYYY/M/D の形式で入力してください"
	tooManyCellsMsg                    = "一度に変更できるセルは 500 件までです"
)

// mustCreateTableWithColumns は「名前」列に加えて、extra の列を持つ表を作って返す。
func mustCreateTableWithColumns(t *testing.T, svc *workspace.Service, extra ...workspace.Column) workspace.Table {
	t.Helper()
	table := mustCreateTable(t, svc, salesTableName)
	for _, c := range extra {
		var err error
		table, err = svc.ChangeColumns(context.Background(), table.ID, workspace.ColumnChange{Kind: workspace.ColumnChangeKindAdd, Column: c})
		if err != nil {
			t.Fatalf("ChangeColumns: %v", err)
		}
	}
	return table
}

func mustAddRow(t *testing.T, svc *workspace.Service, id workspace.TableID, row workspace.NewRow) workspace.Row {
	t.Helper()
	added, err := svc.AddRow(context.Background(), id, row)
	if err != nil {
		t.Fatalf("AddRow: %v", err)
	}
	return added
}

func mustChangeCells(t *testing.T, svc *workspace.Service, id workspace.TableID, changes ...workspace.CellChange) workspace.CellChangeOutcome {
	t.Helper()
	outcome, err := svc.ChangeCells(context.Background(), id, changes)
	if err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}
	return outcome
}

// mustFillRows は Service を通さずに、行を n 行まで直接 Store に入れる。
func mustFillRows(t *testing.T, store *workspacetest.MemoryStore, id workspace.TableID, n int) {
	t.Helper()
	order := ""
	for i := 0; i < n; i++ {
		var err error
		order, err = orderkey.After(order)
		if err != nil {
			t.Fatalf("orderkey.After: %v", err)
		}
		row := workspace.Row{ID: workspace.RowID(fmt.Sprintf("filled-%d", i)), Order: order, Cells: map[workspace.ColumnID]workspace.Cell{}}
		if err := store.InsertRow(context.Background(), id, row, workspace.MaxRows); err != nil {
			t.Fatalf("InsertRow: %v", err)
		}
	}
}

func assertOutcomeEqual(t *testing.T, got, want workspace.CellChangeOutcome) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("outcome = %+v, want %+v", got, want)
	}
}

func assertRowsEqual(t *testing.T, got, want []workspace.Row) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %+v, want %+v", got, want)
	}
}

// 条件: 同じ行の別々のセルを、どちらも baseVersion 0 で同時に変更する。
// 期待: 2 つのセルとも ok で、version 1 で保存される（変更していないセルとは衝突しない）。
func TestChangeCells_DifferentCellsSameRow_BothSaved(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc, workspace.Column{ID: memoColumnID, Name: "メモ", Type: workspace.ColumnText})
	nameID := table.Columns[0].ID
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	changes := []workspace.CellChange{
		{RowID: firstRowID, ColumnID: nameID, Value: json.RawMessage(`"りんご"`)},
		{RowID: firstRowID, ColumnID: memoColumnID, Value: json.RawMessage(`"赤い"`)},
	}

	got, err := svc.ChangeCells(context.Background(), table.ID, changes)

	if err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}
	want := workspace.CellChangeOutcome{
		Results: []workspace.CellResult{
			{RowID: firstRowID, ColumnID: nameID, Status: workspace.CellOK, Cell: workspace.Cell{Value: json.RawMessage(`"りんご"`), Version: 1}},
			{RowID: firstRowID, ColumnID: memoColumnID, Status: workspace.CellOK, Cell: workspace.Cell{Value: json.RawMessage(`"赤い"`), Version: 1}},
		},
		Columns: table.Columns,
	}
	assertOutcomeEqual(t, got, want)
}

// 条件: セルが version 1 に進んだあとで、baseVersion 0 のまま同じセルを変更する。
// 期待: そのセルは conflict になり、最新のセル（値と version 1）が返る。保存済みの値は変わらない。
func TestChangeCells_SameCellStaleVersion_ReturnsConflictWithLatest(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	nameID := table.Columns[0].ID
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	mustChangeCells(t, svc, table.ID, workspace.CellChange{RowID: firstRowID, ColumnID: nameID, Value: json.RawMessage(`"先の人"`)})
	stale := []workspace.CellChange{{RowID: firstRowID, ColumnID: nameID, Value: json.RawMessage(`"後の人"`), BaseVersion: 0}}

	got, err := svc.ChangeCells(context.Background(), table.ID, stale)

	if err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}
	want := workspace.CellChangeOutcome{
		Results: []workspace.CellResult{
			{RowID: firstRowID, ColumnID: nameID, Status: workspace.CellConflict, Cell: workspace.Cell{Value: json.RawMessage(`"先の人"`), Version: 1}},
		},
		Columns: table.Columns,
	}
	assertOutcomeEqual(t, got, want)
	wantRows := []workspace.Row{{ID: firstRowID, Order: firstOrderKey, Cells: map[workspace.ColumnID]workspace.Cell{nameID: {Value: json.RawMessage(`"先の人"`), Version: 1}}}}
	assertRowsEqual(t, mustGetTable(t, svc, table.ID).Rows, wantRows)
}

// 条件: 日付列に日付でない値を、テキスト列には正しい値を、同時に変更する。
// 期待: 日付のセルだけ invalid（理由つき）になり、テキストのセルは保存される。
func TestChangeCells_InvalidValue_OtherCellsStillSaved(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc, workspace.Column{ID: dateColumnID, Name: "日付", Type: workspace.ColumnDate})
	nameID := table.Columns[0].ID
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	changes := []workspace.CellChange{
		{RowID: firstRowID, ColumnID: dateColumnID, Value: json.RawMessage(`"あした"`)},
		{RowID: firstRowID, ColumnID: nameID, Value: json.RawMessage(`"りんご"`)},
	}

	got, err := svc.ChangeCells(context.Background(), table.ID, changes)

	if err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}
	want := workspace.CellChangeOutcome{
		Results: []workspace.CellResult{
			{RowID: firstRowID, ColumnID: dateColumnID, Status: workspace.CellInvalid, Message: invalidDateMsg},
			{RowID: firstRowID, ColumnID: nameID, Status: workspace.CellOK, Cell: workspace.Cell{Value: json.RawMessage(`"りんご"`), Version: 1}},
		},
		Columns: table.Columns,
	}
	assertOutcomeEqual(t, got, want)
}

// 条件: 選択肢のない select 列に、2 つの行から別々の新しいラベルを同時に書く。
// 期待: 列に 2 つの選択肢が、既定の色の並びの先頭から順（gray、brown）に加わり、Columns に返る。保存された表の列も同じ。
func TestChangeCells_NewSelectLabel_AddsOptionWithColor(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc, workspace.Column{ID: statusColumnID, Name: "状態", Type: workspace.ColumnSelect})
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: "a0"})
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: secondRowID, Order: "a1"})
	changes := []workspace.CellChange{
		{RowID: firstRowID, ColumnID: statusColumnID, Value: json.RawMessage(`"未着手"`)},
		{RowID: secondRowID, ColumnID: statusColumnID, Value: json.RawMessage(`"完了"`)},
	}

	got, err := svc.ChangeCells(context.Background(), table.ID, changes)

	if err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}
	wantColumns := []workspace.Column{
		table.Columns[0],
		{ID: statusColumnID, Name: "状態", Type: workspace.ColumnSelect, Options: []workspace.SelectOption{{Label: "未着手", Color: "gray"}, {Label: "完了", Color: "brown"}}},
	}
	want := workspace.CellChangeOutcome{
		Results: []workspace.CellResult{
			{RowID: firstRowID, ColumnID: statusColumnID, Status: workspace.CellOK, Cell: workspace.Cell{Value: json.RawMessage(`"未着手"`), Version: 1}},
			{RowID: secondRowID, ColumnID: statusColumnID, Status: workspace.CellOK, Cell: workspace.Cell{Value: json.RawMessage(`"完了"`), Version: 1}},
		},
		Columns: wantColumns,
	}
	assertOutcomeEqual(t, got, want)
	if saved := mustGetTable(t, svc, table.ID).Table.Columns; !reflect.DeepEqual(saved, wantColumns) {
		t.Errorf("saved columns = %+v, want %+v", saved, wantColumns)
	}
}

// 条件: 選択肢のない select 列に、新しいラベルを持つ行を足す。
// 期待: 列に、既定の色の先頭（gray）の選択肢が加わる。
func TestAddRow_NewSelectLabel_AddsOptionToColumn(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc, workspace.Column{ID: statusColumnID, Name: "状態", Type: workspace.ColumnSelect})
	row := workspace.NewRow{ID: firstRowID, Order: firstOrderKey, Cells: map[workspace.ColumnID]workspace.CellValue{statusColumnID: json.RawMessage(`"未着手"`)}}

	_, err := svc.AddRow(context.Background(), table.ID, row)

	if err != nil {
		t.Fatalf("AddRow: %v", err)
	}
	want := []workspace.Column{
		table.Columns[0],
		{ID: statusColumnID, Name: "状態", Type: workspace.ColumnSelect, Options: []workspace.SelectOption{{Label: "未着手", Color: "gray"}}},
	}
	if got := mustGetTable(t, svc, table.ID).Table.Columns; !reflect.DeepEqual(got, want) {
		t.Errorf("columns = %+v, want %+v", got, want)
	}
}

// 条件: 上限（500 件）を 1 件超える 501 件のセル変更を渡す。
// 期待: *InvalidValueError が返り、どのセルも書かれない。
func TestChangeCells_Over500_ReturnsInvalidValue(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	changes := make([]workspace.CellChange, workspace.MaxCellChanges+1)
	for i := range changes {
		changes[i] = workspace.CellChange{RowID: firstRowID, ColumnID: table.Columns[0].ID, Value: json.RawMessage(`"x"`)}
	}

	_, err := svc.ChangeCells(context.Background(), table.ID, changes)

	want := &workspace.InvalidValueError{Reason: tooManyCellsMsg}
	var got *workspace.InvalidValueError
	if !errors.As(err, &got) || !reflect.DeepEqual(got, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if rows := mustGetTable(t, svc, table.ID).Rows; len(rows[0].Cells) != 0 {
		t.Errorf("cells = %+v, want none", rows[0].Cells)
	}
}

// 条件: ゴミ箱にある表のセルを変更する。
// 期待: ErrInTrash が返る。
func TestChangeCells_TrashedTable_ReturnsErrInTrash(t *testing.T) {
	svc, store := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	trashTable(t, store, table.ID)
	changes := []workspace.CellChange{{RowID: firstRowID, ColumnID: table.Columns[0].ID, Value: json.RawMessage(`"x"`)}}

	_, err := svc.ChangeCells(context.Background(), table.ID, changes)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: 行が 999 行ある表に、1000 行目を足す。続けて 1001 行目を足す。
// 期待: 1000 行目は成功し、1001 行目は ErrRowLimit で失敗する。
func TestAddRow_At1000Rows_ReturnsErrRowLimit(t *testing.T) {
	tests := []struct {
		name         string
		existingRows int
		wantErr      error
	}{
		{name: "1000行目は成功する", existingRows: workspace.MaxRows - 1, wantErr: nil},
		{name: "1001行目は失敗する", existingRows: workspace.MaxRows, wantErr: workspace.ErrRowLimit},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, store := newTestService()
			table := mustCreateTableWithColumns(t, svc)
			mustFillRows(t, store, table.ID, tc.existingRows)
			next := workspace.NewRow{}

			_, err := svc.AddRow(context.Background(), table.ID, next)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// 条件: Order を指定せずに、行を 2 回足す。
// 期待: 2 行目の Order は 1 行目の後ろ（a1）になり、表の行は Order 順に並ぶ。
func TestAddRow_WithoutOrder_PlacesAfterLastRow(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID})
	second := workspace.NewRow{ID: secondRowID}

	got, err := svc.AddRow(context.Background(), table.ID, second)

	if err != nil {
		t.Fatalf("AddRow: %v", err)
	}
	want := workspace.Row{ID: secondRowID, Order: "a1", Cells: map[workspace.ColumnID]workspace.Cell{}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("row = %+v, want %+v", got, want)
	}
}

// 条件: 行を消して、消した行の ID・Order・値で同じ行を足し直す（取り消し）。
// 期待: 消す前と同じ内容の行が戻る。
func TestDeleteRow_ThenAddWithSameID_RestoresContent(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	nameID := table.Columns[0].ID
	cells := map[workspace.ColumnID]workspace.CellValue{nameID: json.RawMessage(`"りんご"`)}
	original := mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey, Cells: cells})
	deleted, err := svc.DeleteRow(context.Background(), table.ID, firstRowID)
	if err != nil {
		t.Fatalf("DeleteRow: %v", err)
	}
	restore := workspace.NewRow{ID: deleted.ID, Order: deleted.Order, Cells: map[workspace.ColumnID]workspace.CellValue{nameID: deleted.Cells[nameID].Value}}

	restored, err := svc.AddRow(context.Background(), table.ID, restore)

	if err != nil {
		t.Fatalf("AddRow: %v", err)
	}
	if !reflect.DeepEqual(restored, original) {
		t.Errorf("restored = %+v, want %+v", restored, original)
	}
	assertRowsEqual(t, mustGetTable(t, svc, table.ID).Rows, []workspace.Row{original})
}

// 条件: AI の提案のあと、提案に記録した行の別のセルが変更されてから、提案の内容を実行する。
// 期待: ErrConflict が返り、行は変更されない。
func TestUpdateRowIfUnchanged_OtherCellChangedAfterProposal_ReturnsConflict(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTableWithColumns(t, svc, workspace.Column{ID: memoColumnID, Name: "メモ", Type: workspace.ColumnText})
	nameID := table.Columns[0].ID
	proposed := mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey, Cells: map[workspace.ColumnID]workspace.CellValue{
		nameID:       json.RawMessage(`"りんご"`),
		memoColumnID: json.RawMessage(`"赤い"`),
	}})
	expected := map[workspace.ColumnID]int{nameID: proposed.Cells[nameID].Version, memoColumnID: proposed.Cells[memoColumnID].Version}
	mustChangeCells(t, svc, table.ID, workspace.CellChange{RowID: firstRowID, ColumnID: memoColumnID, Value: json.RawMessage(`"青い"`), BaseVersion: 1})
	update := map[workspace.ColumnID]workspace.CellValue{nameID: json.RawMessage(`"みかん"`)}

	_, err := svc.UpdateRowIfUnchanged(context.Background(), table.ID, firstRowID, update, expected)

	if !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
	wantRow := workspace.Row{ID: firstRowID, Order: firstOrderKey, Cells: map[workspace.ColumnID]workspace.Cell{
		nameID:       {Value: json.RawMessage(`"りんご"`), Version: 1},
		memoColumnID: {Value: json.RawMessage(`"青い"`), Version: 2},
	}}
	assertRowsEqual(t, mustGetTable(t, svc, table.ID).Rows, []workspace.Row{wantRow})
}

// 条件: ゴミ箱にある表に行を追加する。
// 期待: ErrInTrash が返る。
func TestAddRow_TrashedTable_ReturnsErrInTrash(t *testing.T) {
	svc, store := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	trashTable(t, store, table.ID)

	_, err := svc.AddRow(context.Background(), table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: ゴミ箱にある表の行を削除する。
// 期待: ErrInTrash が返る。
func TestDeleteRow_TrashedTable_ReturnsErrInTrash(t *testing.T) {
	svc, store := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	trashTable(t, store, table.ID)

	_, err := svc.DeleteRow(context.Background(), table.ID, firstRowID)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: ゴミ箱にある表の行を、記録した version の一致を条件に更新する。
// 期待: ErrInTrash が返る。
func TestUpdateRowIfUnchanged_TrashedTable_ReturnsErrInTrash(t *testing.T) {
	svc, store := newTestService()
	table := mustCreateTableWithColumns(t, svc)
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	trashTable(t, store, table.ID)
	cells := map[workspace.ColumnID]workspace.CellValue{table.Columns[0].ID: json.RawMessage(`"x"`)}

	_, err := svc.UpdateRowIfUnchanged(context.Background(), table.ID, firstRowID, cells, map[workspace.ColumnID]int{})

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

const (
	missingRowID  workspace.RowID = "r-missing"
	missingRowMsg                 = "この行は削除されています"
)

// 条件: 存在しない行のセルと、存在する行のセルを 1 回の変更に混ぜる（先に存在しない行を置く）。
// 期待: 存在しない行のセルは invalid（理由つき）になり、要求は打ち切られず、存在する行のセルは保存される。
func TestChangeCells_MissingRow_ReturnsInvalidAndContinues(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	nameID := table.Columns[0].ID
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: firstRowID, Order: firstOrderKey})
	changes := []workspace.CellChange{
		{RowID: missingRowID, ColumnID: nameID, Value: json.RawMessage(`"みかん"`)},
		{RowID: firstRowID, ColumnID: nameID, Value: json.RawMessage(`"りんご"`)},
	}

	got, err := svc.ChangeCells(context.Background(), table.ID, changes)

	if err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}
	want := workspace.CellChangeOutcome{
		Results: []workspace.CellResult{
			{RowID: missingRowID, ColumnID: nameID, Status: workspace.CellInvalid, Message: missingRowMsg},
			{RowID: firstRowID, ColumnID: nameID, Status: workspace.CellOK, Cell: workspace.Cell{Value: json.RawMessage(`"りんご"`), Version: 1}},
		},
		Columns: table.Columns,
	}
	assertOutcomeEqual(t, got, want)
}
