package workspace

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// 非公開の純粋関数を、外部テストパッケージから検証するための公開名。
type WriteExpression = writeExpression

var (
	BuildPageContentUpdate = buildPageContentUpdate
	BuildRowUpdate         = buildRowUpdate
	BuildCellUpdate        = buildCellUpdate
	BuildRowCondition      = buildRowCondition
	BuildRowDeleteGuard    = buildRowDeleteGuard
	RetryDeleteRow         = retryDeleteRow
	BuildRowInsertCounter  = buildRowInsertCounter
	BuildTrashSet          = buildTrashSet
	InsertRowFailure       = insertRowFailure
	DeleteRowFailure       = deleteRowFailure
)

// 失敗時の項目（ALL_OLD）を、ドメインの値から作る。nil は「項目が無い」を表す。
func PageUpdateFailure(old *Page, expectedVersion int) error {
	return pageUpdateFailure(itemOf(old, pageToItem), expectedVersion)
}

func TableMetaUpdateFailure(old *Table, expectedVersion int) error {
	if old == nil {
		return tableMetaUpdateFailure(nil, expectedVersion)
	}
	oldItem, err := tableToItem(*old)
	if err != nil {
		return err
	}
	return tableMetaUpdateFailure(oldItem, expectedVersion)
}

func RowToItem(id TableID, r Row) map[string]types.AttributeValue { return rowToItem(id, r) }

// TableCancelReasonItem は TransactWriteItems の取り消し理由に載る、メタ情報の項目を作る。
func TableCancelReasonItem(tb testing.TB, t Table) map[string]types.AttributeValue {
	tb.Helper()
	it, err := tableToItem(t)
	if err != nil {
		tb.Fatalf("tableToItem: %v", err)
	}
	return it
}

func itemOf[T any](v *T, toItem func(T) item) item {
	if v == nil {
		return nil
	}
	return toItem(*v)
}

func RoundTripPage(p Page) (Page, error) { return pageFromItem(pageToItem(p)) }
func RoundTripTable(t Table) (Table, error) {
	it, err := tableToItem(t)
	if err != nil {
		return Table{}, err
	}
	return tableFromItem(it)
}
func RoundTripRow(id TableID, r Row) (Row, error) {
	return rowFromItem(rowToItem(id, r))
}
func RoundTripView(id TableID, v View) (View, error) {
	it, err := viewToItem(id, v)
	if err != nil {
		return View{}, err
	}
	return viewFromItem(it)
}

// ViewItem は View を保存形式の項目にする。
func ViewItem(tb testing.TB, id TableID, v View) map[string]types.AttributeValue {
	tb.Helper()
	it, err := viewToItem(id, v)
	if err != nil {
		tb.Fatalf("viewToItem: %v", err)
	}
	return it
}
