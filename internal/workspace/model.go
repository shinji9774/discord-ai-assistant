package workspace

import (
	"encoding/json"
	"time"
)

type (
	PageID   string
	TableID  string
	RowID    string
	ColumnID string
	ViewID   string
)

// Actor は操作した人。
type Actor struct{ UserID, Name string }

// TrashMark はごみ箱に置かれた印。PurgeAt は DeletedAt + TrashRetention。
type TrashMark struct {
	DeletedAt time.Time
	DeletedBy Actor
	PurgeAt   time.Time
}

type PageMeta struct {
	ID               PageID
	Title, Order     string
	EmbeddedTableIDs []TableID
	Trash            *TrashMark
}

type Page struct {
	PageMeta
	Content json.RawMessage
	Version int
}

type PageSummary struct {
	ID           PageID
	Title, Order string
}

// NewPage の Order が空なら末尾、Content が nil なら空の本文 `[]` になる。
type NewPage struct {
	Title, Order string
	Content      json.RawMessage
}

type PageContent struct {
	Title            string
	Content          json.RawMessage
	EmbeddedTableIDs []TableID
}

type SavePageInput struct {
	ID          PageID
	Title       string
	Content     json.RawMessage
	BaseVersion int
}

type ColumnType string

const (
	ColumnText        ColumnType = "text"
	ColumnSelect      ColumnType = "select"
	ColumnMultiSelect ColumnType = "multiSelect"
	ColumnDate        ColumnType = "date"
	ColumnPerson      ColumnType = "person"
	ColumnLink        ColumnType = "link"
)

// SelectOption、Column、Filter、Sort の dynamodbav タグは DynamoDB に保存する属性名（design.md の物理モデル）。
// フィールド名を変えても、保存済みのデータが読めなくなるのを防ぐために固定する。
type SelectOption struct {
	Label string `dynamodbav:"label"`
	Color string `dynamodbav:"color"`
}

type Column struct {
	ID      ColumnID       `dynamodbav:"id"`
	Name    string         `dynamodbav:"name"`
	Type    ColumnType     `dynamodbav:"type"`
	Options []SelectOption `dynamodbav:"options"`
}

// Table の Columns の順が表示順。
type Table struct {
	ID                TableID
	Name              string
	Columns           []Column
	RowCount, Version int
	Trash             *TrashMark
}

type TableSummary struct {
	ID   TableID
	Name string
}

// CellValue は正規化済みの JSON。text/select/date/link は文字列、multiSelect は []string、person は []Person、空は null。
type CellValue = json.RawMessage

type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Cell struct {
	Value   CellValue
	Version int
}

type Row struct {
	ID    RowID
	Order string
	Cells map[ColumnID]Cell
}

// NewRow の ID が空なら採番する（取り消しの復元では元の ID を渡す）。
type NewRow struct {
	ID    RowID
	Order string
	Cells map[ColumnID]CellValue
}

type CellChange struct {
	RowID       RowID
	ColumnID    ColumnID
	Value       CellValue
	BaseVersion int
}

type CellStatus string

const (
	CellOK       CellStatus = "ok"
	CellConflict CellStatus = "conflict"
	CellInvalid  CellStatus = "invalid"
)

type CellResult struct {
	RowID    RowID
	ColumnID ColumnID
	Status   CellStatus
	Cell     Cell
	Message  string
}

type CellChangeOutcome struct {
	Results []CellResult
	Columns []Column
}

type FilterOp string

const (
	FilterOpEquals     FilterOp = "equals"
	FilterOpContains   FilterOp = "contains"
	FilterOpIsEmpty    FilterOp = "isEmpty"
	FilterOpIsNotEmpty FilterOp = "isNotEmpty"
	FilterOpBefore     FilterOp = "before"
	FilterOpAfter      FilterOp = "after"
)

type Filter struct {
	ColumnID ColumnID `dynamodbav:"columnId"`
	Op       FilterOp `dynamodbav:"op"`
	Value    string   `dynamodbav:"value"`
}

type Sort struct {
	ColumnID   ColumnID `dynamodbav:"columnId"`
	Descending bool     `dynamodbav:"descending"`
}

type Layout string

const (
	LayoutGrid     Layout = "grid"
	LayoutCalendar Layout = "calendar"
)

type View struct {
	ID               ViewID
	Name             string
	Layout           Layout
	Filters          []Filter
	Sorts            []Sort
	VisibleColumnIDs []ColumnID
	DateColumnID     ColumnID
	Order            string
}

// TableSnapshot の Rows と Views は Order 順。
type TableSnapshot struct {
	Table Table
	Rows  []Row
	Views []View
}

type ColumnChangeKind string

const (
	ColumnChangeKindAdd     ColumnChangeKind = "add"
	ColumnChangeKindUpdate  ColumnChangeKind = "update"
	ColumnChangeKindDelete  ColumnChangeKind = "delete"
	ColumnChangeKindReorder ColumnChangeKind = "reorder"
)

type ColumnChange struct {
	Kind     ColumnChangeKind
	Column   Column
	ColumnID ColumnID
	Order    []ColumnID
}

type TrashKind string

const (
	TrashPage  TrashKind = "page"
	TrashTable TrashKind = "table"
)

type TrashItem struct {
	Kind     TrashKind
	ID, Name string
	Mark     TrashMark
}

type ViewRef struct {
	TableID   TableID
	TableName string
	ViewID    ViewID
	ViewName  string
}

// SearchHit はページなら PageID、行なら TableID と RowID を持つ。
type SearchHit struct {
	PageID         PageID
	TableID        TableID
	RowID          RowID
	Title, Snippet string
}
