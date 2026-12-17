//go:build integration

package webapiit

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"discord-ai-assistant/internal/webauth"
)

var (
	loginTime   = time.Date(2026, 12, 16, 9, 0, 0, 123456789, time.UTC)
	staffSignIn = webauth.Session{
		UserID:      "u-staff",
		DisplayName: "スタッフ",
		IsStaff:     true,
		CheckedAt:   loginTime,
		ExpiresAt:   loginTime.Add(webauth.SessionTTL),
	}
)

func newSessionStore() webauth.SessionStore {
	return webauth.NewDynamoSessionStore(client, tableName)
}

func newIDHash() string { return uuid.NewString() }

// 条件: セッションを Save し、Update で判定結果を書き換え、Delete する
// 内容: Save 後と Update 後の Get は保存した値を返し、Delete 後の Get は ErrUnauthenticated を返す
func TestDynamoSessionStore_SaveGetUpdateDelete_FollowsLifecycle(t *testing.T) {
	ctx := context.Background()
	store := newSessionStore()
	idHash := newIDHash()
	recheckedAt := loginTime.Add(webauth.RecheckInterval)
	demoted := staffSignIn
	demoted.IsStaff = false
	demoted.CheckedAt = recheckedAt

	mustNoError(t, store.Save(ctx, idHash, staffSignIn))
	afterSave, errAfterSave := store.Get(ctx, idHash)
	mustNoError(t, store.Update(ctx, idHash, demoted))
	afterUpdate, errAfterUpdate := store.Get(ctx, idHash)
	mustNoError(t, store.Delete(ctx, idHash))
	_, errAfterDelete := store.Get(ctx, idHash)

	mustNoError(t, errAfterSave)
	mustNoError(t, errAfterUpdate)
	got := lifecycle{afterSave, afterUpdate, errors.Is(errAfterDelete, webauth.ErrUnauthenticated)}
	want := lifecycle{staffSignIn, demoted, true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// lifecycle は、セッションの保存から削除までの観測値。
type lifecycle struct {
	AfterSave, AfterUpdate webauth.Session
	DeletedIsUnauth        bool
}

// 条件: 保存されていないセッションを Update する
// 内容: 項目を作らず ErrUnauthenticated を返す
func TestDynamoSessionStore_UpdateMissing_ReturnsUnauthenticated(t *testing.T) {
	ctx := context.Background()
	store := newSessionStore()
	idHash := newIDHash()

	err := store.Update(ctx, idHash, staffSignIn)

	_, getErr := store.Get(ctx, idHash)
	if !errors.Is(err, webauth.ErrUnauthenticated) || !errors.Is(getErr, webauth.ErrUnauthenticated) {
		t.Errorf("Update = %v, Get after Update = %v, want both ErrUnauthenticated", err, getErr)
	}
}

func mustNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
