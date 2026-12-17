package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"discord-ai-assistant/internal/workspace"
)

var (
	// trashedMark は fixedNow（2026-12-16 09:00）に Service が付けるはずの DeletedAt。
	trashedMark = workspace.TrashMark{
		DeletedAt: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC),
		DeletedBy: editor,
		PurgeAt:   time.Date(2027, 1, 15, 9, 0, 0, 0, time.UTC),
	}
)

func assertTrashItemsEqual(t *testing.T, got, want []workspace.TrashItem) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("trash = %+v, want %+v", got, want)
	}
}

// mustTrashPage は Service を通してページをゴミ箱に移す。
func mustTrashPage(t *testing.T, svc *workspace.Service, id workspace.PageID) {
	t.Helper()
	if err := svc.TrashPage(context.Background(), editor, id); err != nil {
		t.Fatalf("TrashPage: %v", err)
	}
}

// mustTrashTable は Service を通して表をゴミ箱に移す。
func mustTrashTable(t *testing.T, svc *workspace.Service, id workspace.TableID) {
	t.Helper()
	if err := svc.TrashTable(context.Background(), editor, id); err != nil {
		t.Fatalf("TrashTable: %v", err)
	}
}

// 条件: 本文のあるページをゴミ箱に移し、その後戻す。
// 期待: 検索に再び現れる。
func TestTrashPage_ThenRestore_ReappearsInListAndSearch(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "議事録", "a0")
	mustSavePageBody(t, svc, created, "復元される本文")
	mustTrashPage(t, svc, created.ID)
	if err := svc.RestorePage(context.Background(), created.ID); err != nil {
		t.Fatalf("RestorePage: %v", err)
	}

	got, err := svc.Search(context.Background(), "復元", 10)

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertHitsEqual(t, got, []workspace.SearchHit{{PageID: created.ID, Title: "議事録", Snippet: "復元される本文\n"}})
}

// 条件: ページをゴミ箱に移し、その後戻す。
// 期待: ページ一覧に再び現れる。
func TestRestorePage_Trashed_ReappearsInListPages(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "議事録", "a0")
	mustTrashPage(t, svc, created.ID)
	if err := svc.RestorePage(context.Background(), created.ID); err != nil {
		t.Fatalf("RestorePage: %v", err)
	}

	got, err := svc.ListPages(context.Background())

	if err != nil {
		t.Fatalf("ListPages: %v", err)
	}
	assertSummariesEqual(t, got, []workspace.PageSummary{{ID: created.ID, Title: "議事録", Order: "a0"}})
}

// 条件: 本文のあるページをゴミ箱に移す。
// 期待: ページ一覧から消える。
func TestTrashPage_Trashed_ExcludedFromListPages(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "議事録", "a0")
	mustTrashPage(t, svc, created.ID)

	got, err := svc.ListPages(context.Background())

	if err != nil {
		t.Fatalf("ListPages: %v", err)
	}
	assertSummariesEqual(t, got, []workspace.PageSummary{})
}

// 条件: 本文のあるページをゴミ箱に移す。
// 期待: 本文に一致する検索の結果から消える。
func TestTrashPage_Trashed_ExcludedFromSearch(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "議事録", "a0")
	mustSavePageBody(t, svc, created, "復元される本文")
	mustTrashPage(t, svc, created.ID)

	got, err := svc.Search(context.Background(), "復元", 10)

	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	assertHitsEqual(t, got, nil)
}

// 条件: ページを、操作者と時刻（clock 固定）を指定してゴミ箱に移す。
// 期待: GetPage は削除日時、削除した人、削除から 30 日後の PurgeAt を持つ Trash を返す。
func TestTrashPage_Trashed_GetPageReturnsTrashMark(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "議事録", "a0")
	mustTrashPage(t, svc, created.ID)

	got, err := svc.GetPage(context.Background(), created.ID)

	if err != nil {
		t.Fatalf("GetPage: %v", err)
	}
	if !reflect.DeepEqual(got.Trash, &trashedMark) {
		t.Errorf("Trash = %+v, want %+v", got.Trash, &trashedMark)
	}
}

// 条件: ページが埋め込んでいる表をゴミ箱に移し、その後戻す。
// 期待: 埋め込んでいたページが Placements に返る。
func TestTrashTable_ThenRestore_PlacementReturns(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	page := mustCreatePage(t, svc, "売上報告", "a0")
	body := json.RawMessage(`[{"id":"1","type":"tableView","props":{"tableId":"` + string(table.ID) + `"},"children":[]}]`)
	if _, err := svc.SavePage(context.Background(), editor, workspace.SavePageInput{ID: page.ID, Title: page.Title, Content: body, BaseVersion: page.Version}); err != nil {
		t.Fatalf("SavePage: %v", err)
	}
	mustTrashTable(t, svc, table.ID)
	if err := svc.RestoreTable(context.Background(), table.ID); err != nil {
		t.Fatalf("RestoreTable: %v", err)
	}

	got, err := svc.Placements(context.Background(), table.ID)

	if err != nil {
		t.Fatalf("Placements: %v", err)
	}
	assertSummariesEqual(t, got, []workspace.PageSummary{{ID: page.ID, Title: "売上報告", Order: "a0"}})
}

// 条件: 表をゴミ箱に移す。
// 期待: 表の一覧から消える。
func TestTrashTable_Trashed_ExcludedFromListTables(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	mustTrashTable(t, svc, table.ID)

	got, err := svc.ListTables(context.Background())

	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	if want := []workspace.TableSummary{}; !reflect.DeepEqual(got, want) {
		t.Errorf("tables = %+v, want %+v", got, want)
	}
}

// 条件: 表をゴミ箱に移し、その後戻す。
// 期待: 表の一覧に再び現れる。
func TestRestoreTable_Trashed_ReappearsInListTables(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	mustTrashTable(t, svc, table.ID)
	if err := svc.RestoreTable(context.Background(), table.ID); err != nil {
		t.Fatalf("RestoreTable: %v", err)
	}

	got, err := svc.ListTables(context.Background())

	if err != nil {
		t.Fatalf("ListTables: %v", err)
	}
	if want := []workspace.TableSummary{{ID: table.ID, Name: salesTableName}}; !reflect.DeepEqual(got, want) {
		t.Errorf("tables = %+v, want %+v", got, want)
	}
}

// 条件: ゴミ箱にある表の名前で、ビューを探す。
// 期待: ゴミ箱でない表のビューだけが返る。
func TestFindViews_TrashedTable_Excluded(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	mustTrashTable(t, svc, table.ID)
	active := mustCreateTable(t, svc, "売上予定")
	activeView := mustGetTable(t, svc, active.ID).Views[0]

	got, err := svc.FindViews(context.Background(), salesTableName)

	if err != nil {
		t.Fatalf("FindViews: %v", err)
	}
	want := []workspace.ViewRef{{TableID: active.ID, TableName: "売上予定", ViewID: activeView.ID, ViewName: allViewName}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("views = %+v, want %+v", got, want)
	}
}

// 条件: 表を埋め込んだページをゴミ箱に移す。
// 期待: Placements に返らない。
func TestPlacements_TrashedPage_Excluded(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	page := mustCreatePage(t, svc, "売上報告", "a0")
	body := json.RawMessage(`[{"id":"1","type":"tableView","props":{"tableId":"` + string(table.ID) + `"},"children":[]}]`)
	if _, err := svc.SavePage(context.Background(), editor, workspace.SavePageInput{ID: page.ID, Title: page.Title, Content: body, BaseVersion: page.Version}); err != nil {
		t.Fatalf("SavePage: %v", err)
	}
	mustTrashPage(t, svc, page.ID)

	got, err := svc.Placements(context.Background(), table.ID)

	if err != nil {
		t.Fatalf("Placements: %v", err)
	}
	assertSummariesEqual(t, got, []workspace.PageSummary{})
}

// 条件: ゴミ箱に、期限内のページ、期限内の表、期限（PurgeAt）を過ぎたページがある。
// 期待: 期限を過ぎたものは除かれ、残りは削除が新しい順に返る。
func TestListTrash_PastPurgeAt_Excluded(t *testing.T) {
	svc, store := newTestService()
	older := mustCreatePage(t, svc, "古い削除", "a0")
	expired := mustCreatePage(t, svc, "期限切れ", "a1")
	table := mustCreateTable(t, svc, salesTableName)
	olderMark := workspace.TrashMark{DeletedAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), DeletedBy: editor, PurgeAt: time.Date(2027, 1, 9, 9, 0, 0, 0, time.UTC)}
	newerMark := workspace.TrashMark{DeletedAt: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC), DeletedBy: editor, PurgeAt: time.Date(2027, 1, 11, 9, 0, 0, 0, time.UTC)}
	expiredMark := workspace.TrashMark{DeletedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC), DeletedBy: editor, PurgeAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	trashPage(t, store, older.ID, &olderMark)
	trashPage(t, store, expired.ID, &expiredMark)
	if err := store.SetTableTrash(context.Background(), table.ID, &newerMark); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}

	got, err := svc.ListTrash(context.Background())

	if err != nil {
		t.Fatalf("ListTrash: %v", err)
	}
	assertTrashItemsEqual(t, got, []workspace.TrashItem{
		{Kind: workspace.TrashTable, ID: string(table.ID), Name: salesTableName, Mark: newerMark},
		{Kind: workspace.TrashPage, ID: string(older.ID), Name: "古い削除", Mark: olderMark},
	})
}

// 条件: 既にゴミ箱にあるページを、もう一度ゴミ箱に移す。
// 期待: ErrInTrash が返る。
func TestTrashPage_AlreadyInTrash_ReturnsErrInTrash(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "議事録", "a0")
	if err := svc.TrashPage(context.Background(), editor, created.ID); err != nil {
		t.Fatalf("TrashPage: %v", err)
	}

	err := svc.TrashPage(context.Background(), editor, created.ID)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: ゴミ箱にないページを戻す。
// 期待: エラーなく何もせず、ページは一覧に残る。
func TestRestorePage_NotInTrash_DoesNothing(t *testing.T) {
	svc, _ := newTestService()
	created := mustCreatePage(t, svc, "議事録", "a0")

	err := svc.RestorePage(context.Background(), created.ID)

	if err != nil {
		t.Fatalf("RestorePage: %v", err)
	}
	listed, listErr := svc.ListPages(context.Background())
	if listErr != nil {
		t.Fatalf("ListPages: %v", listErr)
	}
	assertSummariesEqual(t, listed, []workspace.PageSummary{{ID: created.ID, Title: "議事録", Order: "a0"}})
}

// 条件: 期限（PurgeAt）を過ぎたページを戻す。
// 期待: ErrNotFound が返る。
func TestRestorePage_PastPurgeAt_ReturnsErrNotFound(t *testing.T) {
	svc, store := newTestService()
	page := mustCreatePage(t, svc, "期限切れ", "a0")
	trashPage(t, store, page.ID, &workspace.TrashMark{DeletedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC), PurgeAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)})

	err := svc.RestorePage(context.Background(), page.ID)

	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// 条件: 期限（PurgeAt）を過ぎた表を戻す。
// 期待: ErrNotFound が返る。
func TestRestoreTable_PastPurgeAt_ReturnsErrNotFound(t *testing.T) {
	svc, store := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	expiredMark := &workspace.TrashMark{DeletedAt: time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC), PurgeAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	if err := store.SetTableTrash(context.Background(), table.ID, expiredMark); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}

	err := svc.RestoreTable(context.Background(), table.ID)

	if !errors.Is(err, workspace.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// 条件: 期限（PurgeAt）が fixedNow ちょうどのページと表、1 ナノ秒前のページと表がある。
// 期待: ちょうどのものは残り、1 ナノ秒過ぎたものは除かれる（削除が新しい順）。
func TestListTrash_PurgeAtBoundary_KeepsExactAndExcludesOneNanosecondPast(t *testing.T) {
	svc, store := newTestService()
	exactPage := mustCreatePage(t, svc, "期限ちょうど", "a0")
	pastPage := mustCreatePage(t, svc, "期限を過ぎたページ", "a1")
	exactTable := mustCreateTable(t, svc, "期限ちょうどの表")
	pastTable := mustCreateTable(t, svc, "期限を過ぎた表")
	exactMark := workspace.TrashMark{DeletedAt: time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC), DeletedBy: editor, PurgeAt: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)}
	pastMark := workspace.TrashMark{DeletedAt: time.Date(2026, 11, 16, 8, 0, 0, 0, time.UTC), DeletedBy: editor, PurgeAt: time.Date(2026, 12, 16, 8, 59, 59, 999999999, time.UTC)}
	trashPage(t, store, exactPage.ID, &exactMark)
	trashPage(t, store, pastPage.ID, &pastMark)
	if err := store.SetTableTrash(context.Background(), exactTable.ID, &exactMark); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}
	if err := store.SetTableTrash(context.Background(), pastTable.ID, &pastMark); err != nil {
		t.Fatalf("SetTableTrash: %v", err)
	}

	got, err := svc.ListTrash(context.Background())

	if err != nil {
		t.Fatalf("ListTrash: %v", err)
	}
	assertTrashItemsEqual(t, got, []workspace.TrashItem{
		{Kind: workspace.TrashPage, ID: string(exactPage.ID), Name: "期限ちょうど", Mark: exactMark},
		{Kind: workspace.TrashTable, ID: string(exactTable.ID), Name: "期限ちょうどの表", Mark: exactMark},
	})
}

// 条件: 既にゴミ箱にある表を、もう一度ゴミ箱に移す。
// 期待: ErrInTrash が返る。
func TestTrashTable_AlreadyInTrash_ReturnsErrInTrash(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)
	mustTrashTable(t, svc, table.ID)

	err := svc.TrashTable(context.Background(), editor, table.ID)

	if !errors.Is(err, workspace.ErrInTrash) {
		t.Errorf("err = %v, want ErrInTrash", err)
	}
}

// 条件: ゴミ箱にない表を戻す。
// 期待: エラーなく何もせず、表は一覧に残る。
func TestRestoreTable_NotInTrash_DoesNothing(t *testing.T) {
	svc, _ := newTestService()
	table := mustCreateTable(t, svc, salesTableName)

	err := svc.RestoreTable(context.Background(), table.ID)

	if err != nil {
		t.Fatalf("RestoreTable: %v", err)
	}
	listed, listErr := svc.ListTables(context.Background())
	if listErr != nil {
		t.Fatalf("ListTables: %v", listErr)
	}
	if want := []workspace.TableSummary{{ID: table.ID, Name: salesTableName}}; !reflect.DeepEqual(listed, want) {
		t.Errorf("tables = %+v, want %+v", listed, want)
	}
}
