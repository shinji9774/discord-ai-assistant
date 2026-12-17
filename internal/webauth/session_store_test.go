package webauth_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"discord-ai-assistant/internal/webauth"
)

const (
	itemAttrTTL = "ttl"
	// 2026-12-23T00:00:00Z の epoch 秒。
	expiresAtEpochSeconds = "1797984000"
)

func newStoredSession() webauth.Session {
	return webauth.Session{
		UserID:      "u1",
		DisplayName: "alice",
		IsStaff:     true,
		CheckedAt:   time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC),
		ExpiresAt:   time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
	}
}

func TestSessionStoreItem_Session_HasTTLEqualToExpiresAt(t *testing.T) {
	// 条件: ExpiresAt が 2026-12-23T00:00:00Z のセッション。
	// 内容: item の ttl が ExpiresAt の epoch 秒（直値）になり、PK と SK も仕様どおりになる。
	s := newStoredSession()

	it := webauth.SessionToItem("hash1", s)

	got := map[string]types.AttributeValue{
		"PK":        it["PK"],
		"SK":        it["SK"],
		itemAttrTTL: it[itemAttrTTL],
	}
	want := map[string]types.AttributeValue{
		"PK":        &types.AttributeValueMemberS{Value: "SESSION#hash1"},
		"SK":        &types.AttributeValueMemberS{Value: "META"},
		itemAttrTTL: &types.AttributeValueMemberN{Value: expiresAtEpochSeconds},
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestSessionStoreItem_RoundTrip_RestoresSession(t *testing.T) {
	// 条件: item に組み立てたセッションを読み戻す。
	// 内容: 元のセッションと一致する。
	s := newStoredSession()

	got, err := webauth.SessionFromItem(webauth.SessionToItem("hash1", s))

	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s, got) {
		t.Fatalf("want %+v, got %+v", s, got)
	}
}

func TestSessionStoreItem_MissingAttribute_ReturnsError(t *testing.T) {
	// 条件: userId を欠いた item。
	// 内容: 読み戻しがエラーになる。
	it := webauth.SessionToItem("hash1", newStoredSession())
	delete(it, "userId")

	_, err := webauth.SessionFromItem(it)

	if err == nil {
		t.Fatal("want error, got nil")
	}
}
