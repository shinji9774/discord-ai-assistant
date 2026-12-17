package webapi_test

import (
	"context"
	"net/http"
	"testing"

	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/workspace"
)

const (
	pathTrash        = "/api/trash"
	kindPage         = "page"
	kindTable        = "table"
	trashedTableName = "名簿"
)

func trashRestorePath(kind, id string) string { return pathTrash + "/" + kind + "s/" + id + "/restore" }

func TestListTrash_TrashedPage_ReturnsTrashItem(t *testing.T) {
	// 条件: スタッフがページをゴミ箱へ移した。
	// 内容: 種別、名前、削除者、削除日時、完全削除の日時を持つ 1 件が返る（9.1）。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	s.trashPage(t, staff, created.ID)

	rec := s.Do(http.MethodGet, pathTrash, withCookie(staff))

	assertResponse(t, rec, http.StatusOK, mustJSON(t, []webapi.TrashItemDTO{{
		Kind:      kindPage,
		ID:        created.ID,
		Name:      "題",
		DeletedAt: serverStartTime,
		DeletedBy: webapi.MemberDTO{ID: staffUserID, Name: staffName},
		PurgeAt:   serverStartTime.Add(workspace.TrashRetention),
	}}))
}

func TestListTrash_Empty_ReturnsEmptyArray(t *testing.T) {
	// 条件: ゴミ箱が空。
	// 内容: null ではなく空の配列を返す。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodGet, pathTrash, withCookie(staff))

	assertResponse(t, rec, http.StatusOK, `[]`)
}

func TestRestorePage_FromTrash_AppearsInList(t *testing.T) {
	// 条件: ゴミ箱のページを戻す（9.2）。
	// 内容: ページ一覧にもう一度現れる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	s.trashPage(t, staff, created.ID)
	s.Do(http.MethodPost, trashRestorePath(kindPage, created.ID), asStaff(staff))

	rec := s.Do(http.MethodGet, pathPages, withCookie(staff))

	assertResponse(t, rec, http.StatusOK, mustJSON(t, []webapi.PageSummaryDTO{
		{ID: created.ID, Title: "題", Order: firstOrder},
	}))
}

func TestRestorePage_TrashedPage_Returns204(t *testing.T) {
	// 条件: スタッフがゴミ箱のページを戻す。
	// 内容: 204 になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	s.trashPage(t, staff, created.ID)

	rec := s.Do(http.MethodPost, trashRestorePath(kindPage, created.ID), asStaff(staff))

	assertResponse(t, rec, http.StatusNoContent, "")
}

func TestRestorePage_UnknownID_Returns404NotFound(t *testing.T) {
	// 条件: 存在しないページを戻す。
	// 内容: 404 not_found になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodPost, trashRestorePath(kindPage, "no-such-page"), asStaff(staff))

	assertResponse(t, rec, http.StatusNotFound, mustJSON(t, webapi.ApiError{Code: webapi.CodeNotFound, Message: messageNotFoundText}))
}

// trashedTable は Arrange 用に、ゴミ箱にある表を作って返す。
func (s *testServer) trashedTable(t *testing.T) workspace.Table {
	t.Helper()
	actor := workspace.Actor{UserID: staffUserID, Name: staffName}
	table, err := s.Workspace.CreateTable(context.Background(), actor, trashedTableName)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Workspace.TrashTable(context.Background(), actor, table.ID); err != nil {
		t.Fatal(err)
	}
	return table
}

func TestRestoreTable_TrashedTable_Returns204(t *testing.T) {
	// 条件: スタッフがゴミ箱の表を戻す（9.3）。
	// 内容: 204 になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	table := s.trashedTable(t)

	rec := s.Do(http.MethodPost, trashRestorePath(kindTable, string(table.ID)), asStaff(staff))

	assertResponse(t, rec, http.StatusNoContent, "")
}

func TestRestoreTable_TrashedTable_LeavesTrash(t *testing.T) {
	// 条件: ゴミ箱の表を戻した後（9.3）。
	// 内容: ゴミ箱の一覧が空になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	table := s.trashedTable(t)
	s.Do(http.MethodPost, trashRestorePath(kindTable, string(table.ID)), asStaff(staff))

	rec := s.Do(http.MethodGet, pathTrash, withCookie(staff))

	assertResponse(t, rec, http.StatusOK, `[]`)
}
