package webauthtest_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/webauth/webauthtest"
)

func TestSessionStore_SaveThenGet_ReturnsSavedSession(t *testing.T) {
	// 条件: Save した idHash。
	// 内容: Get が同じセッションを返し、Keys が保存済みのキーを返す。
	store := webauthtest.NewSessionStore()
	want := webauth.Session{UserID: "u1", DisplayName: "alice", IsStaff: true}
	_ = store.Save(context.Background(), "h1", want)

	got, err := store.Get(context.Background(), "h1")

	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(want, got) || !reflect.DeepEqual([]string{"h1"}, store.Keys()) {
		t.Fatalf("want %+v, got %+v, keys %v", want, got, store.Keys())
	}
}

func TestSessionStore_GetMissing_ReturnsErrUnauthenticated(t *testing.T) {
	// 条件: 保存されていない idHash。
	// 内容: Get が ErrUnauthenticated を返す。
	store := webauthtest.NewSessionStore()

	_, err := store.Get(context.Background(), "none")

	if !errors.Is(err, webauth.ErrUnauthenticated) {
		t.Fatalf("want ErrUnauthenticated, got %v", err)
	}
}

func TestSessionStore_DeleteThenKeys_ReturnsEmpty(t *testing.T) {
	// 条件: Save 済みの idHash を Delete する。
	// 内容: Keys が空になり、無い idHash の Delete もエラーにならない。
	store := webauthtest.NewSessionStore()
	_ = store.Save(context.Background(), "h1", webauth.Session{})

	err := store.Delete(context.Background(), "h1")

	if err != nil || len(store.Keys()) != 0 || store.Delete(context.Background(), "h1") != nil {
		t.Fatalf("err %v, keys %v", err, store.Keys())
	}
}

func TestSessionStore_Update_OverwritesOnlyExistingKey(t *testing.T) {
	// 条件: 保存済みのキーと、無いキーへの Update。
	// 内容: 保存済みのキーは上書きされ、無いキーは ErrUnauthenticated で作られない。
	store := webauthtest.NewSessionStore()
	_ = store.Save(context.Background(), "h1", webauth.Session{UserID: "old"})
	want := webauth.Session{UserID: "new"}

	errExisting := store.Update(context.Background(), "h1", want)
	errMissing := store.Update(context.Background(), "none", want)

	got, _ := store.Get(context.Background(), "h1")
	if errExisting != nil || !errors.Is(errMissing, webauth.ErrUnauthenticated) {
		t.Fatalf("existing %v, missing %v", errExisting, errMissing)
	}
	if !reflect.DeepEqual(want, got) || !reflect.DeepEqual([]string{"h1"}, store.Keys()) {
		t.Fatalf("got %+v, keys %v", got, store.Keys())
	}
}
