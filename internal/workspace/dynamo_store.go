package workspace

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	// maxConcurrentChildWrites は、表の行とビューの ttl を付け外しするときの同時リクエスト数の上限。
	maxConcurrentChildWrites = 16
	// deleteRowAttempts は、DeleteRow が行を読んでから消すまでの間に行が変わったとき、読み直して消す最大の回数。
	deleteRowAttempts = 3
	// cancellationCodeConditionFailed は TransactWriteItems の取り消し理由のうち、条件の失敗を表すコード。
	cancellationCodeConditionFailed = "ConditionalCheckFailed"

	errorMessageUnexpectedCancel = "トランザクションが想定外の理由で取り消されました: %w"
	errorMessageDynamo           = "DynamoDB の %s に失敗しました: %w"
	// 条件が失敗したのに、version は一致し、ゴミ箱でもないときのエラー。到達しない経路。
	errorMessageUnexpectedPageUpdateFailure = "page %s update condition failed although version matches and page is not in trash"
)

// DynamoStore は Store の DynamoDB（単一テーブル）実装。
// 条件付き書き込みの失敗は、DynamoDB が返す失敗時の項目（ALL_OLD）から原因を決める。
type DynamoStore struct {
	client    *dynamodb.Client
	tableName string
}

var _ Store = (*DynamoStore)(nil)

func NewDynamoStore(client *dynamodb.Client, tableName string) Store {
	return &DynamoStore{client: client, tableName: tableName}
}

func (s *DynamoStore) ListPageMetas(ctx context.Context) ([]PageMeta, error) {
	items, err := s.queryIndex(ctx, buildPartitionCondition(attrGSI1PK, gsi1PagePartition))
	if err != nil {
		return nil, err
	}
	metas := make([]PageMeta, 0, len(items))
	for _, it := range items {
		meta, err := pageMetaFromItem(it)
		if err != nil {
			return nil, err
		}
		metas = append(metas, meta)
	}
	return metas, nil
}

func (s *DynamoStore) GetPage(ctx context.Context, id PageID) (Page, error) {
	it, err := s.getItem(ctx, metaKey(pageKey(id)))
	if err != nil {
		return Page{}, err
	}
	if len(it) == 0 {
		return Page{}, ErrNotFound
	}
	return pageFromItem(it)
}

func (s *DynamoStore) CreatePage(ctx context.Context, p Page) error {
	absent := buildAbsentCondition()
	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                aws.String(s.tableName),
		Item:                     pageToItem(p),
		ConditionExpression:      absent.condition(),
		ExpressionAttributeNames: absent.names(),
	})
	if isConditionFailed(err) {
		return ErrConflict
	}
	return wrapDynamoError("CreatePage", err)
}

// UpdatePageContent は version の不一致を、ゴミ箱の判定より先に返す。
func (s *DynamoStore) UpdatePageContent(ctx context.Context, id PageID, c PageContent, expectedVersion int) (Page, error) {
	input := s.updateInput(metaKey(pageKey(id)), buildPageContentUpdate(c, expectedVersion))
	input.ReturnValues = types.ReturnValueAllNew
	out, err := s.client.UpdateItem(ctx, input)
	if old, failed := failedItem(err); failed {
		return Page{}, pageUpdateFailure(old, expectedVersion)
	}
	if err != nil {
		return Page{}, fmt.Errorf(errorMessageDynamo, "UpdatePageContent", err)
	}
	return pageFromItem(out.Attributes)
}

// pageUpdateFailure は、条件が失敗したときの項目 old から、失敗の理由を決める。
func pageUpdateFailure(old item, expectedVersion int) error {
	if len(old) == 0 {
		return ErrNotFound
	}
	latest, err := pageFromItem(old)
	if err != nil {
		return err
	}
	if latest.Version != expectedVersion {
		return &ConflictError{Latest: latest}
	}
	if latest.Trash != nil {
		return ErrInTrash
	}
	return fmt.Errorf(errorMessageUnexpectedPageUpdateFailure, latest.ID)
}

func (s *DynamoStore) UpdatePageOrder(ctx context.Context, id PageID, order string) error {
	_, err := s.client.UpdateItem(ctx, s.updateInput(metaKey(pageKey(id)), buildOrderUpdate(order)))
	return notFoundOnConditionFailure(err, "UpdatePageOrder")
}

// SetPageTrash は t が nil ならゴミ箱の印と ttl を外す。
func (s *DynamoStore) SetPageTrash(ctx context.Context, id PageID, t *TrashMark) error {
	expr := buildTrashClear()
	if t != nil {
		expr = buildTrashSet(*t)
	}
	_, err := s.client.UpdateItem(ctx, s.updateInput(metaKey(pageKey(id)), expr))
	return notFoundOnConditionFailure(err, "SetPageTrash")
}

func metaKey(pk string) item {
	return item{attrPK: stringAttr(pk), attrSK: stringAttr(sortKeyMeta)}
}

func (s *DynamoStore) getItem(ctx context.Context, key item) (item, error) {
	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.tableName),
		Key:            key,
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return nil, fmt.Errorf(errorMessageDynamo, "GetItem", err)
	}
	return out.Item, nil
}

// updateInput は条件の失敗時に、失敗した時点の項目（ALL_OLD）を返させる UpdateItem の入力を作る。
func (s *DynamoStore) updateInput(key item, e writeExpression) *dynamodb.UpdateItemInput {
	return &dynamodb.UpdateItemInput{
		TableName:                           aws.String(s.tableName),
		Key:                                 key,
		UpdateExpression:                    e.update(),
		ConditionExpression:                 e.condition(),
		ExpressionAttributeNames:            e.names(),
		ExpressionAttributeValues:           e.values(),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	}
}

func (s *DynamoStore) transactUpdate(key item, e writeExpression) types.TransactWriteItem {
	return types.TransactWriteItem{Update: &types.Update{
		TableName:                           aws.String(s.tableName),
		Key:                                 key,
		UpdateExpression:                    e.update(),
		ConditionExpression:                 e.condition(),
		ExpressionAttributeNames:            e.names(),
		ExpressionAttributeValues:           e.values(),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	}}
}

func (s *DynamoStore) transactPut(it item, e writeExpression) types.TransactWriteItem {
	return types.TransactWriteItem{Put: &types.Put{
		TableName:                           aws.String(s.tableName),
		Item:                                it,
		ConditionExpression:                 e.condition(),
		ExpressionAttributeNames:            e.names(),
		ExpressionAttributeValues:           e.values(),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	}}
}

func (s *DynamoStore) transactDelete(key item, e writeExpression) types.TransactWriteItem {
	return types.TransactWriteItem{Delete: &types.Delete{
		TableName:                           aws.String(s.tableName),
		Key:                                 key,
		ConditionExpression:                 e.condition(),
		ExpressionAttributeNames:            e.names(),
		ExpressionAttributeValues:           e.values(),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	}}
}

func (s *DynamoStore) transactCheck(key item, e writeExpression) types.TransactWriteItem {
	return types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
		TableName:                           aws.String(s.tableName),
		Key:                                 key,
		ConditionExpression:                 e.condition(),
		ExpressionAttributeNames:            e.names(),
		ExpressionAttributeValues:           e.values(),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
	}}
}

func (s *DynamoStore) transact(ctx context.Context, items ...types.TransactWriteItem) error {
	_, err := s.client.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: items})
	return err
}

// queryItems は条件に合う項目をすべて読む（強い整合性の読み取り）。projection が空なら全属性を読む。
func (s *DynamoStore) queryItems(ctx context.Context, cond writeExpression, projection string) ([]item, error) {
	input := &dynamodb.QueryInput{
		TableName:                 aws.String(s.tableName),
		KeyConditionExpression:    cond.condition(),
		ExpressionAttributeNames:  cond.names(),
		ExpressionAttributeValues: cond.values(),
		ProjectionExpression:      optionalString(projection),
		ConsistentRead:            aws.Bool(true),
	}
	return s.collect(ctx, input)
}

// queryIndex は GSI1 の条件に合う項目をすべて読む（GSI は強い整合性の読み取りができない）。
func (s *DynamoStore) queryIndex(ctx context.Context, cond writeExpression) ([]item, error) {
	input := &dynamodb.QueryInput{
		TableName:                 aws.String(s.tableName),
		IndexName:                 aws.String(indexGSI1),
		KeyConditionExpression:    cond.condition(),
		ExpressionAttributeNames:  cond.names(),
		ExpressionAttributeValues: cond.values(),
	}
	return s.collect(ctx, input)
}

func (s *DynamoStore) collect(ctx context.Context, input *dynamodb.QueryInput) ([]item, error) {
	var items []item
	pages := dynamodb.NewQueryPaginator(s.client, input)
	for pages.HasMorePages() {
		out, err := pages.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf(errorMessageDynamo, "Query", err)
		}
		items = append(items, out.Items...)
	}
	return items, nil
}

// failedItem は、条件付き書き込みの失敗なら、失敗した時点の項目を返す（項目が無ければ空）。
func failedItem(err error) (item, bool) {
	var failed *types.ConditionalCheckFailedException
	if !errors.As(err, &failed) {
		return nil, false
	}
	return failed.Item, true
}

func isConditionFailed(err error) bool {
	_, failed := failedItem(err)
	return failed
}

// cancellationReasons は、TransactWriteItems が取り消された理由を、リクエストの項目と同じ順で返す。
func cancellationReasons(err error) ([]types.CancellationReason, bool) {
	var canceled *types.TransactionCanceledException
	if !errors.As(err, &canceled) {
		return nil, false
	}
	return canceled.CancellationReasons, true
}

func conditionFailedAt(reasons []types.CancellationReason, i int) bool {
	return i < len(reasons) && aws.ToString(reasons[i].Code) == cancellationCodeConditionFailed
}

func wrapDynamoError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf(errorMessageDynamo, operation, err)
}

// notFoundOnConditionFailure は、項目の存在だけを条件にした書き込みの失敗を ErrNotFound にする。
func notFoundOnConditionFailure(err error, operation string) error {
	if isConditionFailed(err) {
		return ErrNotFound
	}
	return wrapDynamoError(operation, err)
}

// forEachConcurrently は keys を並行に処理し、最初の失敗を返す。
func forEachConcurrently(ctx context.Context, keys []item, fn func(context.Context, item) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		slots    = make(chan struct{}, maxConcurrentChildWrites)
	)
	for _, key := range keys {
		slots <- struct{}{}
		wg.Add(1)
		go func(key item) {
			defer wg.Done()
			defer func() { <-slots }()
			if err := fn(ctx, key); err != nil {
				mu.Lock()
				defer mu.Unlock()
				if firstErr == nil {
					firstErr = err
					cancel()
				}
			}
		}(key)
	}
	wg.Wait()
	return firstErr
}

// sortedByOrder はキー（Order、ID）の昇順に並べる。
func sortedByOrder[T any](values []T, key func(T) (order, id string)) []T {
	sort.SliceStable(values, func(i, j int) bool {
		oi, ii := key(values[i])
		oj, ij := key(values[j])
		if oi != oj {
			return oi < oj
		}
		return strings.Compare(ii, ij) < 0
	})
	return values
}
