package workspace_test

import (
	"context"
	"errors"
	"testing"

	"discord-ai-assistant/internal/workspace"
)

const (
	invalidOrderKey     = "~"
	reasonInvalidOrder  = "並び順の値が正しくありません"
	orderTestTableName  = "順序の表"
	orderTestPageTitle  = "題"
	orderTestPageOrder  = "a0"
	orderTestMovedOrder = "a1"
)

// assertInvalidOrder は err が、並び順の値が正しくないことを表す *InvalidValueError であることを確かめる。
func assertInvalidOrder(t *testing.T, err error) {
	t.Helper()
	var invalidErr *workspace.InvalidValueError
	if !errors.As(err, &invalidErr) || invalidErr.Reason != reasonInvalidOrder {
		t.Fatalf("err = %v, want InvalidValueError(%q)", err, reasonInvalidOrder)
	}
}

func TestCreatePage_InvalidOrder_ReturnsInvalidValueError(t *testing.T) {
	// 条件: 不正な並び順キーを指定してページを作る。
	// 内容: *InvalidValueError になり、ページは作られない。
	svc, _ := newTestService()

	_, err := svc.CreatePage(context.Background(), editor, workspace.NewPage{Title: orderTestPageTitle, Order: invalidOrderKey})

	assertInvalidOrder(t, err)
}

func TestReorderPage_InvalidOrder_ReturnsInvalidValueError(t *testing.T) {
	// 条件: 不正な並び順キーと、空文字（並べ替えでは「指定なし」に意味が無い）で並べ替える。
	// 内容: どちらも *InvalidValueError になる。
	for _, order := range []string{invalidOrderKey, ""} {
		t.Run(order, func(t *testing.T) {
			svc, _ := newTestService()
			page := mustCreatePage(t, svc, orderTestPageTitle, orderTestPageOrder)

			err := svc.ReorderPage(context.Background(), page.ID, order)

			assertInvalidOrder(t, err)
		})
	}
}

func TestReorderPage_InvalidOrder_KeepsOrder(t *testing.T) {
	// 条件: 不正な並び順キーで並べ替えを拒否された後。
	// 内容: ページの Order は変わらない。
	svc, _ := newTestService()
	page := mustCreatePage(t, svc, orderTestPageTitle, orderTestPageOrder)
	_ = svc.ReorderPage(context.Background(), page.ID, invalidOrderKey)

	got, err := svc.GetPage(context.Background(), page.ID)

	if err != nil || got.Order != orderTestPageOrder {
		t.Fatalf("got %+v, %v; want Order %q", got, err, orderTestPageOrder)
	}
}

func TestReorderPage_ValidOrder_Succeeds(t *testing.T) {
	// 条件: 有効な並び順キーで並べ替える。
	// 内容: エラーにならない。
	svc, _ := newTestService()
	page := mustCreatePage(t, svc, orderTestPageTitle, orderTestPageOrder)

	err := svc.ReorderPage(context.Background(), page.ID, orderTestMovedOrder)

	if err != nil {
		t.Fatal(err)
	}
}

func TestAddRow_InvalidOrder_ReturnsInvalidValueError(t *testing.T) {
	// 条件: 不正な並び順キーを指定して行を追加する。
	// 内容: *InvalidValueError になる。
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, orderTestTableName)

	_, err := svc.AddRow(context.Background(), table.ID, workspace.NewRow{Order: invalidOrderKey})

	assertInvalidOrder(t, err)
}

func TestPutView_InvalidOrder_ReturnsInvalidValueError(t *testing.T) {
	// 条件: 不正な並び順キーを指定してビューを保存する。
	// 内容: *InvalidValueError になる。
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, orderTestTableName)

	_, err := svc.PutView(context.Background(), table.ID, workspace.View{Order: invalidOrderKey})

	assertInvalidOrder(t, err)
}
