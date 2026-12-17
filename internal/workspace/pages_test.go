package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/orderkey"
	"discord-ai-assistant/internal/workspace/workspacetest"
)

var (
	fixedNow  = time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	editor    = workspace.Actor{UserID: "u-1", Name: "編集者"}
	emptyBody = json.RawMessage(`[]`)
)

func newTestService() (*workspace.Service, *workspacetest.MemoryStore) {
	store := workspacetest.NewMemoryStore()
	return workspace.NewService(store, func() time.Time { return fixedNow }), store
}

func mustCreatePage(t *testing.T, svc *workspace.Service, title, order string) workspace.Page {
	t.Helper()
	page, err := svc.CreatePage(context.Background(), editor, workspace.NewPage{Title: title, Order: order})
	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	return page
}

func assertPageEqual(t *testing.T, got, want workspace.Page) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("page = %+v, want %+v", got, want)
	}
}

func assertSummariesEqual(t *testing.T, got, want []workspace.PageSummary) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pages = %+v, want %+v", got, want)
	}
}

// assertStoredPage は保存されているページが want と同じことを確かめる。
func assertStoredPage(t *testing.T, svc *workspace.Service, id workspace.PageID, want workspace.Page) {
	t.Helper()
	got, err := svc.GetPage(context.Background(), id)
	if err != nil {
		t.Fatalf("GetPage: %v", err)
	}
	assertPageEqual(t, got, want)
}

func trashPage(t *testing.T, store *workspacetest.MemoryStore, id workspace.PageID, mark *workspace.TrashMark) {
	t.Helper()
	if err := store.SetPageTrash(context.Background(), id, mark); err != nil {
		t.Fatalf("SetPageTrash: %v", err)
	}
}

func paddedContent(size int) json.RawMessage {
	return json.RawMessage(`[]` + strings.Repeat(" ", size-len(`[]`)))
}

// 条件: 他の人が先に保存して version が進んでいるページに、古い BaseVersion で保存する。
// 期待: *ConflictError（ErrConflict）が返り、Latest に先に保存された最新のページが入る。
func TestSavePage_StaleBaseVersion_ReturnsConflictWithLatest(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "元", "a0")
	latest, err := svc.SavePage(context.Background(), editor, workspace.SavePageInput{
		ID: created.ID, Title: "先に保存", Content: emptyBody, BaseVersion: created.Version,
	})
	if err != nil {
		t.Fatalf("SavePage: %v", err)
	}

	stale := workspace.SavePageInput{ID: created.ID, Title: "後から保存", Content: emptyBody, BaseVersion: created.Version}

	_, err = svc.SavePage(context.Background(), editor, stale)

	var conflict *workspace.ConflictError
	if !errors.As(err, &conflict) || !errors.Is(err, workspace.ErrConflict) {
		t.Fatalf("err = %v, want *ConflictError", err)
	}
	assertPageEqual(t, conflict.Latest, latest)
}

// 条件: 最新の version を BaseVersion にして、タイトルと本文を変えて保存する。
// 期待: version が 1 増え、Order は変わらず、タイトルと本文だけが変わる。
func TestSavePage_Success_IncrementsVersionAndKeepsOrder(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "元", "a5")
	body := json.RawMessage(`[{"id":"1","type":"paragraph","content":[],"children":[]}]`)

	input := workspace.SavePageInput{ID: created.ID, Title: "新", Content: body, BaseVersion: created.Version}

	got, err := svc.SavePage(context.Background(), editor, input)

	if err != nil {
		t.Fatalf("SavePage: %v", err)
	}
	want := workspace.Page{
		PageMeta: workspace.PageMeta{ID: created.ID, Title: "新", Order: "a5", EmbeddedTableIDs: []workspace.TableID{}},
		Content:  body,
		Version:  created.Version + 1,
	}
	assertPageEqual(t, got, want)
}

// 条件: ゴミ箱にあるページに保存する。
// 期待: ErrInTrash が返る。
func TestSavePage_TrashedPage_ReturnsErrInTrash(t *testing.T) {
	svc, store := newTestService()
	created := mustCreatePage(t, svc, "削除済み", "a0")
	trashPage(t, store, created.ID, &workspace.TrashMark{DeletedAt: fixedNow, DeletedBy: editor, PurgeAt: fixedNow.Add(workspace.TrashRetention)})
	input := workspace.SavePageInput{ID: created.ID, Title: "x", Content: emptyBody, BaseVersion: created.Version}

	_, err := svc.SavePage(context.Background(), editor, input)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: 本文のバイト数が MaxPageContentBytes ちょうど。
// 期待: エラーなく保存できる。
func TestSavePage_ContentAtLimit_Succeeds(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "大きい", "a0")
	input := workspace.SavePageInput{ID: created.ID, Title: "x", Content: paddedContent(workspace.MaxPageContentBytes), BaseVersion: created.Version}

	_, err := svc.SavePage(context.Background(), editor, input)

	if err != nil {
		t.Errorf("err = %v, want nil", err)
	}
}

// 条件: 本文のバイト数が MaxPageContentBytes を 1 バイト超える。
// 期待: ErrTooLarge が返る。
func TestSavePage_ContentOverLimit_ReturnsErrTooLarge(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "大きい", "a0")
	input := workspace.SavePageInput{ID: created.ID, Title: "x", Content: paddedContent(workspace.MaxPageContentBytes + 1), BaseVersion: created.Version}

	_, err := svc.SavePage(context.Background(), editor, input)

	if !errors.Is(err, workspace.ErrTooLarge) {
		t.Errorf("err = %v, want ErrTooLarge", err)
	}
}

// 条件: 同じ表を指す 2 つの表ビューと、別の表のビューを含む本文を保存する。
// 期待: 保存されたページの EmbeddedTableIDs に、文書順で重複なしの表 ID が入る。
func TestSavePage_EmbeddedTableView_RecordsTableID(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "表あり", "a0")
	body := json.RawMessage(`[
		{"id":"1","type":"tableView","props":{"tableId":"t-1"},"children":[]},
		{"id":"2","type":"tableView","props":{"tableId":"t-2"},"children":[]},
		{"id":"3","type":"tableView","props":{"tableId":"t-1"},"children":[]}]`)

	input := workspace.SavePageInput{ID: created.ID, Title: "表あり", Content: body, BaseVersion: created.Version}

	got, err := svc.SavePage(context.Background(), editor, input)

	if err != nil {
		t.Fatalf("SavePage: %v", err)
	}
	want := []workspace.TableID{"t-1", "t-2"}
	if !reflect.DeepEqual(got.EmbeddedTableIDs, want) {
		t.Errorf("EmbeddedTableIDs = %v, want %v", got.EmbeddedTableIDs, want)
	}
}

// 条件: ゴミ箱のページを含む既存ページがあるとき、Order を空にして作る。
// 期待: ゴミ箱を含む最大の Order の後ろに並ぶ Order で作られ、本文は空の `[]`、version は 1 になる。
func TestCreatePage_EmptyOrder_AppendsAfterLastPage(t *testing.T) {
	svc, store := newTestService()
	mustCreatePage(t, svc, "先頭", "a0")
	trashed := mustCreatePage(t, svc, "削除済みの末尾", "a1")
	trashPage(t, store, trashed.ID, &workspace.TrashMark{DeletedAt: fixedNow, DeletedBy: editor, PurgeAt: fixedNow.Add(workspace.TrashRetention)})
	input := workspace.NewPage{Title: "追加"}
	wantOrder, err := orderkey.After(trashed.Order)
	if err != nil {
		t.Fatalf("orderkey.After: %v", err)
	}

	got, err := svc.CreatePage(context.Background(), editor, input)

	if err != nil {
		t.Fatalf("CreatePage: %v", err)
	}
	want := workspace.Page{
		PageMeta: workspace.PageMeta{ID: got.ID, Title: "追加", Order: wantOrder, EmbeddedTableIDs: []workspace.TableID{}},
		Content:  emptyBody,
		Version:  1,
	}
	assertPageEqual(t, got, want)
}

// 条件: ページの並び順を変える。
// 期待: Order だけが変わり、version は変わらない。
func TestReorderPage_DoesNotChangeVersion(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "移動", "a0")
	want := created
	want.Order = "a9"

	err := svc.ReorderPage(context.Background(), created.ID, want.Order)

	if err != nil {
		t.Fatalf("ReorderPage: %v", err)
	}
	assertStoredPage(t, svc, created.ID, want)
}

// 条件: 大文字小文字が異なるタイトルのページがあり、完全一致するページは部分一致するページより Order で後ろにある。
// 期待: 完全一致のページが先頭になり、部分一致のページが Order 順で続く。一致しないページは含まれない。
func TestFindPages_ExactTitleExists_ReturnsItFirst(t *testing.T) {
	svc, _ := newTestService()
	draft := mustCreatePage(t, svc, "Minutes draft", "a0")
	mustCreatePage(t, svc, "unrelated", "a1")
	exact := mustCreatePage(t, svc, "minutes", "a2")
	weekly := mustCreatePage(t, svc, "Weekly MINUTES", "a3")
	want := []workspace.PageSummary{
		{ID: exact.ID, Title: "minutes", Order: "a2"},
		{ID: draft.ID, Title: "Minutes draft", Order: "a0"},
		{ID: weekly.ID, Title: "Weekly MINUTES", Order: "a3"},
	}

	got, err := svc.FindPages(context.Background(), "MINUTES")

	if err != nil {
		t.Fatalf("FindPages: %v", err)
	}
	assertSummariesEqual(t, got, want)
}

// 条件: ゴミ箱にあるページと、期限（PurgeAt）を過ぎたゴミ箱のページがある。
// 期待: どちらも一覧に含まれず、通常のページだけが Order 順で返る。
func TestListPages_TrashedPage_Excluded(t *testing.T) {
	svc, store := newTestService()
	kept := mustCreatePage(t, svc, "残る", "a2")
	trashed := mustCreatePage(t, svc, "ゴミ箱", "a0")
	expired := mustCreatePage(t, svc, "期限切れ", "a1")
	trashMarks := map[workspace.PageID]*workspace.TrashMark{
		trashed.ID: {DeletedAt: fixedNow, DeletedBy: editor, PurgeAt: fixedNow.Add(workspace.TrashRetention)},
		expired.ID: {DeletedAt: fixedNow.Add(-2 * workspace.TrashRetention), DeletedBy: editor, PurgeAt: fixedNow.Add(-workspace.TrashRetention)},
	}
	for id, mark := range trashMarks {
		trashPage(t, store, id, mark)
	}
	want := []workspace.PageSummary{{ID: kept.ID, Title: "残る", Order: "a2"}}

	got, err := svc.ListPages(context.Background())

	if err != nil {
		t.Fatalf("ListPages: %v", err)
	}
	assertSummariesEqual(t, got, want)
}

// 条件: Order が同じページを 2 つ作る（GSI1 の結果整合で起こりうる）。
// 期待: ListPages は ID の昇順に並べる。
func TestListPages_SameOrder_SortsById(t *testing.T) {
	svc, _ := newTestService()
	first := mustCreatePage(t, svc, "一つ目", "a0")
	second := mustCreatePage(t, svc, "二つ目", "a0")
	byID := map[workspace.PageID]workspace.PageSummary{
		first.ID:  {ID: first.ID, Title: "一つ目", Order: "a0"},
		second.ID: {ID: second.ID, Title: "二つ目", Order: "a0"},
	}
	want := []workspace.PageSummary{byID[first.ID], byID[second.ID]}
	if second.ID < first.ID {
		want = []workspace.PageSummary{byID[second.ID], byID[first.ID]}
	}

	got, err := svc.ListPages(context.Background())

	if err != nil {
		t.Fatalf("ListPages: %v", err)
	}
	assertSummariesEqual(t, got, want)
}
