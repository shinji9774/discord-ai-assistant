package workspace

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

const (
	// projectionKeys は行とビューの PK と SK だけを読む射影。
	projectionKeys = "#pk, #sk"
	// initialTableRowCount は作成直後の表の行数。
	initialTableRowCount = 0
)

// ListTableMetas は GSI1 の射影から、ID、Name、Trash だけを持つ Table を name 順に返す。
// Columns、RowCount、Version は GSI1 に含めない（design.md の物理モデル）ため、空になる。
func (s *DynamoStore) ListTableMetas(ctx context.Context) ([]Table, error) {
	items, err := s.queryIndex(ctx, buildPartitionCondition(attrGSI1PK, gsi1TablePartition))
	if err != nil {
		return nil, err
	}
	metas := make([]Table, 0, len(items))
	for _, it := range items {
		meta, err := tableSummaryFromItem(it)
		if err != nil {
			return nil, err
		}
		metas = append(metas, meta)
	}
	return metas, nil
}

// GetTableMeta はメタ情報の項目を強い整合性の GetItem で読む。
func (s *DynamoStore) GetTableMeta(ctx context.Context, id TableID) (Table, error) {
	it, err := s.getItem(ctx, metaKey(tableKey(id)))
	if err != nil {
		return Table{}, err
	}
	if len(it) == 0 {
		return Table{}, ErrNotFound
	}
	return tableFromItem(it)
}

// GetTable は PK への Query 1 回で、メタ情報、行、ビューを読む。
// メタ情報にゴミ箱の印が無いとき、行とビューに残った ttl は外し直す（戻す操作の途中の失敗の回収）。
// 返す行とビューは ttl を持たない。
func (s *DynamoStore) GetTable(ctx context.Context, id TableID) (TableSnapshot, error) {
	items, err := s.queryItems(ctx, buildPartitionCondition(attrPK, tableKey(id)), "")
	if err != nil {
		return TableSnapshot{}, err
	}
	snapshot, leftoverTTLKeys, err := decodeTableItems(items)
	if err != nil {
		return TableSnapshot{}, err
	}
	if snapshot.Table.Trash != nil || len(leftoverTTLKeys) == 0 {
		return snapshot, nil
	}
	if err := s.clearTTLs(ctx, leftoverTTLKeys); err != nil {
		return TableSnapshot{}, err
	}
	return snapshot, nil
}

// decodeTableItems は、表の PK の項目を TableSnapshot にする。
// 表が無ければ ErrNotFound。ゴミ箱でなければ外すべき ttl を持つ行とビューのキーも返す。
func decodeTableItems(items []item) (TableSnapshot, []item, error) {
	var (
		snapshot TableSnapshot
		found    bool
		withTTL  []item
	)
	for _, it := range items {
		sk := (&itemReader{item: it}).str(attrSK)
		if _, hasTTL := it[attrTTL]; hasTTL && sk != sortKeyMeta {
			withTTL = append(withTTL, item{attrPK: it[attrPK], attrSK: it[attrSK]})
		}
		switch {
		case sk == sortKeyMeta:
			table, err := tableFromItem(it)
			if err != nil {
				return TableSnapshot{}, nil, err
			}
			snapshot.Table, found = table, true
		case strings.HasPrefix(sk, prefixRow):
			row, err := rowFromItem(it)
			if err != nil {
				return TableSnapshot{}, nil, err
			}
			snapshot.Rows = append(snapshot.Rows, row)
		case strings.HasPrefix(sk, prefixView):
			view, err := viewFromItem(it)
			if err != nil {
				return TableSnapshot{}, nil, err
			}
			snapshot.Views = append(snapshot.Views, view)
		}
	}
	if !found {
		return TableSnapshot{}, nil, ErrNotFound
	}
	snapshot.Rows = sortedByOrder(snapshot.Rows, func(r Row) (string, string) { return r.Order, string(r.ID) })
	snapshot.Views = sortedByOrder(snapshot.Views, func(v View) (string, string) { return v.Order, string(v.ID) })
	if snapshot.Rows == nil {
		snapshot.Rows = []Row{}
	}
	if snapshot.Views == nil {
		snapshot.Views = []View{}
	}
	return snapshot, withTTL, nil
}

// ListViews は表のビューだけを読む（行は読まない）。表のメタ情報が無ければ ErrNotFound。
func (s *DynamoStore) ListViews(ctx context.Context, id TableID) ([]View, error) {
	if err := s.requireTable(ctx, id); err != nil {
		return nil, err
	}
	items, err := s.queryItems(ctx, buildViewKeyCondition(id), "")
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(items))
	for _, it := range items {
		view, err := viewFromItem(it)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return sortedByOrder(views, func(v View) (string, string) { return v.Order, string(v.ID) }), nil
}

func (s *DynamoStore) requireTable(ctx context.Context, id TableID) error {
	it, err := s.getItem(ctx, metaKey(tableKey(id)))
	if err != nil {
		return err
	}
	if len(it) == 0 {
		return ErrNotFound
	}
	return nil
}

// PutTableMeta は version の不一致を、ゴミ箱の判定より先に返す（どちらも ErrConflict と ErrInTrash）。
func (s *DynamoStore) PutTableMeta(ctx context.Context, t Table, expectedVersion int) error {
	if expectedVersion == 0 {
		return s.createTableMeta(ctx, t)
	}
	expr, err := buildTableMetaUpdate(t, expectedVersion)
	if err != nil {
		return err
	}
	_, err = s.client.UpdateItem(ctx, s.updateInput(metaKey(tableKey(t.ID)), expr))
	if old, failed := failedItem(err); failed {
		return tableMetaUpdateFailure(old, expectedVersion)
	}
	return wrapDynamoError("PutTableMeta", err)
}

func (s *DynamoStore) createTableMeta(ctx context.Context, t Table) error {
	t.Version = initialTableVersion
	t.RowCount = initialTableRowCount
	t.Trash = nil
	tableItem, err := tableToItem(t)
	if err != nil {
		return err
	}
	absent := buildAbsentCondition()
	_, err = s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                aws.String(s.tableName),
		Item:                     tableItem,
		ConditionExpression:      absent.condition(),
		ExpressionAttributeNames: absent.names(),
	})
	if isConditionFailed(err) {
		return ErrConflict
	}
	return wrapDynamoError("PutTableMeta", err)
}

// tableMetaUpdateFailure は、更新の条件が失敗したときの項目 old から、失敗の理由を決める。
func tableMetaUpdateFailure(old item, expectedVersion int) error {
	if len(old) == 0 {
		return ErrConflict
	}
	current, err := tableFromItem(old)
	if err != nil {
		return err
	}
	if current.Version != expectedVersion {
		return ErrConflict
	}
	if current.Trash != nil {
		return ErrInTrash
	}
	return ErrConflict
}

func (s *DynamoStore) PutView(ctx context.Context, id TableID, v View) error {
	viewItem, err := viewToItem(id, v)
	if err != nil {
		return err
	}
	err = s.transact(ctx,
		s.transactCheck(metaKey(tableKey(id)), buildActiveTableGuard()),
		s.transactPut(viewItem, writeExpression{}),
	)
	return activeTableGuardFailure(err, "PutView")
}

func (s *DynamoStore) DeleteView(ctx context.Context, id TableID, viewID ViewID) error {
	key := item{attrPK: stringAttr(tableKey(id)), attrSK: stringAttr(viewSortKey(viewID))}
	err := s.transact(ctx,
		s.transactCheck(metaKey(tableKey(id)), buildActiveTableGuard()),
		s.transactDelete(key, writeExpression{}),
	)
	return activeTableGuardFailure(err, "DeleteView")
}

// activeTableGuardFailure は、先頭の項目が表のメタ情報の条件確認である取り消しを、
// 表が無ければ ErrNotFound、ゴミ箱なら ErrInTrash にする。
func activeTableGuardFailure(err error, operation string) error {
	reasons, canceled := cancellationReasons(err)
	if !canceled || !conditionFailedAt(reasons, 0) {
		return wrapDynamoError(operation, err)
	}
	if len(reasons[0].Item) == 0 {
		return ErrNotFound
	}
	return ErrInTrash
}

// SetTableTrash は t が nil ならゴミ箱から戻す。
// 行とビューは最大 1000 件で TransactWriteItems の上限を超えるため、メタ情報と別に書く。
// 移すときはメタ情報を先に、戻すときは行とビューを先に書く（design.md の順序）。
// どちらの操作も、やり直しても結果が変わらない。
func (s *DynamoStore) SetTableTrash(ctx context.Context, id TableID, t *TrashMark) error {
	if t == nil {
		return s.restoreTable(ctx, id)
	}
	if err := s.putTableTrashMark(ctx, id, *t); err != nil {
		return err
	}
	children, err := s.childKeys(ctx, id)
	if err != nil {
		return err
	}
	return forEachConcurrently(ctx, children, func(ctx context.Context, key item) error {
		return s.updateChild(ctx, key, buildTTLSet(*t))
	})
}

func (s *DynamoStore) restoreTable(ctx context.Context, id TableID) error {
	children, err := s.childKeys(ctx, id)
	if err != nil {
		return err
	}
	if err := s.clearTTLs(ctx, children); err != nil {
		return err
	}
	_, err = s.client.UpdateItem(ctx, s.updateInput(metaKey(tableKey(id)), buildTrashClear()))
	return notFoundOnConditionFailure(err, "SetTableTrash")
}

func (s *DynamoStore) putTableTrashMark(ctx context.Context, id TableID, t TrashMark) error {
	_, err := s.client.UpdateItem(ctx, s.updateInput(metaKey(tableKey(id)), buildTrashSet(t)))
	return notFoundOnConditionFailure(err, "SetTableTrash")
}

// childKeys は表の行とビューのキーを返す。
func (s *DynamoStore) childKeys(ctx context.Context, id TableID) ([]item, error) {
	return s.queryItems(ctx, buildChildKeyCondition(id), projectionKeys)
}

func (s *DynamoStore) clearTTLs(ctx context.Context, keys []item) error {
	return forEachConcurrently(ctx, keys, func(ctx context.Context, key item) error {
		return s.updateChild(ctx, key, buildTTLRemove())
	})
}

// updateChild は行またはビューの 1 項目を更新する。同時に消された項目（条件の失敗）は無視する。
func (s *DynamoStore) updateChild(ctx context.Context, key item, e writeExpression) error {
	_, err := s.client.UpdateItem(ctx, s.updateInput(key, e))
	if err == nil || isConditionFailed(err) {
		return nil
	}
	return fmt.Errorf(errorMessageDynamo, "UpdateItem", err)
}
