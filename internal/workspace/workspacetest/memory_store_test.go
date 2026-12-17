package workspacetest_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/workspacetest"
)

// 条件: Order が逆順になるよう 2 つのビューを書いた表からビューを読む。
// 期待: ビューが Order 順に返る。
func TestMemoryStore_ListViews_ReturnsViewsInOrder(t *testing.T) {
	store := workspacetest.NewMemoryStore()
	ctx := context.Background()
	const tableID = workspace.TableID("t-1")
	if err := store.PutTableMeta(ctx, workspace.Table{ID: tableID, Name: "表"}, 0); err != nil {
		t.Fatalf("PutTableMeta: %v", err)
	}
	later := workspace.View{ID: "v-later", Name: "後", Layout: workspace.LayoutGrid, Order: "a1"}
	earlier := workspace.View{ID: "v-earlier", Name: "先", Layout: workspace.LayoutGrid, Order: "a0"}
	for _, v := range []workspace.View{later, earlier} {
		if err := store.PutView(ctx, tableID, v); err != nil {
			t.Fatalf("PutView: %v", err)
		}
	}

	got, err := store.ListViews(ctx, tableID)

	if err != nil {
		t.Fatalf("ListViews: %v", err)
	}
	want := []workspace.View{earlier, later}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("views = %+v, want %+v", got, want)
	}
}

const rowTableID = workspace.TableID("t-1")

var memoryTrashMark = &workspace.TrashMark{
	DeletedAt: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC),
	DeletedBy: workspace.Actor{UserID: "u1", Name: "編集者"},
	PurgeAt:   time.Date(2027, 1, 15, 9, 0, 0, 0, time.UTC),
}

// newStoreWithRow は列 c1 を持つ表 t-1 と、c1 に version 1 のセルを持つ行 r1 を入れた Store を返す。
func newStoreWithRow(t *testing.T) *workspacetest.MemoryStore {
	t.Helper()
	store := workspacetest.NewMemoryStore()
	ctx := context.Background()
	table := workspace.Table{ID: rowTableID, Name: "表", Columns: []workspace.Column{{ID: "c1", Name: "名前", Type: workspace.ColumnText}}}
	if err := store.PutTableMeta(ctx, table, 0); err != nil {
		t.Fatalf("PutTableMeta: %v", err)
	}
	if err := store.InsertRow(ctx, rowTableID, workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{}}, 10); err != nil {
		t.Fatalf("InsertRow: %v", err)
	}
	if _, err := store.UpdateCell(ctx, rowTableID, "r1", "c1", json.RawMessage(`"りんご"`), 0); err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}
	return store
}

// 条件: 列と version を持つ、ゴミ箱の表がある。
// 期待: ListTableMetas は ID、Name、Trash だけの要約を返し（DynamoStore と同じ）、GetTableMeta は列と version まで返す。
func TestMemoryStore_ListTableMetasAndGetTableMeta_SummaryVersusFullMeta(t *testing.T) {
	store := newStoreWithRow(t)
	if err := store.SetTableTrash(context.Background(), rowTableID, memoryTrashMark); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}

	list, listErr := store.ListTableMetas(context.Background())
	full, getErr := store.GetTableMeta(context.Background(), rowTableID)

	if listErr != nil || getErr != nil {
		t.Fatalf("ListTableMetas: %v, GetTableMeta: %v", listErr, getErr)
	}
	wantList := []workspace.Table{{ID: rowTableID, Name: "表", Trash: memoryTrashMark}}
	if !reflect.DeepEqual(list, wantList) {
		t.Errorf("ListTableMetas = %+v, want %+v", list, wantList)
	}
	wantFull := workspace.Table{
		ID: rowTableID, Name: "表", Version: 1, RowCount: 1, Trash: memoryTrashMark,
		Columns: []workspace.Column{{ID: "c1", Name: "名前", Type: workspace.ColumnText}},
	}
	if !reflect.DeepEqual(full, wantFull) {
		t.Errorf("GetTableMeta = %+v, want %+v", full, wantFull)
	}
}

// 条件: 存在しない表のメタ情報を読む。
// 期待: ErrNotFound が返る。
func TestMemoryStore_GetTableMeta_MissingTable_ReturnsErrNotFound(t *testing.T) {
	store := workspacetest.NewMemoryStore()

	_, err := store.GetTableMeta(context.Background(), "missing")

	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// 条件: ゴミ箱の表に行を足す。
// 期待: ErrInTrash が返り、行は増えない。
func TestMemoryStore_InsertRow_TrashedTable_ReturnsErrInTrash(t *testing.T) {
	store := newStoreWithRow(t)
	if err := store.SetTableTrash(context.Background(), rowTableID, memoryTrashMark); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}

	err := store.InsertRow(context.Background(), rowTableID, workspace.Row{ID: "r2", Order: "a1", Cells: map[workspace.ColumnID]workspace.Cell{}}, 10)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: 書き込むセルが空で、expected の version が (a) 一致する (b) 一致しない。
// 期待: (a) 行を変えずに返す (b) ErrConflict（DynamoStore も同じ振る舞い）。
func TestMemoryStore_UpdateRowIfUnchanged_NoCells_ChecksConditionOnly(t *testing.T) {
	tests := []struct {
		name     string
		expected map[workspace.ColumnID]int
		wantRow  workspace.Row
		wantErr  error
	}{
		{
			name:     "version が一致すれば行をそのまま返す",
			expected: map[workspace.ColumnID]int{"c1": 1},
			wantRow:  workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{"c1": {Value: json.RawMessage(`"りんご"`), Version: 1}}},
		},
		{
			name:     "version が違えば ErrConflict",
			expected: map[workspace.ColumnID]int{"c1": 2},
			wantErr:  workspace.ErrConflict,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := newStoreWithRow(t)

			got, err := store.UpdateRowIfUnchanged(context.Background(), rowTableID, "r1", nil, tc.expected)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(got, tc.wantRow) {
				t.Errorf("row = %+v, want %+v", got, tc.wantRow)
			}
		})
	}
}

// 条件: Order が同じ 2 つのビューを、ID の降順に書いた表からビューを読む。
// 期待: ビューが ID の昇順に返る（DynamoStore と同じ (Order, ID) 順）。
func TestMemoryStore_ListViews_SameOrder_ReturnsViewsInIDOrder(t *testing.T) {
	store := workspacetest.NewMemoryStore()
	ctx := context.Background()
	const tableID = workspace.TableID("t-1")
	if err := store.PutTableMeta(ctx, workspace.Table{ID: tableID, Name: "表"}, 0); err != nil {
		t.Fatalf("PutTableMeta: %v", err)
	}
	second := workspace.View{ID: "v-b", Name: "b", Layout: workspace.LayoutGrid, Order: "a0"}
	first := workspace.View{ID: "v-a", Name: "a", Layout: workspace.LayoutGrid, Order: "a0"}
	for _, v := range []workspace.View{second, first} {
		if err := store.PutView(ctx, tableID, v); err != nil {
			t.Fatalf("PutView: %v", err)
		}
	}

	got, err := store.ListViews(ctx, tableID)

	if err != nil {
		t.Fatalf("ListViews: %v", err)
	}
	want := []workspace.View{first, second}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("views = %+v, want %+v", got, want)
	}
}
