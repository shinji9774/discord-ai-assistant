//go:build integration

package workspacestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/google/uuid"

	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/orderkey"
)

var (
	editor   = workspace.Actor{UserID: "u1", Name: "編集者"}
	fixedNow = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	purgeAt  = fixedNow.Add(workspace.TrashRetention)
)

func newService() *workspace.Service {
	return workspace.NewService(store, func() time.Time { return fixedNow })
}

func mustCreateTable(t *testing.T, svc *workspace.Service, name string) workspace.Table {
	t.Helper()
	table, err := svc.CreateTable(context.Background(), editor, name)
	if err != nil {
		t.Fatalf("CreateTable: %v", err)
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

func mustTrashMark() *workspace.TrashMark {
	return &workspace.TrashMark{DeletedAt: fixedNow, DeletedBy: editor, PurgeAt: purgeAt}
}

// rawTTL は項目の ttl 属性を、Store を通さずに読む。無ければ false。
func rawTTL(t *testing.T, pk, sk string) (int64, bool) {
	t.Helper()
	out, err := client.GetItem(context.Background(), &dynamodb.GetItemInput{
		TableName:      aws.String(tableName),
		ConsistentRead: aws.Bool(true),
		Key:            map[string]types.AttributeValue{"PK": &types.AttributeValueMemberS{Value: pk}, "SK": &types.AttributeValueMemberS{Value: sk}},
	})
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	attr, ok := out.Item["ttl"].(*types.AttributeValueMemberN)
	if !ok {
		return 0, false
	}
	var ttl int64
	if _, err := fmt.Sscan(attr.Value, &ttl); err != nil {
		t.Fatalf("ttl %q: %v", attr.Value, err)
	}
	return ttl, true
}

// ttlsOf は表のメタ情報・行・ビューの ttl（無ければ 0）を、名前を付けて返す。
func ttlsOf(t *testing.T, tableID workspace.TableID, rowID workspace.RowID, viewID workspace.ViewID) map[string]int64 {
	t.Helper()
	pk := "TABLE#" + string(tableID)
	ttls := map[string]int64{}
	for name, sk := range map[string]string{"meta": "META", "row": "ROW#" + string(rowID), "view": "VIEW#" + string(viewID)} {
		ttls[name], _ = rawTTL(t, pk, sk)
	}
	return ttls
}

// 条件: ゴミ箱にあるページに、保存済みの version で保存する。
// 期待: ErrInTrash が返る。
func TestSavePage_TrashedPage_ReturnsErrInTrash(t *testing.T) {
	svc := newService()
	created, err := svc.CreatePage(context.Background(), editor, workspace.NewPage{Title: "削除済み", Order: "a0"})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if err := svc.TrashPage(context.Background(), editor, created.ID); err != nil {
		t.Fatalf("TrashPage: %v", err)
	}
	input := workspace.SavePageInput{ID: created.ID, Title: "x", Content: json.RawMessage(`[]`), BaseVersion: created.Version}

	_, err = svc.SavePage(context.Background(), editor, input)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: ゴミ箱にあるページに、古い version で保存する。
// 期待: ゴミ箱の判定より先に version の不一致が判定され、最新のページを持つ *ConflictError が返る。
func TestUpdatePageContent_StaleVersionOnTrashedPage_ReturnsConflictFirst(t *testing.T) {
	svc := newService()
	created, err := svc.CreatePage(context.Background(), editor, workspace.NewPage{Title: "削除済み", Order: "a0"})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	if err := svc.TrashPage(context.Background(), editor, created.ID); err != nil {
		t.Fatalf("TrashPage: %v", err)
	}
	content := workspace.PageContent{Title: "x", Content: json.RawMessage(`[]`), EmbeddedTableIDs: []workspace.TableID{}}

	_, err = store.UpdatePageContent(context.Background(), created.ID, content, created.Version+1)

	var conflict *workspace.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want *ConflictError", err)
	}
	if conflict.Latest.Version != created.Version {
		t.Errorf("Latest.Version = %d, want %d", conflict.Latest.Version, created.Version)
	}
}

// fillRows は表に count 行を、Service を通さず Store に直接足す。
func fillRows(t *testing.T, id workspace.TableID, count int) {
	t.Helper()
	order := ""
	for i := 0; i < count; i++ {
		var err error
		if order, err = orderkey.After(order); err != nil {
			t.Fatalf("orderkey.After: %v", err)
		}
		row := workspace.Row{ID: workspace.RowID(fmt.Sprintf("filled-%d", i)), Order: order, Cells: map[workspace.ColumnID]workspace.Cell{}}
		if err := store.InsertRow(context.Background(), id, row, workspace.MaxRows); err != nil {
			t.Fatalf("InsertRow: %v", err)
		}
	}
}

// 条件: 行が 999 行ある表に、1000 行目を足す。
// 期待: 成功する。
func TestAddRow_At1000thRow_Succeeds(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "上限")
	fillRows(t, table.ID, workspace.MaxRows-1)

	_, err := svc.AddRow(context.Background(), table.ID, workspace.NewRow{})

	if err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}

// 条件: 行が 1000 行ある表に、1001 行目を足す。
// 期待: ErrRowLimit が返る。
func TestAddRow_At1001stRow_ReturnsErrRowLimit(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "上限")
	fillRows(t, table.ID, workspace.MaxRows)

	_, err := svc.AddRow(context.Background(), table.ID, workspace.NewRow{})

	if !errors.Is(err, workspace.ErrRowLimit) {
		t.Errorf("err = %v, want ErrRowLimit", err)
	}
}

// deleteRowOutcome は DeleteRow の前後の表の行数と、返った行をまとめて比べるための値。
type deleteRowOutcome struct {
	RowCountBeforeDelete int
	RowCountAfterDelete  int
	DeletedRow           workspace.Row
}

// 条件: 行を足してから消す。
// 期待: 表の RowCount は 1 から 0 に戻り、消した行は消す前の内容で返る。
func TestDeleteRow_AfterInsert_RestoresRowCountAndReturnsRow(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "行数")
	added := mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0"})
	countBeforeDelete := mustGetTable(t, svc, table.ID).Table.RowCount

	deleted, err := svc.DeleteRow(context.Background(), table.ID, "r1")

	if err != nil {
		t.Fatalf("DeleteRow: %v", err)
	}
	got := deleteRowOutcome{countBeforeDelete, mustGetTable(t, svc, table.ID).Table.RowCount, deleted}
	want := deleteRowOutcome{RowCountBeforeDelete: 1, RowCountAfterDelete: 0, DeletedRow: added}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("outcome = %+v, want %+v", got, want)
	}
}

// deleteMissingRowOutcome は、存在しない行の DeleteRow の結果と、その後の表の rowCount をまとめて比べるための値。
type deleteMissingRowOutcome struct {
	NotFound bool
	RowCount int
}

// 条件: 行を 1 つ持つ表で、存在しない行 ID を指定して DeleteRow を呼ぶ。
// 期待: ErrNotFound が返り、表の rowCount は 1 のまま変わらない。
func TestDeleteRow_MissingRow_ReturnsErrNotFound(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "無い行")
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0"})

	_, err := store.DeleteRow(context.Background(), table.ID, "missing-row")

	got := deleteMissingRowOutcome{NotFound: errors.Is(err, workspace.ErrNotFound), RowCount: mustGetTable(t, svc, table.ID).Table.RowCount}
	want := deleteMissingRowOutcome{NotFound: true, RowCount: 1}
	if got != want {
		t.Errorf("outcome = %+v, want %+v", got, want)
	}
}

// 条件: セルを更新した後の行を消す。
// 期待: 返る行は、更新後のセル（version 2）を持つ。
func TestDeleteRow_AfterCellUpdate_ReturnsLatestRow(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "最新")
	nameID := table.Columns[0].ID
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.CellValue{nameID: json.RawMessage(`"りんご"`)}})
	if _, err := store.UpdateCell(context.Background(), table.ID, "r1", nameID, json.RawMessage(`"みかん"`), 1); err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}

	deleted, err := store.DeleteRow(context.Background(), table.ID, "r1")

	if err != nil {
		t.Fatalf("DeleteRow: %v", err)
	}
	want := workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{
		nameID: {Value: json.RawMessage(`"みかん"`), Version: 2},
	}}
	if !reflect.DeepEqual(deleted, want) {
		t.Errorf("deleted = %+v, want %+v", deleted, want)
	}
}

// 条件: ゴミ箱の表に、行を足す。
// 期待: ErrInTrash が返り、行は増えない（ttl の無い行を残さない）。
func TestInsertRow_TrashedTable_ReturnsErrInTrashAndAddsNoRow(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "ゴミ箱")
	if err := svc.TrashTable(context.Background(), editor, table.ID); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}
	row := workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{}}

	err := store.InsertRow(context.Background(), table.ID, row, workspace.MaxRows)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
	if rows := mustGetTable(t, svc, table.ID).Rows; len(rows) != 0 {
		t.Errorf("rows = %+v, want none", rows)
	}
}

// 条件: 存在しない表に、行を足す。
// 期待: ErrNotFound が返る。
func TestInsertRow_MissingTable_ReturnsErrNotFound(t *testing.T) {
	row := workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{}}

	err := store.InsertRow(context.Background(), workspace.TableID("missing-"+uuid.NewString()), row, workspace.MaxRows)

	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// 条件: 列を足して version 2 になった表の、メタ情報を GetTableMeta で読む。
// 期待: 列、RowCount、version まで持つメタ情報が返る（ListTableMetas の要約とは違う）。
func TestGetTableMeta_TableWithAddedColumn_ReturnsColumnsAndVersion(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "メタ")
	memo := workspace.Column{ID: workspace.ColumnID("memo-" + uuid.NewString()), Name: "メモ", Type: workspace.ColumnText}
	if _, err := svc.ChangeColumns(context.Background(), table.ID, workspace.ColumnChange{Kind: workspace.ColumnChangeKindAdd, Column: memo}); err != nil {
		t.Fatalf("ChangeColumns: %v", err)
	}

	got, err := store.GetTableMeta(context.Background(), table.ID)

	if err != nil {
		t.Fatalf("GetTableMeta: %v", err)
	}
	want := workspace.Table{ID: table.ID, Name: "メタ", Columns: []workspace.Column{table.Columns[0], memo}, RowCount: 0, Version: 2}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("meta = %+v, want %+v", got, want)
	}
}

// 条件: 存在しない表のメタ情報を読む。
// 期待: ErrNotFound が返る。
func TestGetTableMeta_MissingTable_ReturnsErrNotFound(t *testing.T) {
	_, err := store.GetTableMeta(context.Background(), workspace.TableID("missing-"+uuid.NewString()))

	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// 条件: ゴミ箱の表のメタ情報を読む。
// 期待: Trash を付けて返る。
func TestGetTableMeta_TrashedTable_ReturnsTrash(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "ゴミ箱のメタ")
	if err := store.SetTableTrash(context.Background(), table.ID, mustTrashMark()); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}

	got, err := store.GetTableMeta(context.Background(), table.ID)

	if err != nil {
		t.Fatalf("GetTableMeta: %v", err)
	}
	if want := mustTrashMark(); !reflect.DeepEqual(got.Trash, want) {
		t.Errorf("Trash = %+v, want %+v", got.Trash, want)
	}
}

// 条件: 表の名前を変える（Service が GetTableMeta で読んだ version を条件に書く）。
// 期待: 名前が変わり、version が 2、列はそのまま残る。
func TestRenameTable_ExistingTable_UpdatesNameKeepingColumns(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "旧名")

	_, err := svc.RenameTable(context.Background(), table.ID, "新名")

	if err != nil {
		t.Fatalf("RenameTable: %v", err)
	}
	got, err := store.GetTableMeta(context.Background(), table.ID)
	if err != nil {
		t.Fatalf("GetTableMeta: %v", err)
	}
	want := workspace.Table{ID: table.ID, Name: "新名", Columns: table.Columns, RowCount: 0, Version: 2}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("meta = %+v, want %+v", got, want)
	}
}

// 条件: 書き込むセルが空で、expected の version が (a) 一致する (b) 一致しない。
// 期待: (a) 行を変えずに返す (b) ErrConflict。
func TestUpdateRowIfUnchanged_NoCells_ChecksConditionOnly(t *testing.T) {
	tests := []struct {
		name          string
		versionDelta  int
		wantUnchanged bool
		wantErr       error
	}{
		{name: "version が一致すれば行をそのまま返す", versionDelta: 0, wantUnchanged: true},
		{name: "version が違えば ErrConflict", versionDelta: 1, wantErr: workspace.ErrConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newService()
			table := mustCreateTable(t, svc, "空の更新")
			nameID := table.Columns[0].ID
			added := mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.CellValue{nameID: json.RawMessage(`"りんご"`)}})
			expected := map[workspace.ColumnID]int{nameID: added.Cells[nameID].Version + tc.versionDelta}

			got, err := store.UpdateRowIfUnchanged(context.Background(), table.ID, "r1", nil, expected)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			wantRow := workspace.Row{}
			if tc.wantUnchanged {
				wantRow = added
			}
			if !reflect.DeepEqual(got, wantRow) {
				t.Errorf("row = %+v, want %+v", got, wantRow)
			}
		})
	}
}

func mustGetTable(t *testing.T, svc *workspace.Service, id workspace.TableID) workspace.TableSnapshot {
	t.Helper()
	snapshot, err := svc.GetTable(context.Background(), id)
	if err != nil {
		t.Fatalf("GetTable: %v", err)
	}
	return snapshot
}

// 条件: AI の提案に記録した行の別のセルが、提案の後に変更されてから、提案の内容を実行する。
// 期待: ErrConflict が返り、行は変更されない。
func TestUpdateRowIfUnchanged_OtherCellChangedAfterProposal_ReturnsConflict(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "提案")
	nameID := table.Columns[0].ID
	memoID := workspace.ColumnID("memo-" + uuid.NewString())
	if _, err := svc.ChangeColumns(context.Background(), table.ID, workspace.ColumnChange{
		Kind: workspace.ColumnChangeKindAdd, Column: workspace.Column{ID: memoID, Name: "メモ", Type: workspace.ColumnText},
	}); err != nil {
		t.Fatalf("ChangeColumns: %v", err)
	}
	proposed := mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.CellValue{
		nameID: json.RawMessage(`"りんご"`),
		memoID: json.RawMessage(`"赤い"`),
	}})
	expected := map[workspace.ColumnID]int{nameID: proposed.Cells[nameID].Version, memoID: proposed.Cells[memoID].Version}
	if _, err := svc.ChangeCells(context.Background(), table.ID, []workspace.CellChange{
		{RowID: "r1", ColumnID: memoID, Value: json.RawMessage(`"青い"`), BaseVersion: 1},
	}); err != nil {
		t.Fatalf("ChangeCells: %v", err)
	}
	update := map[workspace.ColumnID]workspace.CellValue{nameID: json.RawMessage(`"みかん"`)}

	_, err := svc.UpdateRowIfUnchanged(context.Background(), table.ID, "r1", update, expected)

	if !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("err = %v, want ErrConflict", err)
	}
	wantRow := workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{
		nameID: {Value: json.RawMessage(`"りんご"`), Version: 1},
		memoID: {Value: json.RawMessage(`"青い"`), Version: 2},
	}}
	if got := mustGetTable(t, svc, table.ID).Rows; !reflect.DeepEqual(got, []workspace.Row{wantRow}) {
		t.Errorf("rows = %+v, want %+v", got, []workspace.Row{wantRow})
	}
}

// 条件: 古い baseVersion でセルを更新する。
// 期待: 最新のセルを持つ *CellConflictError が返る。
func TestUpdateCell_StaleBaseVersion_ReturnsCellConflictWithLatest(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "セル")
	nameID := table.Columns[0].ID
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.CellValue{nameID: json.RawMessage(`"りんご"`)}})

	_, err := store.UpdateCell(context.Background(), table.ID, "r1", nameID, json.RawMessage(`"みかん"`), 0)

	var conflict *workspace.CellConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want *CellConflictError", err)
	}
	want := workspace.Cell{Value: json.RawMessage(`"りんご"`), Version: 1}
	if !reflect.DeepEqual(conflict.Latest, want) {
		t.Errorf("Latest = %+v, want %+v", conflict.Latest, want)
	}
}

// 条件: ページが埋め込んでいる表をゴミ箱に移し、その後戻す。
// 期待: 埋め込んでいたページが Placements に返る。
func TestTrashTable_ThenRestore_PlacementReturns(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "売上-"+uuid.NewString())
	page, err := svc.CreatePage(context.Background(), editor, workspace.NewPage{Title: "売上報告", Order: "a0"})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	body := json.RawMessage(`[{"id":"1","type":"tableView","props":{"tableId":"` + string(table.ID) + `"},"children":[]}]`)
	if _, err := svc.SavePage(context.Background(), editor, workspace.SavePageInput{ID: page.ID, Title: page.Title, Content: body, BaseVersion: page.Version}); err != nil {
		t.Fatalf("SavePage: %v", err)
	}
	if err := svc.TrashTable(context.Background(), editor, table.ID); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}
	if err := svc.RestoreTable(context.Background(), table.ID); err != nil {
		t.Fatalf("RestoreTable: %v", err)
	}

	got, err := svc.Placements(context.Background(), table.ID)

	if err != nil {
		t.Fatalf("Placements: %v", err)
	}
	want := []workspace.PageSummary{{ID: page.ID, Title: "売上報告", Order: "a0"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("placements = %+v, want %+v", got, want)
	}
}

// 条件: 行とビューを持つ表をゴミ箱に移し、続けて戻す。
// 期待: 移すとメタ情報・行・ビューに PurgeAt（epoch 秒）の ttl が付き、戻すとすべてから外れる。
func TestSetTableTrash_TrashThenRestore_SetsThenClearsTTLOnEveryItem(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "ttl")
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0"})
	viewID := mustGetTable(t, svc, table.ID).Views[0].ID
	if err := store.SetTableTrash(context.Background(), table.ID, mustTrashMark()); err != nil {
		t.Fatalf("SetTableTrash(trash): %v", err)
	}
	whileTrashed := ttlsOf(t, table.ID, "r1", viewID)

	err := store.SetTableTrash(context.Background(), table.ID, nil)

	if err != nil {
		t.Fatalf("SetTableTrash(restore): %v", err)
	}
	wantWhileTrashed := map[string]int64{"meta": purgeAt.Unix(), "row": purgeAt.Unix(), "view": purgeAt.Unix()}
	if !reflect.DeepEqual(whileTrashed, wantWhileTrashed) {
		t.Errorf("ttl while trashed = %v, want %v", whileTrashed, wantWhileTrashed)
	}
	wantRestored := map[string]int64{"meta": 0, "row": 0, "view": 0}
	if got := ttlsOf(t, table.ID, "r1", viewID); !reflect.DeepEqual(got, wantRestored) {
		t.Errorf("ttl after restore = %v, want %v", got, wantRestored)
	}
}

// 条件: 行の ttl が残っている表を GetTable で開く。表のメタ情報が (a) 戻した状態（ゴミ箱の印なし）か (b) ゴミ箱のまま。
// 期待: (a) は行とビューの ttl が外れる。(b) は ttl が残る。
func TestGetTable_RestoredTableWithLeftoverRowTTL_ClearsTTL(t *testing.T) {
	purge := purgeAt.Unix()
	tests := []struct {
		name       string
		stillTrash bool
		wantTTLs   map[string]int64
	}{
		{name: "戻した表は ttl が消える", stillTrash: false, wantTTLs: map[string]int64{"row": 0, "view": 0}},
		{name: "ゴミ箱の表は ttl が残る", stillTrash: true, wantTTLs: map[string]int64{"row": purge, "view": purge}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := newService()
			table := mustCreateTable(t, svc, "残った ttl")
			mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0"})
			viewID := mustGetTable(t, svc, table.ID).Views[0].ID
			if err := store.SetTableTrash(context.Background(), table.ID, mustTrashMark()); err != nil {
				t.Fatalf("SetTableTrash: %v", err)
			}
			if !tc.stillTrash {
				dropTrashMarkFromMeta(t, table.ID)
			}

			_, err := svc.GetTable(context.Background(), table.ID)

			if err != nil {
				t.Fatalf("GetTable: %v", err)
			}
			ttls := ttlsOf(t, table.ID, "r1", viewID)
			got := map[string]int64{"row": ttls["row"], "view": ttls["view"]}
			if !reflect.DeepEqual(got, tc.wantTTLs) {
				t.Errorf("ttl = %v, want %v", got, tc.wantTTLs)
			}
		})
	}
}

// dropTrashMarkFromMeta は「戻す操作が、行とビューの ttl を外す前に止まった」状態を、メタ情報だけ戻して作る。
func dropTrashMarkFromMeta(t *testing.T, id workspace.TableID) {
	t.Helper()
	_, err := client.UpdateItem(context.Background(), &dynamodb.UpdateItemInput{
		TableName: aws.String(tableName),
		Key: map[string]types.AttributeValue{
			"PK": &types.AttributeValueMemberS{Value: "TABLE#" + string(id)},
			"SK": &types.AttributeValueMemberS{Value: "META"},
		},
		UpdateExpression:         aws.String("REMOVE deletedAt, deletedBy, #ttl"),
		ExpressionAttributeNames: map[string]string{"#ttl": "ttl"},
	})
	if err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}
}

// 条件: ゴミ箱の表に、ビューを追加する。
// 期待: ErrInTrash が返る。
func TestPutView_TrashedTable_ReturnsErrInTrash(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "ビュー")
	if err := svc.TrashTable(context.Background(), editor, table.ID); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}

	err := store.PutView(context.Background(), table.ID, workspace.View{ID: "v2", Name: "追加", Layout: workspace.LayoutGrid, Order: "a9"})

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: ゴミ箱の表のメタ情報を、保存済みの version で更新する。
// 期待: ErrInTrash が返る。古い version なら、ゴミ箱の判定より先に ErrConflict が返る。
func TestPutTableMeta_TrashedTable_ReturnsErrInTrashOrConflictByVersion(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "メタ情報")
	if err := svc.TrashTable(context.Background(), editor, table.ID); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}
	tests := []struct {
		name            string
		expectedVersion int
		wantErr         error
	}{
		{name: "保存済みの version ならゴミ箱の判定になる", expectedVersion: table.Version, wantErr: workspace.ErrInTrash},
		{name: "古い version なら衝突になる", expectedVersion: table.Version + 1, wantErr: workspace.ErrConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := store.PutTableMeta(context.Background(), table, tc.expectedVersion)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

// 条件: ビューを持つ表に行を足してから、ListViews を呼ぶ。
// 期待: ビューだけが Order 順に返る。
func TestListViews_TableWithRows_ReturnsOnlyViews(t *testing.T) {
	svc := newService()
	table := mustCreateTable(t, svc, "一覧")
	mustAddRow(t, svc, table.ID, workspace.NewRow{ID: "r1", Order: "a0"})
	wantView := mustGetTable(t, svc, table.ID).Views[0]

	got, err := store.ListViews(context.Background(), table.ID)

	if err != nil {
		t.Fatalf("ListViews: %v", err)
	}
	if want := []workspace.View{wantView}; !reflect.DeepEqual(got, want) {
		t.Errorf("views = %+v, want %+v", got, want)
	}
}

// 条件: 存在しない表の ListViews を呼ぶ。
// 期待: ErrNotFound が返る。
func TestListViews_MissingTable_ReturnsErrNotFound(t *testing.T) {
	missing := workspace.TableID("missing-" + uuid.NewString())

	_, err := store.ListViews(context.Background(), missing)

	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}
