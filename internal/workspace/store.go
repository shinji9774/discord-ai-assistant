package workspace

import "context"

// Store はワークスペースの項目の読み書き。条件付き書き込みの失敗を ErrConflict などに変えて返す。
type Store interface {
	// ListPageMetas は本文を除いて、ゴミ箱のページも含めて返す。
	ListPageMetas(ctx context.Context) ([]PageMeta, error)
	GetPage(ctx context.Context, id PageID) (Page, error)
	CreatePage(ctx context.Context, p Page) error
	// UpdatePageContent は title、本文、EmbeddedTableIDs、version だけを書く。
	// version の不一致は最新の Page を持つ *ConflictError、ゴミ箱のページは ErrInTrash。
	UpdatePageContent(ctx context.Context, id PageID, c PageContent, expectedVersion int) (Page, error)
	UpdatePageOrder(ctx context.Context, id PageID, order string) error
	// SetPageTrash は t が nil ならゴミ箱から戻す。
	SetPageTrash(ctx context.Context, id PageID, t *TrashMark) error

	// ListTableMetas は表の一覧用の要約を、ゴミ箱の表も含めて Name 順に返す。ID、Name、Trash だけを持つ
	// （DynamoStore は GSI1 の射影から読むため、Columns、RowCount、Version は空）。
	ListTableMetas(ctx context.Context) ([]Table, error)
	// GetTableMeta は行とビューを除いた表のメタ情報（Columns、RowCount、Version を含む）を、ゴミ箱の表も Trash を付けて返す。
	// 表が無ければ ErrNotFound。
	GetTableMeta(ctx context.Context, id TableID) (Table, error)
	// GetTable はゴミ箱の表も Trash を付けて返す。ゴミ箱でない表の行に ttl が残っていたら外し直す。
	GetTable(ctx context.Context, id TableID) (TableSnapshot, error)
	// PutTableMeta は表のメタ情報を書く。expectedVersion が 0 なら新規作成（既にあれば ErrConflict）。
	// 書いたあとの version は expectedVersion+1。RowCount とゴミ箱の状態は変えない。
	PutTableMeta(ctx context.Context, t Table, expectedVersion int) error
	// InsertRow は行を加え、表の RowCount を 1 増やす。判定の順は、表が無ければ ErrNotFound、
	// ゴミ箱の表なら ErrInTrash、RowCount が rowLimit に達していれば ErrRowLimit、行が既にあれば ErrConflict。
	InsertRow(ctx context.Context, id TableID, r Row, rowLimit int) error
	// DeleteRow は行を消し、表の RowCount を 1 減らす。読んだ後に行が変わったときは読み直して消し、消した時点の行を返す。
	DeleteRow(ctx context.Context, id TableID, rowID RowID) (Row, error)
	// UpdateCell は baseVersion が一致するときだけ書く。新しいセルの baseVersion は 0。
	// 不一致は最新のセルを持つ *CellConflictError。
	UpdateCell(ctx context.Context, id TableID, rowID RowID, colID ColumnID, v CellValue, baseVersion int) (Cell, error)
	// UpdateRowIfUnchanged は、expected に挙げたセルの version が一致し、
	// expected にないセルが cells の書き込み先に存在しないときだけ書く。不一致は ErrConflict。
	UpdateRowIfUnchanged(ctx context.Context, id TableID, rowID RowID, cells map[ColumnID]CellValue, expected map[ColumnID]int) (Row, error)
	// ListViews は表のビューだけを Order 順に返す（行は読まない）。表が無ければ ErrNotFound。
	ListViews(ctx context.Context, id TableID) ([]View, error)
	// PutView と DeleteView は、ゴミ箱の表なら ErrInTrash。PutTableMeta も同じ。
	PutView(ctx context.Context, id TableID, v View) error
	DeleteView(ctx context.Context, id TableID, viewID ViewID) error
	// SetTableTrash は t が nil ならゴミ箱から戻す。
	SetTableTrash(ctx context.Context, id TableID, t *TrashMark) error
}
