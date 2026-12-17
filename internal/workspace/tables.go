package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"discord-ai-assistant/internal/workspace/orderkey"
	"github.com/google/uuid"
)

const (
	// defaultColumnName は新しい表が最初に持つ列の名前。
	defaultColumnName = "名前"
	// defaultViewName は新しい表が最初に持つビューの名前。
	defaultViewName = "すべて"
	// initialTableVersion は作成直後の表のメタ情報の version。
	initialTableVersion = 1
	// metaRetryLimit は、メタ情報の書き込みが衝突したときに、最初の 1 回に加えてやり直す最大の回数。
	metaRetryLimit = 3
	// tableViewSeparator は FindViews が表の名前とビューの名前をつなぐ区切り。
	tableViewSeparator = " "
	// reasonInvalidColumnType は、列の型が既知でないときの利用者向けの理由。
	reasonInvalidColumnType = "列の種類が正しくありません"
	// errorMessageUnsupportedColumnChange は未対応の ColumnChange.Kind を渡されたときのエラーの書式。
	errorMessageUnsupportedColumnChange = "未対応の列の変更です: %q"
)

// ListTables はゴミ箱の表を除き、Store が返す順（名前順）に返す。
func (s *Service) ListTables(ctx context.Context) ([]TableSummary, error) {
	metas, err := s.activeTableMetas(ctx)
	if err != nil {
		return nil, err
	}
	summaries := make([]TableSummary, 0, len(metas))
	for _, m := range metas {
		summaries = append(summaries, TableSummary{ID: m.ID, Name: m.Name})
	}
	return summaries, nil
}

// CreateTable は列「名前」（text）1 つと、ビュー「すべて」（grid）1 つを持つ表を作る。
func (s *Service) CreateTable(ctx context.Context, by Actor, name string) (Table, error) {
	viewOrder, err := orderkey.After("")
	if err != nil {
		return Table{}, err
	}
	table := Table{
		ID:      TableID(uuid.NewString()),
		Name:    name,
		Columns: []Column{{ID: ColumnID(uuid.NewString()), Name: defaultColumnName, Type: ColumnText}},
	}
	if err := s.store.PutTableMeta(ctx, table, 0); err != nil {
		return Table{}, err
	}
	view := View{ID: ViewID(uuid.NewString()), Name: defaultViewName, Layout: LayoutGrid, Order: viewOrder}
	if err := s.store.PutView(ctx, table.ID, view); err != nil {
		return Table{}, err
	}
	table.Version = initialTableVersion
	return table, nil
}

// GetTable はゴミ箱の表も、Trash を付けて返す（編集画面でゴミ箱にあることを示すため）。
// 戻した表の行に残った ttl の外し直しは Store.GetTable の責務。
func (s *Service) GetTable(ctx context.Context, id TableID) (TableSnapshot, error) {
	return s.store.GetTable(ctx, id)
}

// RenameTable は表の名前だけを変える。ゴミ箱の表は ErrInTrash。
func (s *Service) RenameTable(ctx context.Context, id TableID, name string) (Table, error) {
	return s.updateTableMeta(ctx, id, func(t Table) (Table, error) {
		t.Name = name
		return t, nil
	})
}

// ChangeColumns は列の追加・更新・削除・並べ替えを行う。
// 列の削除は Columns から外すだけで行のセルは消さない。型の変更は値を変換しない。
//
// 列を追加したときは、表示する列を明示しているビュー（VisibleColumnIDs が空でないもの）の末尾にも新しい列を足す。
// ストアにメタ情報とビューをまとめて書く操作が無い（ビューの数に上限が無く、トランザクションに収まらない）ため、
// メタ情報を先に書き、続けてビューを 1 件ずつ書く。ビューの書き込みが失敗すると、列は追加済みで、そのビューには出ない。
func (s *Service) ChangeColumns(ctx context.Context, id TableID, change ColumnChange) (Table, error) {
	updated, err := s.updateTableMeta(ctx, id, func(t Table) (Table, error) {
		columns, err := applyColumnChange(t.Columns, change)
		if err != nil {
			return Table{}, err
		}
		t.Columns = columns
		return t, nil
	})
	if err != nil || change.Kind != ColumnChangeKindAdd {
		return updated, err
	}
	return updated, s.showColumnInExplicitViews(ctx, id, updated.Columns[len(updated.Columns)-1].ID)
}

// showColumnInExplicitViews は、表示する列を明示しているビューの末尾に列を足す。空のビューは全列を表示するので変えない。
func (s *Service) showColumnInExplicitViews(ctx context.Context, id TableID, column ColumnID) error {
	views, err := s.store.ListViews(ctx, id)
	if err != nil {
		return err
	}
	for _, v := range views {
		if len(v.VisibleColumnIDs) == 0 {
			continue
		}
		v.VisibleColumnIDs = append(append([]ColumnID(nil), v.VisibleColumnIDs...), column)
		if err := s.store.PutView(ctx, id, v); err != nil {
			return err
		}
	}
	return nil
}

// PutView はビューを保存する。ID が空なら採番し、Order が空なら既存のビューの末尾に置く。
// ゴミ箱の表は ErrInTrash。
func (s *Service) PutView(ctx context.Context, id TableID, view View) (View, error) {
	if err := checkOptionalOrder(view.Order); err != nil {
		return View{}, err
	}
	if view.ID == "" {
		view.ID = ViewID(uuid.NewString())
	}
	if view.Order == "" {
		order, err := s.nextViewOrder(ctx, id)
		if err != nil {
			return View{}, err
		}
		view.Order = order
	}
	if err := s.store.PutView(ctx, id, view); err != nil {
		return View{}, err
	}
	return view, nil
}

// DeleteView はビューを消す。ゴミ箱の表は ErrInTrash。
func (s *Service) DeleteView(ctx context.Context, id TableID, viewID ViewID) error {
	return s.store.DeleteView(ctx, id, viewID)
}

// Placements は、ゴミ箱でないページのうち、その表を埋め込んでいるものを Order 順に返す。
func (s *Service) Placements(ctx context.Context, id TableID) ([]PageSummary, error) {
	metas, err := s.activePageMetas(ctx)
	if err != nil {
		return nil, err
	}
	var placed []PageMeta
	for _, m := range metas {
		if embedsTable(m, id) {
			placed = append(placed, m)
		}
	}
	return summarizePages(placed), nil
}

// FindViews は「表の名前 ビューの名前」の部分一致（大文字小文字を区別しない）でビューを探す。
// 表の名前だけに一致したら、その表の最初のビューを返す。
func (s *Service) FindViews(ctx context.Context, namePart string) ([]ViewRef, error) {
	metas, err := s.activeTableMetas(ctx)
	if err != nil {
		return nil, err
	}
	want := normalizeForMatch(namePart)
	var refs []ViewRef
	for _, m := range metas {
		views, err := s.store.ListViews(ctx, m.ID)
		if errors.Is(err, ErrNotFound) {
			continue // 一覧を取ってから読むまでの間に消えた表は飛ばす
		}
		if err != nil {
			return nil, err
		}
		refs = append(refs, matchingViews(m, views, want)...)
	}
	return refs, nil
}

// updateTableMeta はメタ情報を読み、mutate で変更し、version を条件に書く。
// 衝突したら読み直して、最初の 1 回に加えて metaRetryLimit 回までやり直す。
func (s *Service) updateTableMeta(ctx context.Context, id TableID, mutate func(Table) (Table, error)) (Table, error) {
	var lastConflict error
	for attempt := 0; attempt <= metaRetryLimit; attempt++ {
		current, err := s.tableMeta(ctx, id)
		if err != nil {
			return Table{}, err
		}
		updated, err := mutate(current)
		if err != nil {
			return Table{}, err
		}
		err = s.store.PutTableMeta(ctx, updated, current.Version)
		if errors.Is(err, ErrConflict) {
			lastConflict = err
			continue
		}
		if err != nil {
			return Table{}, err
		}
		updated.Version = current.Version + 1
		return updated, nil
	}
	return Table{}, lastConflict
}

// tableMeta は行とビューを読まずに、ゴミ箱の表も含めて表のメタ情報を返す。
func (s *Service) tableMeta(ctx context.Context, id TableID) (Table, error) {
	return s.store.GetTableMeta(ctx, id)
}

func (s *Service) activeTableMetas(ctx context.Context) ([]Table, error) {
	metas, err := s.store.ListTableMetas(ctx)
	if err != nil {
		return nil, err
	}
	active := make([]Table, 0, len(metas))
	for _, m := range metas {
		if m.Trash == nil {
			active = append(active, m)
		}
	}
	return active, nil
}

func (s *Service) nextViewOrder(ctx context.Context, id TableID) (string, error) {
	views, err := s.store.ListViews(ctx, id)
	if err != nil {
		return "", err
	}
	last := ""
	for _, v := range views {
		if v.Order > last {
			last = v.Order
		}
	}
	return orderkey.After(last)
}

func embedsTable(m PageMeta, id TableID) bool {
	for _, embedded := range m.EmbeddedTableIDs {
		if embedded == id {
			return true
		}
	}
	return false
}

// matchingViews は want（小文字）に一致する表のビューを返す。
func matchingViews(table Table, views []View, want string) []ViewRef {
	if strings.Contains(normalizeForMatch(table.Name), want) {
		if len(views) == 0 {
			return nil
		}
		return []ViewRef{newViewRef(table, views[0])}
	}
	var refs []ViewRef
	for _, v := range views {
		full := normalizeForMatch(table.Name + tableViewSeparator + v.Name)
		if strings.Contains(full, want) {
			refs = append(refs, newViewRef(table, v))
		}
	}
	return refs
}

func newViewRef(table Table, v View) ViewRef {
	return ViewRef{TableID: table.ID, TableName: table.Name, ViewID: v.ID, ViewName: v.Name}
}

func applyColumnChange(columns []Column, change ColumnChange) ([]Column, error) {
	switch change.Kind {
	case ColumnChangeKindAdd:
		if err := checkColumnType(change.Column.Type); err != nil {
			return nil, err
		}
		return addColumn(columns, change.Column), nil
	case ColumnChangeKindUpdate:
		if err := checkColumnType(change.Column.Type); err != nil {
			return nil, err
		}
		return updateColumn(columns, change.Column)
	case ColumnChangeKindDelete:
		return deleteColumn(columns, change.ColumnID)
	case ColumnChangeKindReorder:
		return reorderColumns(columns, change.Order)
	}
	return nil, fmt.Errorf(errorMessageUnsupportedColumnChange, change.Kind)
}

// checkColumnType は、列の型が定義済みの型のどれかであることを調べる。
func checkColumnType(t ColumnType) error {
	switch t {
	case ColumnText, ColumnSelect, ColumnMultiSelect, ColumnDate, ColumnPerson, ColumnLink:
		return nil
	}
	return invalid(reasonInvalidColumnType)
}

// addColumn は ID が空なら採番して、列を末尾に加える。
func addColumn(columns []Column, added Column) []Column {
	if added.ID == "" {
		added.ID = ColumnID(uuid.NewString())
	}
	return append(append([]Column(nil), columns...), added)
}

func updateColumn(columns []Column, updated Column) ([]Column, error) {
	index := columnIndex(columns, updated.ID)
	if index < 0 {
		return nil, ErrNotFound
	}
	result := append([]Column(nil), columns...)
	result[index] = updated
	return result, nil
}

func deleteColumn(columns []Column, id ColumnID) ([]Column, error) {
	index := columnIndex(columns, id)
	if index < 0 {
		return nil, ErrNotFound
	}
	result := append(make([]Column, 0, len(columns)), columns[:index]...)
	return append(result, columns[index+1:]...), nil
}

// reorderColumns は order の順に並べ、order にない列は元の順で末尾に置く。
func reorderColumns(columns []Column, order []ColumnID) ([]Column, error) {
	placed := make(map[ColumnID]bool, len(order))
	result := make([]Column, 0, len(columns))
	for _, id := range order {
		index := columnIndex(columns, id)
		if index < 0 {
			return nil, ErrNotFound
		}
		if placed[id] {
			continue
		}
		placed[id] = true
		result = append(result, columns[index])
	}
	for _, c := range columns {
		if !placed[c.ID] {
			result = append(result, c)
		}
	}
	return result, nil
}

func columnIndex(columns []Column, id ColumnID) int {
	for i, c := range columns {
		if c.ID == id {
			return i
		}
	}
	return -1
}
