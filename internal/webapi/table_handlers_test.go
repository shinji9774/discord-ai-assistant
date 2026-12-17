package webapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/workspace"
)

const (
	pathTables = "/api/tables"

	subPathColumns    = "/columns"
	subPathColumnsOrd = "/columns/order"
	subPathRows       = "/rows"
	subPathCells      = "/cells"
	subPathViews      = "/views"
	subPathPlacements = "/placements"

	tableName        = "売上"
	renamedTableName = "売上（確定）"
	defaultColumn    = "名前"
	defaultViewName  = "すべて"
	columnTypeText   = "text"
	columnTypeDate   = "date"
	columnTypeSelect = "select"
	layoutGrid       = "grid"
	layoutCalendar   = "calendar"
	noteColumnName   = "備考"
	dueColumnName    = "期日"
	stageColumnName  = "段階"
	renamedColumn    = "メモ"
	newViewName      = "月別"
	viewIDInBody     = "id-from-client"

	cellStatusOK       = "ok"
	cellStatusConflict = "conflict"
	cellStatusInvalid  = "invalid"

	// 選択肢を最初に足したときに割り当たる色。
	firstOptionColor = "gray"
	optionLabel      = "進行中"

	// メタ情報を 1 回変更した後の表の version（作成時は 1）。
	versionAfterOneMetaChange = 2
	// 他の人が先に書いたことを表す、実在しない古い version。
	staleCellVersion = 99

	messageRowLimitText      = "行数の上限に達しています。"
	unknownColumnType        = "unknown"
	missingRowIDText         = "row-missing"
	messageMissingRow        = "この行は削除されています"
	messageInvalidColumnType = "列の種類が正しくありません"
	messageInvalidDate       = "日付は YYYY-MM-DD か YYYY/M/D の形式で入力してください"
	invalidDateInput         = "あした"
	pageTitleWithTable       = "売上報告"
	embeddedTableContentF    = `[{"id":"1","type":"tableView","props":{"tableId":%q},"children":[]}]`
)

func tablePath(id string, sub ...string) string { return pathTables + "/" + id + strings.Join(sub, "") }

// assertJSONResponse は、応答の本文を 1 回だけ読み、ステータスと本文を want（JSON にしたもの）と比べる。
func assertJSONResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, want any) {
	t.Helper()
	got := strings.TrimSpace(rec.Body.String())
	wantBody := mustJSON(t, want)
	if rec.Code != wantStatus || got != wantBody {
		t.Fatalf("want %d %s, got %d %s", wantStatus, wantBody, rec.Code, got)
	}
}

// assertNoContent は、204 で本文が空であることを確かめる。
func assertNoContent(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	got := strings.TrimSpace(rec.Body.String())
	if rec.Code != http.StatusNoContent || got != "" {
		t.Fatalf("want 204 empty, got %d %s", rec.Code, got)
	}
}

// mustStatus は Arrange 用の呼び出しが期待のステータスで終わったことを確かめ、本文を型に読む。
func mustStatus[T any](t *testing.T, rec *httptest.ResponseRecorder, want int, what string) T {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("%s: %d %s", what, rec.Code, rec.Body.String())
	}
	return decodeJSON[T](t, rec)
}

// createTable は Arrange 用に、API で表を作って返す。
func (s *testServer) createTable(t *testing.T, c *http.Cookie, name string) webapi.TableDTO {
	t.Helper()
	rec := s.Do(http.MethodPost, pathTables, asStaff(c), withBody(fmt.Sprintf(`{"name":%q}`, name)))
	return mustStatus[webapi.TableDTO](t, rec, http.StatusCreated, "表の作成")
}

// addColumn は Arrange 用に、API で列を足し、更新後の表を返す。
func (s *testServer) addColumn(t *testing.T, c *http.Cookie, tableID, name, typ string) webapi.TableDTO {
	t.Helper()
	rec := s.Do(http.MethodPost, tablePath(tableID, subPathColumns), asStaff(c), withBody(fmt.Sprintf(`{"name":%q,"type":%q}`, name, typ)))
	return mustStatus[webapi.TableDTO](t, rec, http.StatusOK, "列の追加")
}

// addRow は Arrange 用に、API で行を足して返す。
func (s *testServer) addRow(t *testing.T, c *http.Cookie, tableID, body string) webapi.RowDTO {
	t.Helper()
	rec := s.Do(http.MethodPost, tablePath(tableID, subPathRows), asStaff(c), withBody(body))
	return mustStatus[webapi.RowDTO](t, rec, http.StatusCreated, "行の追加")
}

// snapshot は Arrange・Assert 用に、API で表の中身を読む。
func (s *testServer) snapshot(t *testing.T, c *http.Cookie, tableID string) webapi.TableSnapshotDTO {
	t.Helper()
	rec := s.Do(http.MethodGet, tablePath(tableID), withCookie(c))
	return mustStatus[webapi.TableSnapshotDTO](t, rec, http.StatusOK, "表の取得")
}

func patchCellsBody(changes ...string) string {
	return `{"changes":[` + strings.Join(changes, ",") + `]}`
}

func cellChangeJSON(rowID, columnID, value string, baseVersion int) string {
	return fmt.Sprintf(`{"rowId":%q,"columnId":%q,"value":%s,"baseVersion":%d}`, rowID, columnID, value, baseVersion)
}

func textCell(value string, version int) webapi.CellDTO {
	return webapi.CellDTO{Value: json.RawMessage(mustQuote(value)), Version: version}
}

func mustQuote(s string) string { return fmt.Sprintf("%q", s) }

func TestListTables_NoTables_ReturnsEmptyArray(t *testing.T) {
	// 条件: 表が 1 つも無い。
	// 内容: null ではなく空の配列を 200 で返す。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodGet, pathTables, withCookie(staff))

	assertJSONResponse(t, rec, http.StatusOK, []webapi.TableSummaryDTO{})
}

func TestListTables_CreatedTable_ReturnsSummary(t *testing.T) {
	// 条件: 表を 1 つ作った（5.5）。
	// 内容: id と name だけの一覧が 200 で返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodGet, pathTables, withCookie(staff))

	assertJSONResponse(t, rec, http.StatusOK, []webapi.TableSummaryDTO{{ID: created.ID, Name: tableName}})
}

func TestPostTable_Name_Returns201WithDefaultColumn(t *testing.T) {
	// 条件: スタッフが名前を付けて表を作る（4.1）。
	// 内容: 201 で、既定の列「名前」（text）を 1 つ持つ空の表が返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodPost, pathTables, asStaff(staff), withBody(fmt.Sprintf(`{"name":%q}`, tableName)))

	created := decodeJSON[webapi.TableDTO](t, rec)
	assertJSONResponse(t, rec, http.StatusCreated, webapi.TableDTO{
		ID:      created.ID,
		Name:    tableName,
		Columns: []webapi.ColumnDTO{{ID: created.Columns[0].ID, Name: defaultColumn, Type: columnTypeText, Options: []webapi.OptionDTO{}}},
		Version: 1,
	})
}

func TestPostTable_MalformedJSON_Returns400BadRequest(t *testing.T) {
	// 条件: 本文が JSON として読めない。
	// 内容: 400 bad_request になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodPost, pathTables, asStaff(staff), withBody(`{"name":`))

	assertJSONResponse(t, rec, http.StatusBadRequest, webapi.ApiError{Code: webapi.CodeBadRequest, Message: messageBadRequest})
}

func TestGetTable_Existing_ReturnsColumnsRowsAndViews(t *testing.T) {
	// 条件: 作ったばかりの表を読む（4、5）。
	// 内容: 列、空の行、既定のビュー「すべて」を持つ表の中身が 200 で返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodGet, tablePath(created.ID), withCookie(staff))

	snapshot := decodeJSON[webapi.TableSnapshotDTO](t, rec)
	assertJSONResponse(t, rec, http.StatusOK, webapi.TableSnapshotDTO{
		Table: created,
		Rows:  []webapi.RowDTO{},
		Views: []webapi.ViewDTO{{
			ID: snapshot.Views[0].ID, Name: defaultViewName, Layout: layoutGrid, Order: firstOrder,
			Filters: []webapi.FilterDTO{}, Sorts: []webapi.SortDTO{}, VisibleColumnIDs: []string{},
		}},
	})
}

func TestGetTable_UnknownID_Returns404(t *testing.T) {
	// 条件: 存在しない表 ID を読む。
	// 内容: 404 not_found になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodGet, tablePath("unknown"), withCookie(staff))

	assertJSONResponse(t, rec, http.StatusNotFound, webapi.ApiError{Code: webapi.CodeNotFound, Message: messageNotFoundText})
}

func TestPatchTable_Name_Returns200WithRenamedTable(t *testing.T) {
	// 条件: スタッフが表の名前を変える。
	// 内容: 200 で、新しい名前と進んだ version の表が返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodPatch, tablePath(created.ID), asStaff(staff), withBody(fmt.Sprintf(`{"name":%q}`, renamedTableName)))

	want := created
	want.Name = renamedTableName
	want.Version = versionAfterOneMetaChange
	assertJSONResponse(t, rec, http.StatusOK, want)
}

func TestPlacements_ReturnsEmbeddingPages(t *testing.T) {
	// 条件: 表を埋め込んだページと、埋め込んでいないページがある（5.8）。
	// 内容: 埋め込んでいるページだけが、ページ一覧と同じ形で 200 で返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	embedding := s.createPage(t, staff, fmt.Sprintf(`{"title":%q,"order":%q}`, pageTitleWithTable, firstOrder))
	s.createPage(t, staff, fmt.Sprintf(`{"title":%q,"order":%q}`, pageTitle, secondOrder))
	s.savePage(t, staff, embedding.ID, putBody(pageTitleWithTable, fmt.Sprintf(embeddedTableContentF, created.ID), embedding.Version))

	rec := s.Do(http.MethodGet, tablePath(created.ID, subPathPlacements), withCookie(staff))

	assertJSONResponse(t, rec, http.StatusOK, []webapi.PageSummaryDTO{{ID: embedding.ID, Title: pageTitleWithTable, Order: firstOrder}})
}

func TestPlacements_NoEmbeddingPage_ReturnsEmptyArray(t *testing.T) {
	// 条件: どのページも表を埋め込んでいない。
	// 内容: null ではなく空の配列を 200 で返す。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodGet, tablePath(created.ID, subPathPlacements), withCookie(staff))

	assertJSONResponse(t, rec, http.StatusOK, []webapi.PageSummaryDTO{})
}

func TestDeleteTable_Existing_Returns204AndHidesFromList(t *testing.T) {
	// 条件: スタッフが表をゴミ箱へ移す（5.8）。
	// 内容: 204 になり、表の一覧から消える。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodDelete, tablePath(created.ID), asStaff(staff))

	assertNoContent(t, rec)
	listed := s.Do(http.MethodGet, pathTables, withCookie(staff))
	assertJSONResponse(t, listed, http.StatusOK, []webapi.TableSummaryDTO{})
}

func TestPostColumn_NameAndType_Returns200WithAppendedColumn(t *testing.T) {
	// 条件: スタッフが列を足す（4.3）。
	// 内容: 200 で、末尾に新しい列を持つ更新後の表が返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodPost, tablePath(created.ID, subPathColumns), asStaff(staff),
		withBody(fmt.Sprintf(`{"name":%q,"type":%q}`, dueColumnName, columnTypeDate)))

	got := decodeJSON[webapi.TableDTO](t, rec)
	want := created
	want.Columns = append(want.Columns, webapi.ColumnDTO{ID: got.Columns[1].ID, Name: dueColumnName, Type: columnTypeDate, Options: []webapi.OptionDTO{}})
	want.Version = versionAfterOneMetaChange
	assertJSONResponse(t, rec, http.StatusOK, want)
}

func TestPatchColumn_NameOnly_KeepsTypeAndOptions(t *testing.T) {
	// 条件: 選択肢を持つ select 列の名前だけを変える。
	// 内容: 200 で、名前だけが変わり、型と選択肢はそのまま返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	withStage := s.addColumn(t, staff, created.ID, stageColumnName, columnTypeSelect)
	stage := withStage.Columns[1]
	s.addRow(t, staff, created.ID, fmt.Sprintf(`{"cells":{%q:%s}}`, stage.ID, mustQuote(optionLabel)))
	before := s.snapshot(t, staff, created.ID).Table

	rec := s.Do(http.MethodPatch, tablePath(created.ID, subPathColumns, "/"+stage.ID), asStaff(staff),
		withBody(fmt.Sprintf(`{"name":%q}`, renamedColumn)))

	want := before
	want.Columns = []webapi.ColumnDTO{before.Columns[0], {
		ID: stage.ID, Name: renamedColumn, Type: columnTypeSelect,
		Options: []webapi.OptionDTO{{Label: optionLabel, Color: firstOptionColor}},
	}}
	want.Version = before.Version + 1
	assertJSONResponse(t, rec, http.StatusOK, want)
}

func TestPatchColumn_TypeOnly_KeepsName(t *testing.T) {
	// 条件: 列の型だけを変える。
	// 内容: 200 で、型だけが変わり、名前はそのまま返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	withNote := s.addColumn(t, staff, created.ID, noteColumnName, columnTypeText)
	note := withNote.Columns[1]

	rec := s.Do(http.MethodPatch, tablePath(created.ID, subPathColumns, "/"+note.ID), asStaff(staff),
		withBody(fmt.Sprintf(`{"type":%q}`, columnTypeDate)))

	want := withNote
	want.Columns = []webapi.ColumnDTO{withNote.Columns[0], {ID: note.ID, Name: noteColumnName, Type: columnTypeDate, Options: []webapi.OptionDTO{}}}
	want.Version = withNote.Version + 1
	assertJSONResponse(t, rec, http.StatusOK, want)
}

func TestPatchColumn_UnknownColumn_Returns404(t *testing.T) {
	// 条件: 表にない列 ID の列を変える。
	// 内容: 404 not_found になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodPatch, tablePath(created.ID, subPathColumns, "/unknown"), asStaff(staff), withBody(`{"name":"x"}`))

	assertJSONResponse(t, rec, http.StatusNotFound, webapi.ApiError{Code: webapi.CodeNotFound, Message: messageNotFoundText})
}

func TestDeleteColumn_Existing_Returns204(t *testing.T) {
	// 条件: スタッフが列を消す。
	// 内容: 204 になり、表の列から消える。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	withNote := s.addColumn(t, staff, created.ID, noteColumnName, columnTypeText)

	rec := s.Do(http.MethodDelete, tablePath(created.ID, subPathColumns, "/"+withNote.Columns[1].ID), asStaff(staff))

	assertNoContent(t, rec)
	if got := s.snapshot(t, staff, created.ID).Table.Columns; len(got) != 1 {
		t.Fatalf("columns = %+v, want only the default column", got)
	}
}

func TestPutColumnOrder_ReversedIDs_Returns200WithReorderedTable(t *testing.T) {
	// 条件: 2 つの列の順を入れ替える。
	// 内容: 200 で、列が指定した順に並んだ表が返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	withNote := s.addColumn(t, staff, created.ID, noteColumnName, columnTypeText)
	first, second := withNote.Columns[0], withNote.Columns[1]

	rec := s.Do(http.MethodPut, tablePath(created.ID, subPathColumnsOrd), asStaff(staff),
		withBody(fmt.Sprintf(`{"columnIds":[%q,%q]}`, second.ID, first.ID)))

	want := withNote
	want.Columns = []webapi.ColumnDTO{second, first}
	want.Version = withNote.Version + 1
	assertJSONResponse(t, rec, http.StatusOK, want)
}

func TestPostRow_Cells_Returns201WithRow(t *testing.T) {
	// 条件: スタッフが値を持つ行を足す（4.10）。
	// 内容: 201 で、採番された ID と順序、version 1 のセルを持つ行が返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	nameColumn := created.Columns[0].ID

	rec := s.Do(http.MethodPost, tablePath(created.ID, subPathRows), asStaff(staff),
		withBody(fmt.Sprintf(`{"cells":{%q:"田中"}}`, nameColumn)))

	row := decodeJSON[webapi.RowDTO](t, rec)
	assertJSONResponse(t, rec, http.StatusCreated, webapi.RowDTO{
		ID: row.ID, Order: firstOrder, Cells: map[string]webapi.CellDTO{nameColumn: textCell("田中", 1)},
	})
}

func TestPostRow_WithIDAndOrder_UsesThem(t *testing.T) {
	// 条件: 取り消しによる復元のため、行の ID と順序を指定して足す（4.11）。
	// 内容: 201 で、指定した ID と順序の行が返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	const restoredID, restoredOrder = "row-restored", "a5"

	rec := s.Do(http.MethodPost, tablePath(created.ID, subPathRows), asStaff(staff),
		withBody(fmt.Sprintf(`{"id":%q,"order":%q,"cells":{}}`, restoredID, restoredOrder)))

	assertJSONResponse(t, rec, http.StatusCreated, webapi.RowDTO{ID: restoredID, Order: restoredOrder, Cells: map[string]webapi.CellDTO{}})
}

func TestPostRow_AtLimit_Returns409RowLimit(t *testing.T) {
	// 条件: 行が上限（1000 行）に達した表へ行を足す（4.12）。
	// 内容: 409 row_limit になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	for range workspace.MaxRows {
		if _, err := s.Workspace.AddRow(context.Background(), workspace.TableID(created.ID), workspace.NewRow{}); err != nil {
			t.Fatal(err)
		}
	}

	rec := s.Do(http.MethodPost, tablePath(created.ID, subPathRows), asStaff(staff), withBody(`{"cells":{}}`))

	assertJSONResponse(t, rec, http.StatusConflict, webapi.ApiError{Code: webapi.CodeRowLimit, Message: messageRowLimitText})
}

func TestDeleteRow_ReturnsDeletedRowForUndo(t *testing.T) {
	// 条件: スタッフが行を消す（9.6）。
	// 内容: 200 で、取り消しに使える、消す前の行（ID、順序、セル）が返り、表から行が無くなる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	nameColumn := created.Columns[0].ID
	row := s.addRow(t, staff, created.ID, fmt.Sprintf(`{"cells":{%q:"田中"}}`, nameColumn))

	rec := s.Do(http.MethodDelete, tablePath(created.ID, subPathRows, "/"+row.ID), asStaff(staff))

	assertJSONResponse(t, rec, http.StatusOK, row)
	if rows := s.snapshot(t, staff, created.ID).Rows; len(rows) != 0 {
		t.Fatalf("rows = %+v, want none", rows)
	}
}

func TestPatchCells_MixedResults_Returns200WithPerCellStatus(t *testing.T) {
	// 条件: 1 回の要求に、成功するセル、他の人と衝突するセル、型に合わない値のセルが混ざる（4.7、4.9）。
	// 内容: 200 で、セルごとの結果（ok / conflict + 最新の値 / invalid + 理由）が要求の順に返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	s.addColumn(t, staff, created.ID, noteColumnName, columnTypeText)
	withDue := s.addColumn(t, staff, created.ID, dueColumnName, columnTypeDate)
	nameCol, noteCol, dueCol := withDue.Columns[0].ID, withDue.Columns[1].ID, withDue.Columns[2].ID
	row := s.addRow(t, staff, created.ID, fmt.Sprintf(`{"cells":{%q:"a",%q:"b",%q:"2026-12-16"}}`, nameCol, noteCol, dueCol))

	rec := s.Do(http.MethodPatch, tablePath(created.ID, subPathCells), asStaff(staff), withBody(patchCellsBody(
		cellChangeJSON(row.ID, nameCol, `"A"`, 1),
		cellChangeJSON(row.ID, noteCol, `"B"`, staleCellVersion),
		cellChangeJSON(row.ID, dueCol, mustQuote(invalidDateInput), 1),
	)))

	assertJSONResponse(t, rec, http.StatusOK, webapi.PatchCellsResponse{
		Results: []webapi.CellResultDTO{
			{RowID: row.ID, ColumnID: nameCol, Status: cellStatusOK, Cell: ptr(textCell("A", 2))},
			{RowID: row.ID, ColumnID: noteCol, Status: cellStatusConflict, Cell: ptr(textCell("b", 1))},
			{RowID: row.ID, ColumnID: dueCol, Status: cellStatusInvalid, Message: messageInvalidDate},
		},
		Columns: withDue.Columns,
	})
}

func TestPatchCells_NewSelectLabel_ReturnsUpdatedColumns(t *testing.T) {
	// 条件: select 列のセルに、まだ選択肢にないラベルを入れる（4.4）。
	// 内容: 200 で、セルの結果と、新しい選択肢を含む更新後の列が返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	withStage := s.addColumn(t, staff, created.ID, stageColumnName, columnTypeSelect)
	stageCol := withStage.Columns[1]
	row := s.addRow(t, staff, created.ID, `{"cells":{}}`)

	rec := s.Do(http.MethodPatch, tablePath(created.ID, subPathCells), asStaff(staff),
		withBody(patchCellsBody(cellChangeJSON(row.ID, stageCol.ID, mustQuote(optionLabel), 0))))

	wantStage := stageCol
	wantStage.Options = []webapi.OptionDTO{{Label: optionLabel, Color: firstOptionColor}}
	assertJSONResponse(t, rec, http.StatusOK, webapi.PatchCellsResponse{
		Results: []webapi.CellResultDTO{{RowID: row.ID, ColumnID: stageCol.ID, Status: cellStatusOK, Cell: ptr(textCell(optionLabel, 1))}},
		Columns: []webapi.ColumnDTO{withStage.Columns[0], wantStage},
	})
}

func TestPostView_BodyID_IsIgnoredAndReturns201(t *testing.T) {
	// 条件: 本文に id を付けてビューを足す（5.1）。
	// 内容: 201 で、本文の id ではなく採番された id のビューが返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodPost, tablePath(created.ID, subPathViews), asStaff(staff),
		withBody(fmt.Sprintf(`{"id":%q,"name":%q,"layout":%q,"dateColumnId":%q,"filters":[],"sorts":[],"visibleColumnIds":[]}`,
			viewIDInBody, newViewName, layoutCalendar, created.Columns[0].ID)))

	view := decodeJSON[webapi.ViewDTO](t, rec)
	if view.ID == viewIDInBody || view.ID == "" {
		t.Fatalf("view id = %q, want a generated id", view.ID)
	}
	assertJSONResponse(t, rec, http.StatusCreated, webapi.ViewDTO{
		ID: view.ID, Name: newViewName, Layout: layoutCalendar, DateColumnID: created.Columns[0].ID, Order: secondOrder,
		Filters: []webapi.FilterDTO{}, Sorts: []webapi.SortDTO{}, VisibleColumnIDs: []string{},
	})
}

func TestPutView_Existing_Returns200WithUpdatedView(t *testing.T) {
	// 条件: 既存のビューの名前と並べ替えを変える（5.1）。
	// 内容: 200 で、パスの viewId のまま、変更後のビューが返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	existing := s.snapshot(t, staff, created.ID).Views[0]
	nameCol := created.Columns[0].ID

	rec := s.Do(http.MethodPut, tablePath(created.ID, subPathViews, "/"+existing.ID), asStaff(staff),
		withBody(fmt.Sprintf(`{"name":%q,"layout":%q,"filters":[],"sorts":[{"columnId":%q,"descending":true}],"visibleColumnIds":[%q],"order":%q}`,
			newViewName, layoutGrid, nameCol, nameCol, existing.Order)))

	assertJSONResponse(t, rec, http.StatusOK, webapi.ViewDTO{
		ID: existing.ID, Name: newViewName, Layout: layoutGrid, Order: existing.Order,
		Filters: []webapi.FilterDTO{}, Sorts: []webapi.SortDTO{{ColumnID: nameCol, Descending: true}}, VisibleColumnIDs: []string{nameCol},
	})
}

func TestDeleteView_Existing_Returns204(t *testing.T) {
	// 条件: スタッフがビューを消す。
	// 内容: 204 になり、表のビューから消える。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	existing := s.snapshot(t, staff, created.ID).Views[0]

	rec := s.Do(http.MethodDelete, tablePath(created.ID, subPathViews, "/"+existing.ID), asStaff(staff))

	assertNoContent(t, rec)
	if views := s.snapshot(t, staff, created.ID).Views; len(views) != 0 {
		t.Fatalf("views = %+v, want none", views)
	}
}

func ptr[T any](v T) *T { return &v }

func TestPostColumn_UnknownType_Returns400InvalidValue(t *testing.T) {
	// 条件: 既知でない型の列を足す。
	// 内容: 400 invalid_value になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodPost, tablePath(created.ID, subPathColumns), asStaff(staff),
		withBody(fmt.Sprintf(`{"name":%q,"type":%q}`, noteColumnName, unknownColumnType)))

	assertJSONResponse(t, rec, http.StatusBadRequest, webapi.ApiError{Code: webapi.CodeInvalidValue, Message: messageInvalidColumnType})
}

func TestPatchColumn_UnknownType_Returns400InvalidValue(t *testing.T) {
	// 条件: 列の型を既知でない値に変える。
	// 内容: 400 invalid_value になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)

	rec := s.Do(http.MethodPatch, tablePath(created.ID, subPathColumns, "/"+created.Columns[0].ID), asStaff(staff),
		withBody(fmt.Sprintf(`{"type":%q}`, unknownColumnType)))

	assertJSONResponse(t, rec, http.StatusBadRequest, webapi.ApiError{Code: webapi.CodeInvalidValue, Message: messageInvalidColumnType})
}

func TestPatchCells_MissingRow_Returns200WithInvalidCell(t *testing.T) {
	// 条件: 他の人が消した（存在しない）行のセルと、存在する行のセルを 1 回の要求で変更する。
	// 内容: 404 にならず 200 で、存在しない行のセルは invalid（理由つき）、存在する行のセルは ok で返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createTable(t, staff, tableName)
	nameCol := created.Columns[0].ID
	row := s.addRow(t, staff, created.ID, `{"cells":{}}`)

	rec := s.Do(http.MethodPatch, tablePath(created.ID, subPathCells), asStaff(staff), withBody(patchCellsBody(
		cellChangeJSON(missingRowIDText, nameCol, `"A"`, 0),
		cellChangeJSON(row.ID, nameCol, `"B"`, 0),
	)))

	assertJSONResponse(t, rec, http.StatusOK, webapi.PatchCellsResponse{
		Results: []webapi.CellResultDTO{
			{RowID: missingRowIDText, ColumnID: nameCol, Status: cellStatusInvalid, Message: messageMissingRow},
			{RowID: row.ID, ColumnID: nameCol, Status: cellStatusOK, Cell: ptr(textCell("B", 1))},
		},
		Columns: created.Columns,
	})
}
