package workspace

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func rowKey(id TableID, rowID RowID) item {
	return item{attrPK: stringAttr(tableKey(id)), attrSK: stringAttr(rowSortKey(rowID))}
}

// InsertRow は行の Put（まだ無いこと）と、メタ情報の rowCount の加算（ゴミ箱でなく、rowLimit 未満）を、1 つのトランザクションで行う。
func (s *DynamoStore) InsertRow(ctx context.Context, id TableID, r Row, rowLimit int) error {
	err := s.transact(ctx,
		s.transactPut(rowToItem(id, r), buildRowAbsentCondition()),
		s.transactUpdate(metaKey(tableKey(id)), buildRowInsertCounter(rowLimit)),
	)
	return insertRowFailure(err, rowLimit)
}

// insertRowFailure は取り消された InsertRow の理由を、次の順で決める。
// メタ情報が無ければ ErrNotFound、ゴミ箱なら ErrInTrash、rowCount が rowLimit 以上なら ErrRowLimit、行が既にあれば ErrConflict。
func insertRowFailure(err error, rowLimit int) error {
	reasons, canceled := cancellationReasons(err)
	if !canceled {
		return wrapDynamoError("InsertRow", err)
	}
	const (
		rowPut     = 0
		metaUpdate = 1
	)
	if conditionFailedAt(reasons, metaUpdate) {
		if failure := metaInsertFailure(reasons[metaUpdate].Item, rowLimit); failure != nil {
			return failure
		}
	}
	if conditionFailedAt(reasons, rowPut) {
		return ErrConflict
	}
	return fmt.Errorf(errorMessageUnexpectedCancel, err)
}

// metaInsertFailure は、メタ情報の条件が失敗したときの項目 old から、失敗の理由を決める。決められなければ nil。
func metaInsertFailure(old item, rowLimit int) error {
	if len(old) == 0 {
		return ErrNotFound
	}
	table, err := tableFromItem(old)
	if err != nil {
		return err
	}
	if table.Trash != nil {
		return ErrInTrash
	}
	if table.RowCount >= rowLimit {
		return ErrRowLimit
	}
	return nil
}

// DeleteRow は行を読み、読んだ時点から変わっていないことを条件に、行の Delete と rowCount の減算を 1 つのトランザクションで行う。
// 読んだ後に行が変わったら読み直す。deleteRowAttempts 回で消せなければ ErrConflict。
func (s *DynamoStore) DeleteRow(ctx context.Context, id TableID, rowID RowID) (Row, error) {
	read := func() (Row, error) { return s.readRow(ctx, id, rowID) }
	remove := func(row Row) error {
		return s.transact(ctx,
			s.transactDelete(rowKey(id, rowID), buildRowDeleteGuard(row)),
			s.transactUpdate(metaKey(tableKey(id)), buildRowDeleteCounter()),
		)
	}
	return retryDeleteRow(deleteRowAttempts, read, remove)
}

// retryDeleteRow は read で行を読み、remove で消す。remove が「読んだ後に行が変わった」で失敗したら、読み直して最大 attempts 回まで繰り返す。
// 使い切ったら ErrConflict。read の失敗（行が無ければ ErrNotFound）と、やり直せない失敗はそのまま返す。
func retryDeleteRow(attempts int, read func() (Row, error), remove func(Row) error) (Row, error) {
	for attempt := 0; attempt < attempts; attempt++ {
		row, err := read()
		if err != nil {
			return Row{}, err
		}
		err = remove(row)
		if err == nil {
			return row, nil
		}
		retry, failure := deleteRowFailure(err)
		if !retry {
			return Row{}, failure
		}
	}
	return Row{}, ErrConflict
}

// deleteRowFailure は取り消された DeleteRow の理由を決める。
// 行が無ければ ErrNotFound、行が読んだ時点から変わっていれば retry（やり直し）。
func deleteRowFailure(err error) (retry bool, failure error) {
	const rowDelete = 0
	reasons, canceled := cancellationReasons(err)
	if !canceled || !conditionFailedAt(reasons, rowDelete) {
		return false, wrapDynamoError("DeleteRow", err)
	}
	if len(reasons[rowDelete].Item) == 0 {
		return false, ErrNotFound
	}
	return true, nil
}

// readRow は行を強い整合性で読む。無ければ ErrNotFound。
func (s *DynamoStore) readRow(ctx context.Context, id TableID, rowID RowID) (Row, error) {
	it, err := s.getItem(ctx, rowKey(id, rowID))
	if err != nil {
		return Row{}, err
	}
	if len(it) == 0 {
		return Row{}, ErrNotFound
	}
	return rowFromItem(it)
}

func (s *DynamoStore) UpdateCell(ctx context.Context, id TableID, rowID RowID, colID ColumnID, v CellValue, baseVersion int) (Cell, error) {
	_, err := s.client.UpdateItem(ctx, s.updateInput(rowKey(id, rowID), buildCellUpdate(colID, v, baseVersion)))
	if old, failed := failedItem(err); failed {
		return Cell{}, cellUpdateFailure(old, colID)
	}
	if err != nil {
		return Cell{}, wrapDynamoError("UpdateCell", err)
	}
	return Cell{Value: v, Version: baseVersion + 1}, nil
}

// cellUpdateFailure は、行が無ければ ErrNotFound、あれば最新のセル（無ければ version 0）を持つ *CellConflictError にする。
func cellUpdateFailure(old item, colID ColumnID) error {
	if len(old) == 0 {
		return ErrNotFound
	}
	row, err := rowFromItem(old)
	if err != nil {
		return err
	}
	return &CellConflictError{Latest: row.Cells[colID]}
}

// UpdateRowIfUnchanged は cells が空なら、更新せずに条件だけを確かめて、いまの行を返す。
func (s *DynamoStore) UpdateRowIfUnchanged(ctx context.Context, id TableID, rowID RowID, cells map[ColumnID]CellValue, expected map[ColumnID]int) (Row, error) {
	if len(cells) == 0 {
		return s.checkRowUnchanged(ctx, id, rowID, buildRowCondition(expected))
	}
	input := s.updateInput(rowKey(id, rowID), buildRowUpdate(cells, expected))
	input.ReturnValues = types.ReturnValueAllNew
	out, err := s.client.UpdateItem(ctx, input)
	if old, failed := failedItem(err); failed {
		return Row{}, rowUpdateFailure(old)
	}
	if err != nil {
		return Row{}, wrapDynamoError("UpdateRowIfUnchanged", err)
	}
	return rowFromItem(out.Attributes)
}

// checkRowUnchanged は条件の確認だけのトランザクションで条件を確かめてから、行を読んで返す。
func (s *DynamoStore) checkRowUnchanged(ctx context.Context, id TableID, rowID RowID, cond writeExpression) (Row, error) {
	const rowCheck = 0
	err := s.transact(ctx, s.transactCheck(rowKey(id, rowID), cond))
	if reasons, canceled := cancellationReasons(err); canceled && conditionFailedAt(reasons, rowCheck) {
		return Row{}, rowUpdateFailure(reasons[rowCheck].Item)
	}
	if err != nil {
		return Row{}, wrapDynamoError("UpdateRowIfUnchanged", err)
	}
	return s.readRow(ctx, id, rowID)
}

func rowUpdateFailure(old item) error {
	if len(old) == 0 {
		return ErrNotFound
	}
	return ErrConflict
}
