package workspace_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"discord-ai-assistant/internal/workspace"
)

// readableExpression は、プレースホルダを名前と値に置き換えた、読める形の式を返す。
// プレースホルダの番号に結びつけずに、式の全体を比べるための補助。
func readableExpression(e workspace.WriteExpression) string {
	return fmt.Sprintf("UPDATE %s CONDITION %s", resolvePlaceholders(e.Update, e), resolvePlaceholders(e.Condition, e))
}

func resolvePlaceholders(expr string, e workspace.WriteExpression) string {
	replacements := map[string]string{}
	for placeholder, name := range e.Names {
		replacements[placeholder] = name
	}
	for placeholder, v := range e.Values {
		replacements[placeholder] = renderValue(v)
	}
	placeholders := make([]string, 0, len(replacements))
	for p := range replacements {
		placeholders = append(placeholders, p)
	}
	// 長いプレースホルダから置き換える（#c1 が #c10 の一部に当たらないようにする）。
	sort.Slice(placeholders, func(i, j int) bool { return len(placeholders[i]) > len(placeholders[j]) })
	pairs := make([]string, 0, len(placeholders)*2)
	for _, p := range placeholders {
		pairs = append(pairs, p, replacements[p])
	}
	return strings.NewReplacer(pairs...).Replace(expr)
}

func renderValue(v types.AttributeValue) string {
	switch tv := v.(type) {
	case *types.AttributeValueMemberS:
		return fmt.Sprintf("%q", tv.Value)
	case *types.AttributeValueMemberN:
		return tv.Value
	case *types.AttributeValueMemberL:
		items := make([]string, 0, len(tv.Value))
		for _, item := range tv.Value {
			items = append(items, renderValue(item))
		}
		return "[" + strings.Join(items, ", ") + "]"
	case *types.AttributeValueMemberM:
		keys := make([]string, 0, len(tv.Value))
		for k := range tv.Value {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		fields := make([]string, 0, len(keys))
		for _, k := range keys {
			fields = append(fields, k+": "+renderValue(tv.Value[k]))
		}
		return "{" + strings.Join(fields, ", ") + "}"
	case *types.AttributeValueMemberBOOL:
		return fmt.Sprintf("%t", tv.Value)
	default:
		return fmt.Sprintf("%T", v)
	}
}

// 条件: 書き込むセルが col-a（記録あり）と col-c（記録なし）、記録したセルが col-a（version 1）と col-b（version 3）。
// 期待: 記録したセルは ver の一致、記録にない書き込み先 col-c は attribute_not_exists の AND になり、
// 書き込むセルの version は記録の version + 1（記録がなければ 1）になる。
func TestUpdateRowCondition_RecordedAndUnrecordedCells_BuildsAndCondition(t *testing.T) {
	cells := map[workspace.ColumnID]workspace.CellValue{
		"col-a": json.RawMessage(`10`),
		"col-c": json.RawMessage(`30`),
	}
	expected := map[workspace.ColumnID]int{"col-a": 1, "col-b": 3}

	got := readableExpression(workspace.BuildRowUpdate(cells, expected))

	want := `UPDATE SET cells.col-a = {v: "10", ver: 2}, cells.col-c = {v: "30", ver: 1} ` +
		`CONDITION attribute_exists(SK) AND cells.col-a.ver = 1 AND cells.col-b.ver = 3 AND attribute_not_exists(cells.col-c)`
	if got != want {
		t.Errorf("expression =\n%s\nwant\n%s", got, want)
	}
}

// 条件: 新しいセル（baseVersion 0）と、既にあるセル（baseVersion 2）を更新する。
// 期待: 新しいセルは行の存在と attribute_not_exists、既にあるセルは ver の一致が条件になる。
func TestCellUpdate_NewAndExistingCell_BuildsVersionCondition(t *testing.T) {
	tests := []struct {
		name        string
		baseVersion int
		want        string
	}{
		{
			name:        "新しいセルは存在しないことが条件",
			baseVersion: 0,
			want:        `UPDATE SET cells.col-a = {v: "10", ver: 1} CONDITION attribute_exists(SK) AND attribute_not_exists(cells.col-a)`,
		},
		{
			name:        "既にあるセルは ver の一致が条件",
			baseVersion: 2,
			want:        `UPDATE SET cells.col-a = {v: "10", ver: 3} CONDITION cells.col-a.ver = 2`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			value := json.RawMessage(`10`)

			got := readableExpression(workspace.BuildCellUpdate("col-a", value, tc.baseVersion))

			if got != tc.want {
				t.Errorf("expression =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// 条件: ページの本文を version 3 を元に保存する。
// 期待: title、content、embeddedTableIds、version だけを SET し（order と deletedAt は含まない）、
// 条件は version の一致とゴミ箱でないこと。
func TestPageContentUpdate_Expression_SetsOnlyContentFields(t *testing.T) {
	content := workspace.PageContent{Title: "議事録", Content: json.RawMessage(`[]`), EmbeddedTableIDs: []workspace.TableID{"t1"}}

	got := readableExpression(workspace.BuildPageContentUpdate(content, 3))

	want := `UPDATE SET title = "議事録", content = "[]", embeddedTableIds = ["t1"], version = version + 1 ` +
		`CONDITION version = 3 AND attribute_not_exists(deletedAt)`
	if got != want {
		t.Errorf("expression =\n%s\nwant\n%s", got, want)
	}
}

var (
	roundTripDeletedAt = time.Date(2026, 12, 16, 9, 30, 15, 123000000, time.UTC)
	roundTripMark      = &workspace.TrashMark{
		DeletedAt: roundTripDeletedAt,
		DeletedBy: workspace.Actor{UserID: "u1", Name: "田中"},
		PurgeAt:   time.Date(2027, 1, 15, 9, 30, 15, 0, time.UTC),
	}
)

// describe は、ポインタの中身（Trash など）まで読める形で値を表示する。%+v ではポインタのアドレスしか出ない。
func describe(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%+v", v)
	}
	return string(b)
}

// 条件: ゴミ箱にあるページを、項目に変えて読み戻す。
// 期待: 元のページと同じになる。
func TestPageItem_TrashedPage_RoundTripsUnchanged(t *testing.T) {
	page := workspace.Page{
		PageMeta: workspace.PageMeta{ID: "p1", Title: "議事録", Order: "a0", EmbeddedTableIDs: []workspace.TableID{"t1", "t2"}, Trash: roundTripMark},
		Content:  json.RawMessage(`[{"id":"1"}]`),
		Version:  4,
	}

	got, err := workspace.RoundTripPage(page)

	if err != nil {
		t.Fatalf("RoundTripPage: %v", err)
	}
	if !reflect.DeepEqual(got, page) {
		t.Errorf("page = %s, want %s", describe(got), describe(page))
	}
}

// 条件: 埋め込む表がないページを、項目に変えて読み戻す。
// 期待: EmbeddedTableIDs は nil でなく空のスライスで戻る。
func TestPageItem_NoEmbeddedTables_ReturnsEmptySlice(t *testing.T) {
	page := workspace.Page{
		PageMeta: workspace.PageMeta{ID: "p1", Title: "空", Order: "a0", EmbeddedTableIDs: []workspace.TableID{}},
		Content:  json.RawMessage(`[]`),
		Version:  1,
	}

	got, err := workspace.RoundTripPage(page)

	if err != nil {
		t.Fatalf("RoundTripPage: %v", err)
	}
	if !reflect.DeepEqual(got, page) {
		t.Errorf("page = %s, want %s", describe(got), describe(page))
	}
}

// 条件: 列と選択肢を持つ、ゴミ箱の表のメタ情報を、項目に変えて読み戻す。
// 期待: 元の表と同じになる。
func TestTableItem_TrashedTable_RoundTripsUnchanged(t *testing.T) {
	table := workspace.Table{
		ID:   "t1",
		Name: "売上",
		Columns: []workspace.Column{
			{ID: "c1", Name: "名前", Type: workspace.ColumnText},
			{ID: "c2", Name: "状態", Type: workspace.ColumnSelect, Options: []workspace.SelectOption{{Label: "完了", Color: "green"}}},
		},
		RowCount: 2,
		Version:  5,
		Trash:    roundTripMark,
	}

	got, err := workspace.RoundTripTable(table)

	if err != nil {
		t.Fatalf("RoundTripTable: %v", err)
	}
	if !reflect.DeepEqual(got, table) {
		t.Errorf("table = %s, want %s", describe(got), describe(table))
	}
}

// 条件: 値が文字列・配列・空（null）の 3 つのセルを持つ行を、項目に変えて読み戻す。
// 期待: 元の行と同じになる。
func TestRowItem_CellsOfEachValueKind_RoundTripsUnchanged(t *testing.T) {
	row := workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{
		"c1": {Value: json.RawMessage(`"りんご"`), Version: 1},
		"c2": {Value: json.RawMessage(`["赤","青"]`), Version: 2},
		"c3": {Value: json.RawMessage(`null`), Version: 3},
	}}

	got, err := workspace.RoundTripRow("t1", row)

	if err != nil {
		t.Fatalf("RoundTripRow: %v", err)
	}
	if !reflect.DeepEqual(got, row) {
		t.Errorf("row = %+v, want %+v", got, row)
	}
}

// 条件: セルを持たない行を、項目に変えて読み戻す。
// 期待: Cells は nil でなく空のマップで戻る。
func TestRowItem_NoCells_ReturnsEmptyMap(t *testing.T) {
	row := workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{}}

	got, err := workspace.RoundTripRow("t1", row)

	if err != nil {
		t.Fatalf("RoundTripRow: %v", err)
	}
	if !reflect.DeepEqual(got, row) {
		t.Errorf("row = %+v, want %+v", got, row)
	}
}

// 条件: フィルタ・並べ替え・表示する列を持つビューを、項目に変えて読み戻す。
// 期待: 元のビューと同じになる。
func TestViewItem_ViewWithFiltersAndSorts_RoundTripsUnchanged(t *testing.T) {
	view := workspace.View{
		ID:               "v1",
		Name:             "未完了",
		Layout:           workspace.LayoutCalendar,
		Filters:          []workspace.Filter{{ColumnID: "c2", Op: workspace.FilterOpEquals, Value: "未完了"}},
		Sorts:            []workspace.Sort{{ColumnID: "c1", Descending: true}},
		VisibleColumnIDs: []workspace.ColumnID{"c1", "c2"},
		DateColumnID:     "c3",
		Order:            "a0",
	}

	got, err := workspace.RoundTripView("t1", view)

	if err != nil {
		t.Fatalf("RoundTripView: %v", err)
	}
	if !reflect.DeepEqual(got, view) {
		t.Errorf("view = %+v, want %+v", got, view)
	}
}

// 条件: 書き込むセルが無く、記録したセルが col-a（version 1）だけ。
// 期待: Update は空（SET だけの式を作らない）で、条件は行の存在と col-a の ver の一致になる。
func TestRowCondition_NoCellsToWrite_BuildsConditionOnlyExpression(t *testing.T) {
	expected := map[workspace.ColumnID]int{"col-a": 1}

	got := readableExpression(workspace.BuildRowCondition(expected))

	want := `UPDATE  CONDITION attribute_exists(SK) AND cells.col-a.ver = 1`
	if got != want {
		t.Errorf("expression =\n%s\nwant\n%s", got, want)
	}
}

// 条件: 書き込むセルも記録したセルも無い。
// 期待: 式に使わない #cells を Names に入れない（DynamoDB は使わないプレースホルダを拒む）。
func TestRowCondition_NoColumnsAtAll_NamesOnlyReferencedPlaceholders(t *testing.T) {
	got := workspace.BuildRowCondition(nil).Names

	want := map[string]string{"#SK": "SK"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("names = %v, want %v", got, want)
	}
}

// 条件: 読んだ行が、col-a（version 1）と col-b（version 3）の 2 セルを持つ場合と、セルを持たない場合。
// 期待: 行の存在、セルの数、各セルの ver の一致が条件になる（読んだ後の別の人の更新で Delete が失敗するように）。
func TestRowDeleteGuard_RowRead_BuildsCellCountAndVersionCondition(t *testing.T) {
	tests := []struct {
		name  string
		cells map[workspace.ColumnID]workspace.Cell
		want  string
	}{
		{
			name: "2 セルの行",
			cells: map[workspace.ColumnID]workspace.Cell{
				"col-b": {Value: json.RawMessage(`"x"`), Version: 3},
				"col-a": {Value: json.RawMessage(`"y"`), Version: 1},
			},
			want: `UPDATE  CONDITION attribute_exists(SK) AND size(cells) = 2 AND cells.col-a.ver = 1 AND cells.col-b.ver = 3`,
		},
		{
			name:  "セルを持たない行",
			cells: map[workspace.ColumnID]workspace.Cell{},
			want:  `UPDATE  CONDITION attribute_exists(SK) AND size(cells) = 0`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			row := workspace.Row{ID: "r1", Order: "a0", Cells: tc.cells}

			got := readableExpression(workspace.BuildRowDeleteGuard(row))

			if got != tc.want {
				t.Errorf("expression =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// 条件: 行数の上限 1000 で、メタ情報の rowCount を加算する。
// 期待: rowCount を 1 増やし、条件はゴミ箱でないことと rowCount < 1000。
func TestRowInsertCounter_Limit1000_BuildsTrashAndLimitCondition(t *testing.T) {
	got := readableExpression(workspace.BuildRowInsertCounter(1000))

	want := `UPDATE SET rowCount = rowCount + 1 CONDITION attribute_not_exists(deletedAt) AND rowCount < 1000`
	if got != want {
		t.Errorf("expression =\n%s\nwant\n%s", got, want)
	}
}

// 条件: PurgeAt が 2027-01-15T09:30:15Z（epoch 秒 1800005415）の印で、表をゴミ箱に入れる。
// 期待: deletedAt、deletedBy、ttl を SET する。ttl は PurgeAt の epoch 秒（ミリ秒でも文字列でもない）。
func TestTrashSet_Mark_SetsTTLAsPurgeAtEpochSeconds(t *testing.T) {
	got := readableExpression(workspace.BuildTrashSet(*roundTripMark))

	want := `UPDATE SET deletedAt = "2026-12-16T09:30:15.123Z", deletedBy = {name: "田中", userId: "u1"}, ttl = 1800005415 ` +
		`CONDITION attribute_exists(PK)`
	if got != want {
		t.Errorf("expression =\n%s\nwant\n%s", got, want)
	}
}

var (
	activePage  = workspace.Page{PageMeta: workspace.PageMeta{ID: "p1", Title: "t", Order: "a0", EmbeddedTableIDs: []workspace.TableID{}}, Content: json.RawMessage(`[]`), Version: 3}
	trashedPage = workspace.Page{PageMeta: workspace.PageMeta{ID: "p1", Title: "t", Order: "a0", EmbeddedTableIDs: []workspace.TableID{}, Trash: roundTripMark}, Content: json.RawMessage(`[]`), Version: 3}
)

// 条件: ページの更新の条件が失敗した。失敗時の項目が (a) 無い (b) version が違う (c) ゴミ箱 (d) version が違ううえにゴミ箱。
// 期待: (a) ErrNotFound (b) ErrConflict (c) ErrInTrash (d) version の不一致が先で ErrConflict。
func TestPageUpdateFailure_ByFailedItem_ReturnsReason(t *testing.T) {
	tests := []struct {
		name            string
		old             *workspace.Page
		expectedVersion int
		want            error
	}{
		{name: "項目が無い", old: nil, expectedVersion: 3, want: workspace.ErrNotFound},
		{name: "version が違う", old: &activePage, expectedVersion: 2, want: workspace.ErrConflict},
		{name: "ゴミ箱", old: &trashedPage, expectedVersion: 3, want: workspace.ErrInTrash},
		{name: "version が違い、かつゴミ箱", old: &trashedPage, expectedVersion: 2, want: workspace.ErrConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := workspace.PageUpdateFailure(tc.old, tc.expectedVersion)

			if !errors.Is(got, tc.want) {
				t.Errorf("err = %v, want %v", got, tc.want)
			}
		})
	}
}

// 条件: version が違うページの更新の条件が失敗した。
// 期待: 失敗時の項目のページを Latest に持つ *ConflictError が返る。
func TestPageUpdateFailure_VersionMismatch_ReturnsConflictErrorWithLatestPage(t *testing.T) {
	got := workspace.PageUpdateFailure(&activePage, 2)

	var conflict *workspace.ConflictError
	if !errors.As(got, &conflict) {
		t.Fatalf("err = %v, want *ConflictError", got)
	}
	if !reflect.DeepEqual(conflict.Latest, activePage) {
		t.Errorf("Latest = %s, want %s", describe(conflict.Latest), describe(activePage))
	}
}

var (
	activeTable  = workspace.Table{ID: "t1", Name: "売上", Columns: []workspace.Column{}, RowCount: 0, Version: 3}
	trashedTable = workspace.Table{ID: "t1", Name: "売上", Columns: []workspace.Column{}, RowCount: 0, Version: 3, Trash: roundTripMark}
)

// 条件: 表のメタ情報の更新の条件が失敗した。失敗時の項目が (a) 無い (b) version が違う (c) ゴミ箱 (d) version が違ううえにゴミ箱。
// 期待: (a) ErrConflict (b) ErrConflict (c) ErrInTrash (d) version の不一致が先で ErrConflict。
func TestTableMetaUpdateFailure_ByFailedItem_ReturnsReason(t *testing.T) {
	tests := []struct {
		name            string
		old             *workspace.Table
		expectedVersion int
		want            error
	}{
		{name: "項目が無い", old: nil, expectedVersion: 3, want: workspace.ErrConflict},
		{name: "version が違う", old: &activeTable, expectedVersion: 2, want: workspace.ErrConflict},
		{name: "ゴミ箱", old: &trashedTable, expectedVersion: 3, want: workspace.ErrInTrash},
		{name: "version が違い、かつゴミ箱", old: &trashedTable, expectedVersion: 2, want: workspace.ErrConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := workspace.TableMetaUpdateFailure(tc.old, tc.expectedVersion)

			if !errors.Is(got, tc.want) {
				t.Errorf("err = %v, want %v", got, tc.want)
			}
		})
	}
}

const (
	reasonNone            = "None"
	reasonConditionFailed = "ConditionalCheckFailed"
)

func cancelReason(code string, old map[string]types.AttributeValue) types.CancellationReason {
	return types.CancellationReason{Code: aws.String(code), Item: old}
}

// canceledWith は、[0] 行の操作、[1] メタ情報の操作の順の理由を持つ取り消しを作る。
func canceledWith(rowReason, metaReason types.CancellationReason) error {
	return &types.TransactionCanceledException{CancellationReasons: []types.CancellationReason{rowReason, metaReason}}
}

// 条件: InsertRow のトランザクションが取り消された。メタ情報と行の失敗の組み合わせを変える。
// 期待: メタ情報が無ければ ErrNotFound、ゴミ箱なら ErrInTrash、上限なら ErrRowLimit、行が既にあれば ErrConflict の順で決まる。
func TestInsertRowFailure_ByCancellationReasons_ReturnsReasonInPriorityOrder(t *testing.T) {
	const rowLimit = 1000
	atLimit := workspace.Table{ID: "t1", Name: "売上", Columns: []workspace.Column{}, RowCount: rowLimit, Version: 3}
	trashedAtLimit := atLimit
	trashedAtLimit.Trash = roundTripMark
	tests := []struct {
		name string
		err  error
		want error
	}{
		{
			name: "メタ情報が無い",
			err:  canceledWith(cancelReason(reasonNone, nil), cancelReason(reasonConditionFailed, nil)),
			want: workspace.ErrNotFound,
		},
		{
			name: "ゴミ箱の表",
			err:  canceledWith(cancelReason(reasonNone, nil), cancelReason(reasonConditionFailed, workspace.TableCancelReasonItem(t, trashedTable))),
			want: workspace.ErrInTrash,
		},
		{
			name: "ゴミ箱の表で、行も既にある",
			err:  canceledWith(cancelReason(reasonConditionFailed, nil), cancelReason(reasonConditionFailed, workspace.TableCancelReasonItem(t, trashedTable))),
			want: workspace.ErrInTrash,
		},
		{
			name: "ゴミ箱で、上限にも達している",
			err:  canceledWith(cancelReason(reasonNone, nil), cancelReason(reasonConditionFailed, workspace.TableCancelReasonItem(t, trashedAtLimit))),
			want: workspace.ErrInTrash,
		},
		{
			name: "上限に達している",
			err:  canceledWith(cancelReason(reasonNone, nil), cancelReason(reasonConditionFailed, workspace.TableCancelReasonItem(t, atLimit))),
			want: workspace.ErrRowLimit,
		},
		{
			name: "上限に達していて、行も既にある",
			err:  canceledWith(cancelReason(reasonConditionFailed, nil), cancelReason(reasonConditionFailed, workspace.TableCancelReasonItem(t, atLimit))),
			want: workspace.ErrRowLimit,
		},
		{
			name: "行が既にある",
			err:  canceledWith(cancelReason(reasonConditionFailed, nil), cancelReason(reasonNone, nil)),
			want: workspace.ErrConflict,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := workspace.InsertRowFailure(tc.err, rowLimit)

			if !errors.Is(got, tc.want) {
				t.Errorf("err = %v, want %v", got, tc.want)
			}
		})
	}
}

// 条件: DeleteRow のトランザクションが取り消された。行の条件が (a) 項目なしで失敗 (b) 項目ありで失敗（読んだ後に行が変わった）。
// 期待: (a) やり直さず ErrNotFound (b) やり直す（retry）。
func TestDeleteRowFailure_ByRowReason_DecidesRetry(t *testing.T) {
	changedRow := workspace.RowToItem("t1", workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{}})
	tests := []struct {
		name      string
		err       error
		wantRetry bool
		wantErr   error
	}{
		{
			name:    "行が無い",
			err:     canceledWith(cancelReason(reasonConditionFailed, nil), cancelReason(reasonNone, nil)),
			wantErr: workspace.ErrNotFound,
		},
		{
			name:      "読んだ後に行が変わった",
			err:       canceledWith(cancelReason(reasonConditionFailed, changedRow), cancelReason(reasonNone, nil)),
			wantRetry: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			retry, err := workspace.DeleteRowFailure(tc.err)

			if retry != tc.wantRetry || !errors.Is(err, tc.wantErr) {
				t.Errorf("retry = %v, err = %v; want retry = %v, err = %v", retry, err, tc.wantRetry, tc.wantErr)
			}
		})
	}
}

// 条件: DeleteRow が、取り消しではない通信などの失敗で終わった。
// 期待: やり直さず、元のエラーを包んで返す。
func TestDeleteRowFailure_NonCancellationError_ReturnsWrappedErrorWithoutRetry(t *testing.T) {
	cause := errors.New("connection reset")

	retry, err := workspace.DeleteRowFailure(cause)

	if retry || !errors.Is(err, cause) {
		t.Errorf("retry = %v, err = %v; want retry = false, err wrapping %v", retry, err, cause)
	}
}

// retryOutcome は retryDeleteRow の結果と、read と remove の呼び出し回数をまとめて比べるための値。
type retryOutcome struct {
	Row     workspace.Row
	Err     error
	Reads   int
	Removes int
}

// rowChangedAfterRead は「読んだ後に行が変わった」ために行の Delete が失敗した取り消し。
func rowChangedAfterRead() error {
	changed := workspace.RowToItem("t1", workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{}})
	return canceledWith(cancelReason(reasonConditionFailed, changed), cancelReason(reasonNone, nil))
}

// rowWithVersion は、col-a のセルの version だけが違う行。何回目の read の行かを見分けるために使う。
func rowWithVersion(version int) workspace.Row {
	return workspace.Row{ID: "r1", Order: "a0", Cells: map[workspace.ColumnID]workspace.Cell{"col-a": {Value: json.RawMessage(`"x"`), Version: version}}}
}

// 条件: remove が毎回「読んだ後に行が変わった」で失敗する（試行は 3 回まで）。
// 期待: 3 回読んで 3 回消そうとし、ErrConflict を返す。
func TestRetryDeleteRow_RemoveAlwaysFailsOnChange_ReturnsErrConflictAfterAllAttempts(t *testing.T) {
	const attempts = 3
	var outcome retryOutcome
	read := func() (workspace.Row, error) { outcome.Reads++; return rowWithVersion(outcome.Reads), nil }
	remove := func(workspace.Row) error { outcome.Removes++; return rowChangedAfterRead() }

	row, err := workspace.RetryDeleteRow(attempts, read, remove)

	outcome.Row, outcome.Err = row, err
	want := retryOutcome{Row: workspace.Row{}, Err: workspace.ErrConflict, Reads: 3, Removes: 3}
	if !reflect.DeepEqual(outcome, want) {
		t.Errorf("outcome = %s, want %s", describe(outcome), describe(want))
	}
}

// 条件: 1 回目の remove が「読んだ後に行が変わった」で失敗し、2 回目が成功する。
// 期待: 2 回目の read で読んだ行（version 2）を返し、読むのも消すのも 2 回。
func TestRetryDeleteRow_RemoveFailsOnceThenSucceeds_ReturnsRowOfSecondRead(t *testing.T) {
	const attempts = 3
	var outcome retryOutcome
	read := func() (workspace.Row, error) { outcome.Reads++; return rowWithVersion(outcome.Reads), nil }
	remove := func(workspace.Row) error {
		outcome.Removes++
		if outcome.Removes == 1 {
			return rowChangedAfterRead()
		}
		return nil
	}

	row, err := workspace.RetryDeleteRow(attempts, read, remove)

	outcome.Row, outcome.Err = row, err
	want := retryOutcome{Row: rowWithVersion(2), Err: nil, Reads: 2, Removes: 2}
	if !reflect.DeepEqual(outcome, want) {
		t.Errorf("outcome = %s, want %s", describe(outcome), describe(want))
	}
}

// 条件: read が ErrNotFound を返す（行が無い）。
// 期待: 消そうとせず、ErrNotFound を返す。
func TestRetryDeleteRow_ReadReturnsNotFound_ReturnsErrNotFoundWithoutRemoving(t *testing.T) {
	const attempts = 3
	var outcome retryOutcome
	read := func() (workspace.Row, error) { outcome.Reads++; return workspace.Row{}, workspace.ErrNotFound }
	remove := func(workspace.Row) error { outcome.Removes++; return nil }

	row, err := workspace.RetryDeleteRow(attempts, read, remove)

	outcome.Row, outcome.Err = row, err
	want := retryOutcome{Row: workspace.Row{}, Err: workspace.ErrNotFound, Reads: 1, Removes: 0}
	if !reflect.DeepEqual(outcome, want) {
		t.Errorf("outcome = %s, want %s", describe(outcome), describe(want))
	}
}

// 条件: remove が、条件の失敗ではないエラー（throttled）を返す。
// 期待: やり直さず、そのエラーを包んで返す（errors.Is で一致する）。読むのも消すのも 1 回。
func TestRetryDeleteRow_RemoveReturnsNonConditionError_ReturnsItWithoutRetry(t *testing.T) {
	const attempts = 3
	throttled := errors.New("throttled")
	var outcome retryOutcome
	read := func() (workspace.Row, error) { outcome.Reads++; return rowWithVersion(outcome.Reads), nil }
	remove := func(workspace.Row) error { outcome.Removes++; return throttled }

	row, err := workspace.RetryDeleteRow(attempts, read, remove)

	if !errors.Is(err, throttled) {
		t.Errorf("err = %v, want it to wrap %v", err, throttled)
	}
	outcome.Row = row
	want := retryOutcome{Row: workspace.Row{}, Err: nil, Reads: 1, Removes: 1}
	if !reflect.DeepEqual(outcome, want) {
		t.Errorf("outcome = %s, want %s", describe(outcome), describe(want))
	}
}

// 条件: 更新の条件が失敗したが、失敗時の項目は version が一致し、ゴミ箱でもない。
// 期待: ConflictError ではなく、想定外を示すエラーが返る。
func TestPageUpdateFailure_VersionMatchesAndNotInTrash_ReturnsUnexpectedError(t *testing.T) {
	got := workspace.PageUpdateFailure(&activePage, 3)

	const want = "page p1 update condition failed although version matches and page is not in trash"
	var conflict *workspace.ConflictError
	if got == nil || got.Error() != want || errors.As(got, &conflict) {
		t.Errorf("err = %v, want %q", got, want)
	}
}

// 条件: 選択肢つきの列を持つ表のメタ情報を、項目に変える。
// 期待: columns の属性名は小文字キャメルで保存される（Go のフィールド名ではない）。
func TestTableItem_ColumnWithOptions_StoresLowerCamelAttributeNames(t *testing.T) {
	table := workspace.Table{
		ID:      "t1",
		Name:    "売上",
		Columns: []workspace.Column{{ID: "c2", Name: "状態", Type: workspace.ColumnSelect, Options: []workspace.SelectOption{{Label: "完了", Color: "green"}}}},
	}

	got := workspace.TableCancelReasonItem(t, table)

	const want = `[{id: "c2", name: "状態", options: [{color: "green", label: "完了"}], type: "select"}]`
	if rendered := renderValue(got["columns"]); rendered != want {
		t.Errorf("columns = %s, want %s", rendered, want)
	}
}

// 条件: フィルタと並べ替えを持つビューを、項目に変える。
// 期待: filters と sorts の属性名は小文字キャメルで保存される。
func TestViewItem_FiltersAndSorts_StoresLowerCamelAttributeNames(t *testing.T) {
	view := workspace.View{
		ID:      "v1",
		Filters: []workspace.Filter{{ColumnID: "c2", Op: workspace.FilterOpEquals, Value: "未完了"}},
		Sorts:   []workspace.Sort{{ColumnID: "c1", Descending: true}},
	}

	got := workspace.ViewItem(t, "t1", view)

	const want = `filters=[{columnId: "c2", op: "equals", value: "未完了"}] sorts=[{columnId: "c1", descending: true}]`
	rendered := fmt.Sprintf("filters=%s sorts=%s", renderValue(got["filters"]), renderValue(got["sorts"]))
	if rendered != want {
		t.Errorf("got %s, want %s", rendered, want)
	}
}
