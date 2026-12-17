// Package workspacetest は workspace.Store のインメモリ実装を置く。
package workspacetest

import (
	"context"
	"sort"
	"sync"

	"discord-ai-assistant/internal/workspace"
)

// MemoryStore は DynamoDB 実装と同じ条件付き書き込みの規則を持つ workspace.Store のインメモリ実装。
type MemoryStore struct {
	mu     sync.Mutex
	pages  map[workspace.PageID]workspace.Page
	tables map[workspace.TableID]*memoryTable

	conflictNextPutTableMeta bool
}

type memoryTable struct {
	meta  workspace.Table
	rows  map[workspace.RowID]workspace.Row
	views map[workspace.ViewID]workspace.View
}

var _ workspace.Store = (*MemoryStore)(nil)

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		pages:  map[workspace.PageID]workspace.Page{},
		tables: map[workspace.TableID]*memoryTable{},
	}
}

// ConflictNextPutTableMeta は、次の PutTableMeta を 1 回だけ衝突させる。
// 別の人が先に書いた状態（保存済みの version が進んだ状態）を再現し、*workspace.ConflictError を返させる。
func (s *MemoryStore) ConflictNextPutTableMeta() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conflictNextPutTableMeta = true
}

func (s *MemoryStore) ListPageMetas(ctx context.Context) ([]workspace.PageMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	metas := make([]workspace.PageMeta, 0, len(s.pages))
	for _, p := range s.pages {
		metas = append(metas, p.PageMeta)
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].Order < metas[j].Order })
	return metas, nil
}

func (s *MemoryStore) GetPage(ctx context.Context, id workspace.PageID) (workspace.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pages[id]
	if !ok {
		return workspace.Page{}, workspace.ErrNotFound
	}
	return p, nil
}

func (s *MemoryStore) CreatePage(ctx context.Context, p workspace.Page) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.pages[p.ID]; exists {
		return workspace.ErrConflict
	}
	s.pages[p.ID] = p
	return nil
}

func (s *MemoryStore) UpdatePageContent(ctx context.Context, id workspace.PageID, c workspace.PageContent, expectedVersion int) (workspace.Page, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pages[id]
	if !ok {
		return workspace.Page{}, workspace.ErrNotFound
	}
	if p.Version != expectedVersion {
		return workspace.Page{}, &workspace.ConflictError{Latest: p}
	}
	if p.Trash != nil {
		return workspace.Page{}, workspace.ErrInTrash
	}
	p.Title = c.Title
	p.Content = c.Content
	p.EmbeddedTableIDs = c.EmbeddedTableIDs
	p.Version++
	s.pages[id] = p
	return p, nil
}

func (s *MemoryStore) UpdatePageOrder(ctx context.Context, id workspace.PageID, order string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pages[id]
	if !ok {
		return workspace.ErrNotFound
	}
	p.Order = order
	s.pages[id] = p
	return nil
}

func (s *MemoryStore) SetPageTrash(ctx context.Context, id workspace.PageID, t *workspace.TrashMark) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pages[id]
	if !ok {
		return workspace.ErrNotFound
	}
	p.Trash = t
	s.pages[id] = p
	return nil
}

func (s *MemoryStore) ListTableMetas(ctx context.Context) ([]workspace.Table, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	metas := make([]workspace.Table, 0, len(s.tables))
	for _, t := range s.tables {
		metas = append(metas, workspace.Table{ID: t.meta.ID, Name: t.meta.Name, Trash: t.meta.Trash})
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].Name < metas[j].Name })
	return metas, nil
}

func (s *MemoryStore) GetTableMeta(ctx context.Context, id workspace.TableID) (workspace.Table, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return workspace.Table{}, workspace.ErrNotFound
	}
	return t.meta, nil
}

func (s *MemoryStore) GetTable(ctx context.Context, id workspace.TableID) (workspace.TableSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return workspace.TableSnapshot{}, workspace.ErrNotFound
	}
	rows := make([]workspace.Row, 0, len(t.rows))
	for _, r := range t.rows {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Order != rows[j].Order {
			return rows[i].Order < rows[j].Order
		}
		return rows[i].ID < rows[j].ID
	})
	views := make([]workspace.View, 0, len(t.views))
	for _, v := range t.views {
		views = append(views, v)
	}
	sortViews(views)
	return workspace.TableSnapshot{Table: t.meta, Rows: rows, Views: views}, nil
}

func (s *MemoryStore) ListViews(ctx context.Context, id workspace.TableID) ([]workspace.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return nil, workspace.ErrNotFound
	}
	views := make([]workspace.View, 0, len(t.views))
	for _, v := range t.views {
		views = append(views, v)
	}
	sortViews(views)
	return views, nil
}

func (s *MemoryStore) PutTableMeta(ctx context.Context, t workspace.Table, expectedVersion int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, exists := s.tables[t.ID]
	if !exists {
		if expectedVersion != 0 {
			return workspace.ErrConflict
		}
		t.Version = expectedVersion + 1
		t.RowCount = 0
		t.Trash = nil
		s.tables[t.ID] = &memoryTable{
			meta:  t,
			rows:  map[workspace.RowID]workspace.Row{},
			views: map[workspace.ViewID]workspace.View{},
		}
		return nil
	}
	if s.conflictNextPutTableMeta {
		s.conflictNextPutTableMeta = false
		current.meta.Version++
		return &workspace.ConflictError{}
	}
	if current.meta.Version != expectedVersion {
		return workspace.ErrConflict
	}
	if current.meta.Trash != nil {
		return workspace.ErrInTrash
	}
	t.Version = expectedVersion + 1
	t.RowCount = current.meta.RowCount
	t.Trash = current.meta.Trash
	current.meta = t
	return nil
}

func (s *MemoryStore) InsertRow(ctx context.Context, id workspace.TableID, r workspace.Row, rowLimit int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return workspace.ErrNotFound
	}
	if t.meta.Trash != nil {
		return workspace.ErrInTrash
	}
	if t.meta.RowCount >= rowLimit {
		return workspace.ErrRowLimit
	}
	if _, exists := t.rows[r.ID]; exists {
		return workspace.ErrConflict
	}
	t.rows[r.ID] = r
	t.meta.RowCount++
	return nil
}

func (s *MemoryStore) DeleteRow(ctx context.Context, id workspace.TableID, rowID workspace.RowID) (workspace.Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return workspace.Row{}, workspace.ErrNotFound
	}
	r, ok := t.rows[rowID]
	if !ok {
		return workspace.Row{}, workspace.ErrNotFound
	}
	delete(t.rows, rowID)
	t.meta.RowCount--
	return r, nil
}

func (s *MemoryStore) UpdateCell(ctx context.Context, id workspace.TableID, rowID workspace.RowID, colID workspace.ColumnID, v workspace.CellValue, baseVersion int) (workspace.Cell, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.findRow(id, rowID)
	if err != nil {
		return workspace.Cell{}, err
	}
	current := r.Cells[colID] // 存在しないセルは version 0
	if current.Version != baseVersion {
		return workspace.Cell{}, &workspace.CellConflictError{Latest: current}
	}
	updated := workspace.Cell{Value: v, Version: baseVersion + 1}
	s.tables[id].rows[rowID] = withCells(r, map[workspace.ColumnID]workspace.Cell{colID: updated})
	return updated, nil
}

func (s *MemoryStore) UpdateRowIfUnchanged(ctx context.Context, id workspace.TableID, rowID workspace.RowID, cells map[workspace.ColumnID]workspace.CellValue, expected map[workspace.ColumnID]int) (workspace.Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.findRow(id, rowID)
	if err != nil {
		return workspace.Row{}, err
	}
	if !matchesExpected(r, cells, expected) {
		return workspace.Row{}, workspace.ErrConflict
	}
	updates := make(map[workspace.ColumnID]workspace.Cell, len(cells))
	for colID, v := range cells {
		updates[colID] = workspace.Cell{Value: v, Version: r.Cells[colID].Version + 1}
	}
	updated := withCells(r, updates)
	s.tables[id].rows[rowID] = updated
	return updated, nil
}

func (s *MemoryStore) PutView(ctx context.Context, id workspace.TableID, v workspace.View) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return workspace.ErrNotFound
	}
	if t.meta.Trash != nil {
		return workspace.ErrInTrash
	}
	t.views[v.ID] = v
	return nil
}

func (s *MemoryStore) DeleteView(ctx context.Context, id workspace.TableID, viewID workspace.ViewID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return workspace.ErrNotFound
	}
	if t.meta.Trash != nil {
		return workspace.ErrInTrash
	}
	delete(t.views, viewID)
	return nil
}

func (s *MemoryStore) SetTableTrash(ctx context.Context, id workspace.TableID, mark *workspace.TrashMark) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tables[id]
	if !ok {
		return workspace.ErrNotFound
	}
	t.meta.Trash = mark
	return nil
}

// findRow は s.mu を持った状態で呼ぶ。
func (s *MemoryStore) findRow(id workspace.TableID, rowID workspace.RowID) (workspace.Row, error) {
	t, ok := s.tables[id]
	if !ok {
		return workspace.Row{}, workspace.ErrNotFound
	}
	r, ok := t.rows[rowID]
	if !ok {
		return workspace.Row{}, workspace.ErrNotFound
	}
	return r, nil
}

// matchesExpected は、expected のセルの version が一致し、
// expected にないセルの書き込み先がまだ存在しないことを調べる。
func matchesExpected(r workspace.Row, cells map[workspace.ColumnID]workspace.CellValue, expected map[workspace.ColumnID]int) bool {
	for colID, version := range expected {
		cell, exists := r.Cells[colID]
		if !exists || cell.Version != version {
			return false
		}
	}
	for colID := range cells {
		if _, recorded := expected[colID]; recorded {
			continue
		}
		if _, exists := r.Cells[colID]; exists {
			return false
		}
	}
	return true
}

// withCells は r のセルを書き換えた、別のマップを持つ行を返す。
func withCells(r workspace.Row, updates map[workspace.ColumnID]workspace.Cell) workspace.Row {
	cells := make(map[workspace.ColumnID]workspace.Cell, len(r.Cells)+len(updates))
	for colID, c := range r.Cells {
		cells[colID] = c
	}
	for colID, c := range updates {
		cells[colID] = c
	}
	r.Cells = cells
	return r
}

// sortViews は DynamoStore に合わせて (Order, ID) 順に並べる。
func sortViews(views []workspace.View) {
	sort.Slice(views, func(i, j int) bool {
		if views[i].Order != views[j].Order {
			return views[i].Order < views[j].Order
		}
		return views[i].ID < views[j].ID
	})
}
