package webapi

import (
	"encoding/json"
	"net/http"

	"discord-ai-assistant/internal/workspace"
)

const (
	pathTablesList      = "GET /api/tables"
	pathTableCreate     = "POST /api/tables"
	pathTableGet        = "GET /api/tables/{id}"
	pathTableRename     = "PATCH /api/tables/{id}"
	pathTablePlacements = "GET /api/tables/{id}/placements"
	pathTableTrash      = "DELETE /api/tables/{id}"
	pathColumnAdd       = "POST /api/tables/{id}/columns"
	pathColumnPatch     = "PATCH /api/tables/{id}/columns/{colId}"
	pathColumnDelete    = "DELETE /api/tables/{id}/columns/{colId}"
	pathColumnOrder     = "PUT /api/tables/{id}/columns/order"
	pathRowAdd          = "POST /api/tables/{id}/rows"
	pathRowDelete       = "DELETE /api/tables/{id}/rows/{rowId}"
	pathCellsPatch      = "PATCH /api/tables/{id}/cells"
	pathViewAdd         = "POST /api/tables/{id}/views"
	pathViewPut         = "PUT /api/tables/{id}/views/{viewId}"
	pathViewDelete      = "DELETE /api/tables/{id}/views/{viewId}"

	pathValueColumnID = "colId"
	pathValueRowID    = "rowId"
	pathValueViewID   = "viewId"
)

// tableNameRequest は POST /api/tables と PATCH /api/tables/{id} の本文。
type tableNameRequest struct {
	Name string `json:"name"`
}

// addColumnRequest は POST /api/tables/{id}/columns の本文。
type addColumnRequest struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// patchColumnRequest は PATCH /api/tables/{id}/columns/{colId} の本文。送られた項目だけを変える。
type patchColumnRequest struct {
	Name *string `json:"name"`
	Type *string `json:"type"`
}

// columnOrderRequest は PUT /api/tables/{id}/columns/order の本文。
type columnOrderRequest struct {
	ColumnIDs []string `json:"columnIds"`
}

// addRowRequest は POST /api/tables/{id}/rows の本文。id と order は省略できる。
type addRowRequest struct {
	ID    string                     `json:"id"`
	Order string                     `json:"order"`
	Cells map[string]json.RawMessage `json:"cells"`
}

// cellChangeRequest は PATCH /api/tables/{id}/cells の変更 1 件。
type cellChangeRequest struct {
	RowID       string          `json:"rowId"`
	ColumnID    string          `json:"columnId"`
	Value       json.RawMessage `json:"value"`
	BaseVersion int             `json:"baseVersion"`
}

// patchCellsRequest は PATCH /api/tables/{id}/cells の本文。
type patchCellsRequest struct {
	Changes []cellChangeRequest `json:"changes"`
}

func (a *api) listTables(w http.ResponseWriter, r *http.Request) {
	tables, err := a.deps.Workspace.ListTables(r.Context())
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	summaries := make([]TableSummaryDTO, 0, len(tables))
	for _, t := range tables {
		summaries = append(summaries, tableSummaryDTO(t))
	}
	writeJSON(w, http.StatusOK, summaries)
}

func (a *api) createTable(w http.ResponseWriter, r *http.Request) {
	session, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	var req tableNameRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	table, err := a.deps.Workspace.CreateTable(r.Context(), actorOf(session), req.Name)
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, tableDTO(table))
}

func (a *api) getTable(w http.ResponseWriter, r *http.Request) {
	snapshot, err := a.deps.Workspace.GetTable(r.Context(), tableIDOf(r))
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, tableSnapshotDTO(snapshot))
}

func (a *api) renameTable(w http.ResponseWriter, r *http.Request) {
	var req tableNameRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	table, err := a.deps.Workspace.RenameTable(r.Context(), tableIDOf(r), req.Name)
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, tableDTO(table))
}

func (a *api) tablePlacements(w http.ResponseWriter, r *http.Request) {
	pages, err := a.deps.Workspace.Placements(r.Context(), tableIDOf(r))
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	summaries := make([]PageSummaryDTO, 0, len(pages))
	for _, p := range pages {
		summaries = append(summaries, pageSummaryDTO(p))
	}
	writeJSON(w, http.StatusOK, summaries)
}

func (a *api) trashTable(w http.ResponseWriter, r *http.Request) {
	session, ok := a.requireSession(w, r)
	if !ok {
		return
	}
	if err := a.deps.Workspace.TrashTable(r.Context(), actorOf(session), tableIDOf(r)); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) addColumn(w http.ResponseWriter, r *http.Request) {
	var req addColumnRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	column := workspace.Column{Name: req.Name, Type: workspace.ColumnType(req.Type)}
	a.changeColumns(w, r, workspace.ColumnChange{Kind: workspace.ColumnChangeKindAdd, Column: column})
}

// patchColumn は送られた項目（name・type）だけを現在の列に上書きする。選択肢は保つ。
func (a *api) patchColumn(w http.ResponseWriter, r *http.Request) {
	var req patchColumnRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	snapshot, err := a.deps.Workspace.GetTable(r.Context(), tableIDOf(r))
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	column, found := findColumn(snapshot.Table.Columns, workspace.ColumnID(r.PathValue(pathValueColumnID)))
	if !found {
		writeError(w, a.deps.Logger, workspace.ErrNotFound)
		return
	}
	if req.Name != nil {
		column.Name = *req.Name
	}
	if req.Type != nil {
		column.Type = workspace.ColumnType(*req.Type)
	}
	a.changeColumns(w, r, workspace.ColumnChange{Kind: workspace.ColumnChangeKindUpdate, Column: column})
}

func (a *api) deleteColumn(w http.ResponseWriter, r *http.Request) {
	change := workspace.ColumnChange{
		Kind:     workspace.ColumnChangeKindDelete,
		ColumnID: workspace.ColumnID(r.PathValue(pathValueColumnID)),
	}
	if _, err := a.deps.Workspace.ChangeColumns(r.Context(), tableIDOf(r), change); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) putColumnOrder(w http.ResponseWriter, r *http.Request) {
	var req columnOrderRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	order := make([]workspace.ColumnID, 0, len(req.ColumnIDs))
	for _, id := range req.ColumnIDs {
		order = append(order, workspace.ColumnID(id))
	}
	a.changeColumns(w, r, workspace.ColumnChange{Kind: workspace.ColumnChangeKindReorder, Order: order})
}

// changeColumns は列の変更を行い、更新後の表を 200 で返す。
func (a *api) changeColumns(w http.ResponseWriter, r *http.Request, change workspace.ColumnChange) {
	table, err := a.deps.Workspace.ChangeColumns(r.Context(), tableIDOf(r), change)
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, tableDTO(table))
}

func (a *api) addRow(w http.ResponseWriter, r *http.Request) {
	var req addRowRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	cells := make(map[workspace.ColumnID]workspace.CellValue, len(req.Cells))
	for columnID, value := range req.Cells {
		cells[workspace.ColumnID(columnID)] = value
	}
	row, err := a.deps.Workspace.AddRow(r.Context(), tableIDOf(r), workspace.NewRow{
		ID: workspace.RowID(req.ID), Order: req.Order, Cells: cells,
	})
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, rowDTO(row))
}

func (a *api) deleteRow(w http.ResponseWriter, r *http.Request) {
	row, err := a.deps.Workspace.DeleteRow(r.Context(), tableIDOf(r), workspace.RowID(r.PathValue(pathValueRowID)))
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, rowDTO(row))
}

func (a *api) patchCells(w http.ResponseWriter, r *http.Request) {
	var req patchCellsRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	changes := make([]workspace.CellChange, 0, len(req.Changes))
	for _, c := range req.Changes {
		changes = append(changes, workspace.CellChange{
			RowID:       workspace.RowID(c.RowID),
			ColumnID:    workspace.ColumnID(c.ColumnID),
			Value:       c.Value,
			BaseVersion: c.BaseVersion,
		})
	}
	outcome, err := a.deps.Workspace.ChangeCells(r.Context(), tableIDOf(r), changes)
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, patchCellsResponse(outcome))
}

// addView は本文の id を無視して、ドメインに採番させる。
func (a *api) addView(w http.ResponseWriter, r *http.Request) {
	var req ViewDTO
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	req.ID = ""
	view, err := a.deps.Workspace.PutView(r.Context(), tableIDOf(r), viewFromDTO(req))
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusCreated, viewDTO(view))
}

// putView は本文の id ではなく、パスの viewId のビューを保存する。
func (a *api) putView(w http.ResponseWriter, r *http.Request) {
	var req ViewDTO
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	req.ID = r.PathValue(pathValueViewID)
	view, err := a.deps.Workspace.PutView(r.Context(), tableIDOf(r), viewFromDTO(req))
	if err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	writeJSON(w, http.StatusOK, viewDTO(view))
}

func (a *api) deleteView(w http.ResponseWriter, r *http.Request) {
	if err := a.deps.Workspace.DeleteView(r.Context(), tableIDOf(r), workspace.ViewID(r.PathValue(pathValueViewID))); err != nil {
		writeError(w, a.deps.Logger, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func tableIDOf(r *http.Request) workspace.TableID {
	return workspace.TableID(r.PathValue(pathValueID))
}

func findColumn(columns []workspace.Column, id workspace.ColumnID) (workspace.Column, bool) {
	for _, c := range columns {
		if c.ID == id {
			return c, true
		}
	}
	return workspace.Column{}, false
}
