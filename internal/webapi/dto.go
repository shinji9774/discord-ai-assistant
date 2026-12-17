package webapi

import (
	"encoding/json"
	"time"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/workspace"
)

// この DTO は段階 3 の types.ts と対になる。項目名は camelCase。

// MeDTO はログイン中の利用者。
type MeDTO struct {
	UserID  string `json:"userId"`
	Name    string `json:"name"`
	IsStaff bool   `json:"isStaff"`
}

// MemberDTO はサーバーの参加者。
type MemberDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PageSummaryDTO はページ一覧の 1 件（本文を除く）。
type PageSummaryDTO struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Order string `json:"order"`
}

// PageDTO はページ。Content は JSON のまま返す。
type PageDTO struct {
	ID      string          `json:"id"`
	Title   string          `json:"title"`
	Order   string          `json:"order"`
	Content json.RawMessage `json:"content"`
	Version int             `json:"version"`
	InTrash bool            `json:"inTrash"`
}

// OptionDTO は選択肢。
type OptionDTO struct {
	Label string `json:"label"`
	Color string `json:"color"`
}

// ColumnDTO は表の列。
type ColumnDTO struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	Type    string      `json:"type"`
	Options []OptionDTO `json:"options"`
}

// TableSummaryDTO は表の一覧の 1 件。
type TableSummaryDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TableDTO は表。
type TableDTO struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Columns  []ColumnDTO `json:"columns"`
	RowCount int         `json:"rowCount"`
	Version  int         `json:"version"`
	InTrash  bool        `json:"inTrash"`
}

// CellDTO はセル。
type CellDTO struct {
	Value   json.RawMessage `json:"value"`
	Version int             `json:"version"`
}

// RowDTO は表の行。Cells のキーは列 ID。
type RowDTO struct {
	ID    string             `json:"id"`
	Order string             `json:"order"`
	Cells map[string]CellDTO `json:"cells"`
}

// FilterDTO はビューの絞り込み。
type FilterDTO struct {
	ColumnID string `json:"columnId"`
	Op       string `json:"op"`
	Value    string `json:"value"`
}

// SortDTO はビューの並べ替え。
type SortDTO struct {
	ColumnID   string `json:"columnId"`
	Descending bool   `json:"descending"`
}

// ViewDTO は表のビュー。
type ViewDTO struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	Layout           string      `json:"layout"`
	Filters          []FilterDTO `json:"filters"`
	Sorts            []SortDTO   `json:"sorts"`
	VisibleColumnIDs []string    `json:"visibleColumnIds"`
	DateColumnID     string      `json:"dateColumnId"`
	Order            string      `json:"order"`
}

// TableSnapshotDTO は表の列、全行、全ビュー。
type TableSnapshotDTO struct {
	Table TableDTO  `json:"table"`
	Rows  []RowDTO  `json:"rows"`
	Views []ViewDTO `json:"views"`
}

// CellResultDTO はセルの変更 1 件の結果。status は ok / conflict / invalid。
// ok と conflict は Cell（最新の値）を、invalid は Message を持つ。
type CellResultDTO struct {
	RowID    string   `json:"rowId"`
	ColumnID string   `json:"columnId"`
	Status   string   `json:"status"`
	Cell     *CellDTO `json:"cell,omitempty"`
	Message  string   `json:"message,omitempty"`
}

// PatchCellsResponse はセルの変更の応答。Columns は選択肢が増えたときの列。
type PatchCellsResponse struct {
	Results []CellResultDTO `json:"results"`
	Columns []ColumnDTO     `json:"columns"`
}

// TrashItemDTO はゴミ箱の 1 件。
type TrashItemDTO struct {
	Kind      string    `json:"kind"`
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	DeletedAt time.Time `json:"deletedAt"`
	DeletedBy MemberDTO `json:"deletedBy"`
	PurgeAt   time.Time `json:"purgeAt"`
}

// ApiError はエラーの本文。Latest は、ページの衝突のときの最新の内容。
type ApiError struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
	Latest  *PageDTO  `json:"latest,omitempty"`
}

func meDTO(s webauth.Session) MeDTO {
	return MeDTO{UserID: s.UserID, Name: s.DisplayName, IsStaff: s.IsStaff}
}

func memberDTO(m guildmember.Member) MemberDTO {
	return MemberDTO{ID: m.UserID, Name: m.DisplayName}
}

func pageDTO(p workspace.Page) PageDTO {
	return PageDTO{
		ID:      string(p.ID),
		Title:   p.Title,
		Order:   p.Order,
		Content: p.Content,
		Version: p.Version,
		InTrash: p.Trash != nil,
	}
}

func pageSummaryDTO(p workspace.PageSummary) PageSummaryDTO {
	return PageSummaryDTO{ID: string(p.ID), Title: p.Title, Order: p.Order}
}

func trashItemDTO(i workspace.TrashItem) TrashItemDTO {
	return TrashItemDTO{
		Kind:      string(i.Kind),
		ID:        i.ID,
		Name:      i.Name,
		DeletedAt: i.Mark.DeletedAt,
		DeletedBy: MemberDTO{ID: i.Mark.DeletedBy.UserID, Name: i.Mark.DeletedBy.Name},
		PurgeAt:   i.Mark.PurgeAt,
	}
}

func tableSummaryDTO(t workspace.TableSummary) TableSummaryDTO {
	return TableSummaryDTO{ID: string(t.ID), Name: t.Name}
}

func columnDTO(c workspace.Column) ColumnDTO {
	options := make([]OptionDTO, 0, len(c.Options))
	for _, o := range c.Options {
		options = append(options, OptionDTO{Label: o.Label, Color: o.Color})
	}
	return ColumnDTO{ID: string(c.ID), Name: c.Name, Type: string(c.Type), Options: options}
}

func columnDTOs(columns []workspace.Column) []ColumnDTO {
	dtos := make([]ColumnDTO, 0, len(columns))
	for _, c := range columns {
		dtos = append(dtos, columnDTO(c))
	}
	return dtos
}

func tableDTO(t workspace.Table) TableDTO {
	return TableDTO{
		ID:       string(t.ID),
		Name:     t.Name,
		Columns:  columnDTOs(t.Columns),
		RowCount: t.RowCount,
		Version:  t.Version,
		InTrash:  t.Trash != nil,
	}
}

func cellDTO(c workspace.Cell) CellDTO {
	return CellDTO{Value: c.Value, Version: c.Version}
}

func rowDTO(r workspace.Row) RowDTO {
	cells := make(map[string]CellDTO, len(r.Cells))
	for columnID, c := range r.Cells {
		cells[string(columnID)] = cellDTO(c)
	}
	return RowDTO{ID: string(r.ID), Order: r.Order, Cells: cells}
}

func viewDTO(v workspace.View) ViewDTO {
	filters := make([]FilterDTO, 0, len(v.Filters))
	for _, f := range v.Filters {
		filters = append(filters, FilterDTO{ColumnID: string(f.ColumnID), Op: string(f.Op), Value: f.Value})
	}
	sorts := make([]SortDTO, 0, len(v.Sorts))
	for _, s := range v.Sorts {
		sorts = append(sorts, SortDTO{ColumnID: string(s.ColumnID), Descending: s.Descending})
	}
	visible := make([]string, 0, len(v.VisibleColumnIDs))
	for _, id := range v.VisibleColumnIDs {
		visible = append(visible, string(id))
	}
	return ViewDTO{
		ID:               string(v.ID),
		Name:             v.Name,
		Layout:           string(v.Layout),
		Filters:          filters,
		Sorts:            sorts,
		VisibleColumnIDs: visible,
		DateColumnID:     string(v.DateColumnID),
		Order:            v.Order,
	}
}

// viewFromDTO は ViewDTO をドメインのビューにする。
func viewFromDTO(d ViewDTO) workspace.View {
	filters := make([]workspace.Filter, 0, len(d.Filters))
	for _, f := range d.Filters {
		filters = append(filters, workspace.Filter{ColumnID: workspace.ColumnID(f.ColumnID), Op: workspace.FilterOp(f.Op), Value: f.Value})
	}
	sorts := make([]workspace.Sort, 0, len(d.Sorts))
	for _, s := range d.Sorts {
		sorts = append(sorts, workspace.Sort{ColumnID: workspace.ColumnID(s.ColumnID), Descending: s.Descending})
	}
	visible := make([]workspace.ColumnID, 0, len(d.VisibleColumnIDs))
	for _, id := range d.VisibleColumnIDs {
		visible = append(visible, workspace.ColumnID(id))
	}
	return workspace.View{
		ID:               workspace.ViewID(d.ID),
		Name:             d.Name,
		Layout:           workspace.Layout(d.Layout),
		Filters:          filters,
		Sorts:            sorts,
		VisibleColumnIDs: visible,
		DateColumnID:     workspace.ColumnID(d.DateColumnID),
		Order:            d.Order,
	}
}

func tableSnapshotDTO(s workspace.TableSnapshot) TableSnapshotDTO {
	rows := make([]RowDTO, 0, len(s.Rows))
	for _, r := range s.Rows {
		rows = append(rows, rowDTO(r))
	}
	views := make([]ViewDTO, 0, len(s.Views))
	for _, v := range s.Views {
		views = append(views, viewDTO(v))
	}
	return TableSnapshotDTO{Table: tableDTO(s.Table), Rows: rows, Views: views}
}

func cellResultDTO(r workspace.CellResult) CellResultDTO {
	dto := CellResultDTO{RowID: string(r.RowID), ColumnID: string(r.ColumnID), Status: string(r.Status), Message: r.Message}
	if r.Status == workspace.CellInvalid {
		return dto
	}
	cell := cellDTO(r.Cell)
	dto.Cell = &cell
	return dto
}

func patchCellsResponse(o workspace.CellChangeOutcome) PatchCellsResponse {
	results := make([]CellResultDTO, 0, len(o.Results))
	for _, r := range o.Results {
		results = append(results, cellResultDTO(r))
	}
	return PatchCellsResponse{Results: results, Columns: columnDTOs(o.Columns)}
}
