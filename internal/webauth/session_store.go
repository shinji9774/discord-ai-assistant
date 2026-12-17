package webauth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	attrPK          = "PK"
	attrSK          = "SK"
	attrTTL         = "ttl"
	attrUserID      = "userId"
	attrDisplayName = "displayName"
	attrIsStaff     = "isStaff"
	attrCheckedAt   = "checkedAt"
	attrExpiresAt   = "expiresAt"

	prefixSession = "SESSION#"
	sortKeyMeta   = "META"

	// conditionExists は、項目が存在するときだけ書く条件。
	conditionExists = "attribute_exists(#PK)"
	namePK          = "#PK"

	// timeLayout は CheckedAt と ExpiresAt の保存形式。
	timeLayout = time.RFC3339Nano

	errorMessageDynamo           = "DynamoDB の %s に失敗しました: %w"
	errorMessageMissingAttribute = "属性 %s がありません"
	errorMessageInvalidAttribute = "属性 %s の形式が不正です: %w"
)

// SessionStore はセッションの保存先。キーはセッション ID の SHA-256 の hex。
type SessionStore interface {
	// Save はセッションを新規に作る（ログイン用）。
	Save(ctx context.Context, idHash string, s Session) error
	// Update は保存済みのセッションを上書きする。保存されていなければ（消された後など）作らず ErrUnauthenticated を返す。
	Update(ctx context.Context, idHash string, s Session) error
	// Get は保存されていなければ ErrUnauthenticated を返す。
	Get(ctx context.Context, idHash string) (Session, error)
	Delete(ctx context.Context, idHash string) error
}

// DynamoSessionStore は SessionStore の DynamoDB（単一テーブル）実装。PK=SESSION#<idHash>、SK=META、ttl=ExpiresAt。
type DynamoSessionStore struct {
	client    *dynamodb.Client
	tableName string
}

var _ SessionStore = (*DynamoSessionStore)(nil)

func NewDynamoSessionStore(client *dynamodb.Client, tableName string) SessionStore {
	return &DynamoSessionStore{client: client, tableName: tableName}
}

func (s *DynamoSessionStore) Save(ctx context.Context, idHash string, session Session) error {
	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(s.tableName),
		Item:      sessionToItem(idHash, session),
	})
	if err != nil {
		return fmt.Errorf(errorMessageDynamo, "PutItem", err)
	}
	return nil
}

func (s *DynamoSessionStore) Update(ctx context.Context, idHash string, session Session) error {
	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:                aws.String(s.tableName),
		Item:                     sessionToItem(idHash, session),
		ConditionExpression:      aws.String(conditionExists),
		ExpressionAttributeNames: map[string]string{namePK: attrPK},
	})
	var failed *types.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		return ErrUnauthenticated
	}
	if err != nil {
		return fmt.Errorf(errorMessageDynamo, "PutItem", err)
	}
	return nil
}

func (s *DynamoSessionStore) Get(ctx context.Context, idHash string) (Session, error) {
	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.tableName),
		Key:            sessionKey(idHash),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return Session{}, fmt.Errorf(errorMessageDynamo, "GetItem", err)
	}
	if len(out.Item) == 0 {
		return Session{}, ErrUnauthenticated
	}
	return sessionFromItem(out.Item)
}

func (s *DynamoSessionStore) Delete(ctx context.Context, idHash string) error {
	_, err := s.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(s.tableName),
		Key:       sessionKey(idHash),
	})
	if err != nil {
		return fmt.Errorf(errorMessageDynamo, "DeleteItem", err)
	}
	return nil
}

func sessionKey(idHash string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		attrPK: &types.AttributeValueMemberS{Value: prefixSession + idHash},
		attrSK: &types.AttributeValueMemberS{Value: sortKeyMeta},
	}
}

// sessionToItem はセッションを DynamoDB の項目にする。ttl は ExpiresAt の epoch 秒。
func sessionToItem(idHash string, s Session) map[string]types.AttributeValue {
	it := sessionKey(idHash)
	it[attrUserID] = &types.AttributeValueMemberS{Value: s.UserID}
	it[attrDisplayName] = &types.AttributeValueMemberS{Value: s.DisplayName}
	it[attrIsStaff] = &types.AttributeValueMemberBOOL{Value: s.IsStaff}
	it[attrCheckedAt] = &types.AttributeValueMemberS{Value: s.CheckedAt.UTC().Format(timeLayout)}
	it[attrExpiresAt] = &types.AttributeValueMemberS{Value: s.ExpiresAt.UTC().Format(timeLayout)}
	it[attrTTL] = &types.AttributeValueMemberN{Value: strconv.FormatInt(s.ExpiresAt.Unix(), 10)}
	return it
}

// sessionFromItem は sessionToItem の逆。
func sessionFromItem(it map[string]types.AttributeValue) (Session, error) {
	userID, err := stringFromItem(it, attrUserID)
	if err != nil {
		return Session{}, err
	}
	displayName, err := stringFromItem(it, attrDisplayName)
	if err != nil {
		return Session{}, err
	}
	isStaff, err := boolFromItem(it, attrIsStaff)
	if err != nil {
		return Session{}, err
	}
	checkedAt, err := timeFromItem(it, attrCheckedAt)
	if err != nil {
		return Session{}, err
	}
	expiresAt, err := timeFromItem(it, attrExpiresAt)
	if err != nil {
		return Session{}, err
	}
	return Session{UserID: userID, DisplayName: displayName, IsStaff: isStaff, CheckedAt: checkedAt, ExpiresAt: expiresAt}, nil
}

func stringFromItem(it map[string]types.AttributeValue, name string) (string, error) {
	v, ok := it[name].(*types.AttributeValueMemberS)
	if !ok {
		return "", fmt.Errorf(errorMessageMissingAttribute, name)
	}
	return v.Value, nil
}

func boolFromItem(it map[string]types.AttributeValue, name string) (bool, error) {
	v, ok := it[name].(*types.AttributeValueMemberBOOL)
	if !ok {
		return false, fmt.Errorf(errorMessageMissingAttribute, name)
	}
	return v.Value, nil
}

func timeFromItem(it map[string]types.AttributeValue, name string) (time.Time, error) {
	raw, err := stringFromItem(it, name)
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse(timeLayout, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf(errorMessageInvalidAttribute, name, err)
	}
	return t.UTC(), nil
}
