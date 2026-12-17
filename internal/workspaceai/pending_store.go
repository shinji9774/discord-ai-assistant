package workspaceai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// DynamoDB の単一テーブルのキーと属性の名前。物理モデルは design.md「物理モデル」を参照。
const (
	attrPK      = "PK"
	attrSK      = "SK"
	attrUserID  = "userId"
	attrKind    = "kind"
	attrPayload = "payload"
	attrTTL     = "ttl"

	prefixPending = "PENDING#"
	sortKeyMeta   = "META"

	conditionItemExists = "attribute_exists(#PK)"

	errorMessageDynamo = "DynamoDB の %s に失敗しました: %w"
)

// ErrProposalGone は、確認待ちが無い、取り出し済み、または期限切れのときのエラー。
var ErrProposalGone = errors.New("確認待ちが見つかりません")

// PendingStore は確認待ちの Proposal を保存する。
type PendingStore interface {
	Save(ctx context.Context, p Proposal) error
	// Take は条件付きで削除して取り出す。ないか期限切れなら ErrProposalGone。
	Take(ctx context.Context, id string) (Proposal, error)
}

// DynamoPendingStore は PendingStore の DynamoDB（単一テーブル）実装。
type DynamoPendingStore struct {
	client    *dynamodb.Client
	tableName string
	clock     func() time.Time
}

var _ PendingStore = (*DynamoPendingStore)(nil)

func NewDynamoPendingStore(client *dynamodb.Client, tableName string, clock func() time.Time) PendingStore {
	return &DynamoPendingStore{client: client, tableName: tableName, clock: clock}
}

func (s *DynamoPendingStore) Save(ctx context.Context, p Proposal) error {
	it, err := pendingItem(p)
	if err != nil {
		return err
	}
	_, err = s.client.PutItem(ctx, &dynamodb.PutItemInput{TableName: aws.String(s.tableName), Item: it})
	return wrapDynamoError("PutItem", err)
}

// Take は項目を削除して取り出す。TTL による削除は遅れるため、期限は読み出し時にも判定する。
func (s *DynamoPendingStore) Take(ctx context.Context, id string) (Proposal, error) {
	out, err := s.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:                aws.String(s.tableName),
		Key:                      pendingKey(id),
		ConditionExpression:      aws.String(conditionItemExists),
		ExpressionAttributeNames: map[string]string{"#PK": attrPK},
		ReturnValues:             types.ReturnValueAllOld,
	})
	var failed *types.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		return Proposal{}, ErrProposalGone
	}
	if err != nil {
		return Proposal{}, wrapDynamoError("DeleteItem", err)
	}
	p, err := proposalFromItem(out.Attributes)
	if err != nil {
		return Proposal{}, err
	}
	if p.ExpiredAt(s.clock()) {
		return Proposal{}, ErrProposalGone
	}
	return p, nil
}

func pendingKey(id string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		attrPK: &types.AttributeValueMemberS{Value: prefixPending + id},
		attrSK: &types.AttributeValueMemberS{Value: sortKeyMeta},
	}
}

// pendingItem は Proposal から DynamoDB の項目を組み立てる。ttl は ExpiresAt の Unix 秒。
func pendingItem(p Proposal) (map[string]types.AttributeValue, error) {
	payload, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("確認待ちの JSON 化に失敗しました: %w", err)
	}
	it := pendingKey(p.ID)
	it[attrUserID] = &types.AttributeValueMemberS{Value: p.UserID}
	it[attrKind] = &types.AttributeValueMemberS{Value: string(p.Kind)}
	it[attrPayload] = &types.AttributeValueMemberS{Value: string(payload)}
	it[attrTTL] = &types.AttributeValueMemberN{Value: fmt.Sprint(p.ExpiresAt.Unix())}
	return it, nil
}

func proposalFromItem(it map[string]types.AttributeValue) (Proposal, error) {
	payload, ok := it[attrPayload].(*types.AttributeValueMemberS)
	if !ok {
		return Proposal{}, fmt.Errorf("確認待ちの %s が文字列ではありません", attrPayload)
	}
	var p Proposal
	if err := json.Unmarshal([]byte(payload.Value), &p); err != nil {
		return Proposal{}, fmt.Errorf("確認待ちの JSON の読み取りに失敗しました: %w", err)
	}
	return p, nil
}

func wrapDynamoError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf(errorMessageDynamo, operation, err)
}
