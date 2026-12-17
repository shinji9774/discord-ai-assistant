package workspace

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"discord-ai-assistant/internal/workspace/orderkey"
	"github.com/google/uuid"
)

const (
	// initialCellVersion は行を作ったときの、セルの version。
	initialCellVersion = 1
	// reasonFormatTooManyCellChanges は、セル変更の数が上限を超えたときの利用者向けの理由。
	reasonFormatTooManyCellChanges = "一度に変更できるセルは %d 件までです"
	// reasonUnknownColumn は、表にない列のセルを書こうとしたときの利用者向けの理由。
	reasonUnknownColumn = "列が見つかりません"
	// reasonRowDeleted は、書き込もうとした行が既に無いときの利用者向けの理由。
	reasonRowDeleted = "この行は削除されています"
)

// AddRow は行を加える。ID が空なら採番し、Order が空なら最後の行の後ろに置く。
// ゴミ箱の表は ErrInTrash、行数が MaxRows に達していれば ErrRowLimit。
func (s *Service) AddRow(ctx context.Context, id TableID, row NewRow) (Row, error) {
	if err := checkOptionalOrder(row.Order); err != nil {
		return Row{}, err
	}
	table, err := s.writableTableMeta(ctx, id)
	if err != nil {
		return Row{}, err
	}
	table, err = s.addNewOptions(ctx, id, table, cellsAsChanges(row.Cells))
	if err != nil {
		return Row{}, err
	}
	cells, err := normalizeCells(table.Columns, row.Cells)
	if err != nil {
		return Row{}, err
	}
	added := Row{ID: row.ID, Order: row.Order, Cells: newCells(cells)}
	if added.ID == "" {
		added.ID = RowID(uuid.NewString())
	}
	if added.Order == "" {
		added.Order, err = s.nextRowOrder(ctx, id)
		if err != nil {
			return Row{}, err
		}
	}
	if err := s.store.InsertRow(ctx, id, added, MaxRows); err != nil {
		return Row{}, err
	}
	return added, nil
}

// DeleteRow は行を消して、消す前の行を返す。ゴミ箱の表は ErrInTrash。
func (s *Service) DeleteRow(ctx context.Context, id TableID, rowID RowID) (Row, error) {
	if _, err := s.writableTableMeta(ctx, id); err != nil {
		return Row{}, err
	}
	return s.store.DeleteRow(ctx, id, rowID)
}

// ChangeCells はセルごとに version を条件に書く。値が不正なセルは CellInvalid、
// 他の人と衝突したセルは CellConflict（最新のセルを付ける）にして、残りのセルは書き続ける。
// 新しい選択肢は、どのセルも書く前に 1 回だけ列に加える。Columns には変更後の列を返す。
func (s *Service) ChangeCells(ctx context.Context, id TableID, changes []CellChange) (CellChangeOutcome, error) {
	if len(changes) > MaxCellChanges {
		return CellChangeOutcome{}, invalid(fmt.Sprintf(reasonFormatTooManyCellChanges, MaxCellChanges))
	}
	table, err := s.writableTableMeta(ctx, id)
	if err != nil {
		return CellChangeOutcome{}, err
	}
	table, err = s.addNewOptions(ctx, id, table, changes)
	if err != nil {
		return CellChangeOutcome{}, err
	}
	results := make([]CellResult, 0, len(changes))
	for _, c := range changes {
		result, err := s.changeCell(ctx, id, table.Columns, c)
		if err != nil {
			return CellChangeOutcome{}, err
		}
		results = append(results, result)
	}
	return CellChangeOutcome{Results: results, Columns: table.Columns}, nil
}

// UpdateRowIfUnchanged は、expected に挙げたセルの version が一致し、
// expected にないセルがまだ存在しないときだけ、cells を書く。不一致は ErrConflict。
func (s *Service) UpdateRowIfUnchanged(ctx context.Context, id TableID, rowID RowID, cells map[ColumnID]CellValue, expected map[ColumnID]int) (Row, error) {
	table, err := s.writableTableMeta(ctx, id)
	if err != nil {
		return Row{}, err
	}
	table, err = s.addNewOptions(ctx, id, table, cellsAsChanges(cells))
	if err != nil {
		return Row{}, err
	}
	normalized, err := normalizeCells(table.Columns, cells)
	if err != nil {
		return Row{}, err
	}
	return s.store.UpdateRowIfUnchanged(ctx, id, rowID, normalized, expected)
}

// changeCell は 1 つのセルを書き、結果を返す。値の不正と衝突は結果で返し、それ以外の失敗はエラーで返す。
func (s *Service) changeCell(ctx context.Context, id TableID, columns []Column, c CellChange) (CellResult, error) {
	result := CellResult{RowID: c.RowID, ColumnID: c.ColumnID}
	index := columnIndex(columns, c.ColumnID)
	if index < 0 {
		result.Status = CellInvalid
		result.Message = reasonUnknownColumn
		return result, nil
	}
	value, _, err := NormalizeValue(columns[index], c.Value)
	var invalidValue *InvalidValueError
	if errors.As(err, &invalidValue) {
		result.Status = CellInvalid
		result.Message = invalidValue.Reason
		return result, nil
	}
	if err != nil {
		return CellResult{}, err
	}
	cell, err := s.store.UpdateCell(ctx, id, c.RowID, c.ColumnID, value, c.BaseVersion)
	// 表の存在は呼び出し元（ChangeCells）が確かめ済みなので、ここでの ErrNotFound は行が無いことだけを表す。
	if errors.Is(err, ErrNotFound) {
		result.Status = CellInvalid
		result.Message = reasonRowDeleted
		return result, nil
	}
	var conflict *CellConflictError
	if errors.As(err, &conflict) {
		result.Status = CellConflict
		result.Cell = conflict.Latest
		return result, nil
	}
	if err != nil {
		return CellResult{}, err
	}
	result.Status = CellOK
	result.Cell = cell
	return result, nil
}

// writableTableMeta は書き込み先の表のメタ情報を返す。ゴミ箱の表は ErrInTrash。
// 行への書き込みにはメタ情報を条件にできない Store があるため、Service が拒む。
func (s *Service) writableTableMeta(ctx context.Context, id TableID) (Table, error) {
	table, err := s.tableMeta(ctx, id)
	if err != nil {
		return Table{}, err
	}
	if table.Trash != nil {
		return Table{}, ErrInTrash
	}
	return table, nil
}

// nextRowOrder は表の最後の行の後ろの Order を返す。Store に最後の行だけを読む手段がないため、
// 行を並べて返す GetTable から求める（1 表は最大 MaxRows 行）。
func (s *Service) nextRowOrder(ctx context.Context, id TableID) (string, error) {
	snapshot, err := s.store.GetTable(ctx, id)
	if err != nil {
		return "", err
	}
	last := ""
	if len(snapshot.Rows) > 0 {
		last = snapshot.Rows[len(snapshot.Rows)-1].Order
	}
	return orderkey.After(last)
}

// addNewOptions は changes の値に含まれる新しいラベルを、書き込みの前に 1 回だけ列に加える。
// 加える選択肢が無ければメタ情報を書かず（version を進めず）、table をそのまま返す。
func (s *Service) addNewOptions(ctx context.Context, id TableID, table Table, changes []CellChange) (Table, error) {
	if _, added := withNewOptions(table.Columns, changes); !added {
		return table, nil
	}
	return s.updateTableMeta(ctx, id, func(t Table) (Table, error) {
		t.Columns, _ = withNewOptions(t.Columns, changes)
		return t, nil
	})
}

// cellsAsChanges は、列 ID の順に cells を CellChange の並びにする（選択肢の追加に渡すため）。
func cellsAsChanges(cells map[ColumnID]CellValue) []CellChange {
	changes := make([]CellChange, 0, len(cells))
	for _, colID := range sortedColumnIDs(cells) {
		changes = append(changes, CellChange{ColumnID: colID, Value: cells[colID]})
	}
	return changes
}

// sortedColumnIDs は、結果が実行ごとに変わらないよう、cells の列 ID を並べて返す。
func sortedColumnIDs(cells map[ColumnID]CellValue) []ColumnID {
	ids := make([]ColumnID, 0, len(cells))
	for colID := range cells {
		ids = append(ids, colID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// withNewOptions は changes の値に含まれる新しいラベルを、順に色を割り当てて各列に加えた列を返す。
// 加えた選択肢があれば added が true。値が不正なセルや、表にない列のセルは読み飛ばす。
func withNewOptions(columns []Column, changes []CellChange) (result []Column, added bool) {
	result = append([]Column(nil), columns...)
	for _, c := range changes {
		index := columnIndex(result, c.ColumnID)
		if index < 0 {
			continue
		}
		_, newOptions, err := NormalizeValue(result[index], c.Value)
		if err != nil || len(newOptions) == 0 {
			continue
		}
		result[index].Options = append(append([]SelectOption(nil), result[index].Options...), newOptions...)
		added = true
	}
	return result, added
}

// normalizeCells は列の型に合わせて各セルの値を正規化する。表にない列は *InvalidValueError。複数ある場合に理由が変わらないよう、列 ID の順に処理する。
func normalizeCells(columns []Column, cells map[ColumnID]CellValue) (map[ColumnID]CellValue, error) {
	normalized := make(map[ColumnID]CellValue, len(cells))
	for _, colID := range sortedColumnIDs(cells) {
		index := columnIndex(columns, colID)
		if index < 0 {
			return nil, invalid(reasonUnknownColumn)
		}
		value, _, err := NormalizeValue(columns[index], cells[colID])
		if err != nil {
			return nil, err
		}
		normalized[colID] = value
	}
	return normalized, nil
}

// newCells は、新しい行のセルの値に初期の version を付ける。
func newCells(values map[ColumnID]CellValue) map[ColumnID]Cell {
	cells := make(map[ColumnID]Cell, len(values))
	for colID, v := range values {
		cells[colID] = Cell{Value: v, Version: initialCellVersion}
	}
	return cells
}
