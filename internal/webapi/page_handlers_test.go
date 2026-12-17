package webapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/webauth"
)

const (
	pathPages = "/api/pages"

	emptyContent     = `[]`
	paragraphContent = `[{"type":"paragraph"}]`
	pageTitle        = "議事録"
	firstOrder       = "a0"
	secondOrder      = "a1"

	// 要求の本文の上限（1 MiB）。webapi の requestBodyLimit と同じ値。
	bodyLimitBytes = 1 << 20
	// ドメインの上限（350KB）を超え、本文の上限（1 MiB）には収まる大きさ。
	overDomainLimitBytes = 400 * 1024

	messageConflictText = "他の人の変更と衝突しました。"
	messageInTrashText  = "ゴミ箱にあるため変更できません。"
	messageForbidden    = "この操作を行う権限がありません。"
	messageTooLargeText = "サイズの上限を超えています。"
	messageBadRequest   = "リクエストの形式が正しくありません。"
	messageNotFoundText = "見つかりません。"
	messageInvalidOrder = "並び順の値が正しくありません"
)

func pagePath(id string) string { return pathPages + "/" + id }

func putBody(title, content string, baseVersion int) string {
	return fmt.Sprintf(`{"title":%q,"content":%s,"baseVersion":%d}`, title, content, baseVersion)
}

// mustJSON は v を、応答の本文と同じ形（Encoder の出力から末尾の改行を除いたもの）にする。
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	// bodyOf は本文を読み切るため、後で bodyOf と比較できるよう、記録した本文を直接読む。
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("本文を解析できません: %v: %s", err, rec.Body.String())
	}
	return v
}

func assertResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantBody string) {
	t.Helper()
	if rec.Code != wantStatus || bodyOf(rec) != wantBody {
		t.Fatalf("want %d %s, got %d %s", wantStatus, wantBody, rec.Code, bodyOf(rec))
	}
}

// createPage は Arrange 用に、API でページを作って返す。
func (s *testServer) createPage(t *testing.T, c *http.Cookie, body string) webapi.PageDTO {
	t.Helper()
	rec := s.Do(http.MethodPost, pathPages, asStaff(c), withBody(body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("ページの作成: %d %s", rec.Code, bodyOf(rec))
	}
	return decodeJSON[webapi.PageDTO](t, rec)
}

// savePage は Arrange 用に、API でページを保存して返す。
func (s *testServer) savePage(t *testing.T, c *http.Cookie, id, body string) webapi.PageDTO {
	t.Helper()
	rec := s.Do(http.MethodPut, pagePath(id), asStaff(c), withBody(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("ページの保存: %d %s", rec.Code, bodyOf(rec))
	}
	return decodeJSON[webapi.PageDTO](t, rec)
}

// trashPage は Arrange 用に、API でページをゴミ箱へ移す。
func (s *testServer) trashPage(t *testing.T, c *http.Cookie, id string) {
	t.Helper()
	rec := s.Do(http.MethodDelete, pagePath(id), asStaff(c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ページの削除: %d %s", rec.Code, bodyOf(rec))
	}
}

func TestPageLifecycle_Staff_CreateSaveTrashSucceed(t *testing.T) {
	// 条件: スタッフがページを作り、保存し、ゴミ箱へ移す（1.4）。順序のある使用シナリオ。
	// 内容: 作成は 201、保存は 200、削除は 204 になる。作成と保存は PageDTO 全体を返す。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	created := s.Do(http.MethodPost, pathPages, asStaff(staff), withBody(`{"title":"題","order":"a0"}`))

	createdPage := decodeJSON[webapi.PageDTO](t, created)
	assertResponse(t, created, http.StatusCreated, mustJSON(t, webapi.PageDTO{
		ID: createdPage.ID, Title: "題", Order: firstOrder, Content: json.RawMessage(emptyContent), Version: 1,
	}))

	saved := s.Do(http.MethodPut, pagePath(createdPage.ID), asStaff(staff), withBody(putBody(pageTitle, paragraphContent, 1)))

	assertResponse(t, saved, http.StatusOK, mustJSON(t, webapi.PageDTO{
		ID: createdPage.ID, Title: pageTitle, Order: firstOrder, Content: json.RawMessage(paragraphContent), Version: 2,
	}))

	trashed := s.Do(http.MethodDelete, pagePath(createdPage.ID), asStaff(staff))

	assertResponse(t, trashed, http.StatusNoContent, "")
}

func TestCreatePage_NoBody_CreatesUntitledPage(t *testing.T) {
	// 条件: 本文なしで POST する（title・order は省略できる）。
	// 内容: 題名が空で本文が空のページが 201 で作られる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodPost, pathPages, asStaff(staff))

	page := decodeJSON[webapi.PageDTO](t, rec)
	assertResponse(t, rec, http.StatusCreated, mustJSON(t, webapi.PageDTO{
		ID: page.ID, Title: "", Order: page.Order, Content: json.RawMessage(emptyContent), Version: 1,
	}))
}

func TestGetPage_MemberReadsPage_ReturnsPageWithContent(t *testing.T) {
	// 条件: スタッフが作った本文つきのページを、一般の参加者が読む（読み出しは参加者に許す）。
	// 内容: 本文と version を含む PageDTO が 200 で返る。
	s := newTestServer(t)
	created := s.createPage(t, s.StaffCookie(t), `{"title":"題","order":"a0"}`)
	saved := s.savePage(t, s.StaffCookie(t), created.ID, putBody(pageTitle, paragraphContent, 1))
	member := s.MemberCookie(t)

	rec := s.Do(http.MethodGet, pagePath(saved.ID), withCookie(member))

	assertResponse(t, rec, http.StatusOK, mustJSON(t, saved))
}

func TestGetPage_UnknownID_Returns404NotFound(t *testing.T) {
	// 条件: 存在しない id を読む。
	// 内容: 404 not_found になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodGet, pagePath("no-such-page"), withCookie(staff))

	assertResponse(t, rec, http.StatusNotFound, mustJSON(t, webapi.ApiError{Code: webapi.CodeNotFound, Message: messageNotFoundText}))
}

func TestListPages_DoesNotIncludeContent(t *testing.T) {
	// 条件: 本文のあるページが 1 件ある（2.8）。
	// 内容: 一覧は id、title、order だけを持ち、本文を含まない。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	s.savePage(t, staff, created.ID, putBody(pageTitle, paragraphContent, 1))

	rec := s.Do(http.MethodGet, pathPages, withCookie(staff))

	assertResponse(t, rec, http.StatusOK, mustJSON(t, []webapi.PageSummaryDTO{
		{ID: created.ID, Title: pageTitle, Order: firstOrder},
	}))
}

func TestListPages_NoPages_ReturnsEmptyArray(t *testing.T) {
	// 条件: ページが 1 件も無い。
	// 内容: null ではなく空の配列を返す。
	s := newTestServer(t)
	staff := s.StaffCookie(t)

	rec := s.Do(http.MethodGet, pathPages, withCookie(staff))

	assertResponse(t, rec, http.StatusOK, `[]`)
}

func TestPutPage_StaleBaseVersion_Returns409WithLatest(t *testing.T) {
	// 条件: 他の人が先に保存して version が進んでいる（3.1）。
	// 内容: 409 conflict で、最新のページを latest に入れて返す。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	latest := s.savePage(t, staff, created.ID, putBody(pageTitle, paragraphContent, 1))

	rec := s.Do(http.MethodPut, pagePath(created.ID), asStaff(staff), withBody(putBody("自分の題", emptyContent, 1)))

	assertResponse(t, rec, http.StatusConflict, mustJSON(t, webapi.ApiError{
		Code: webapi.CodeConflict, Message: messageConflictText, Latest: &latest,
	}))
}

func TestPutPage_OverLimit_Returns413TooLarge(t *testing.T) {
	// 条件: 本文が 350KB を超え、要求の本文の上限（1 MiB）には収まる。
	// 内容: ドメインの ErrTooLarge により 413 too_large になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	oversized := `"` + strings.Repeat("a", overDomainLimitBytes) + `"`

	rec := s.Do(http.MethodPut, pagePath(created.ID), asStaff(staff), withBody(putBody(pageTitle, oversized, 1)))

	assertResponse(t, rec, http.StatusRequestEntityTooLarge, mustJSON(t, webapi.ApiError{Code: webapi.CodeTooLarge, Message: messageTooLargeText}))
}

func TestPutPage_BodyOver1MiB_Returns413TooLarge(t *testing.T) {
	// 条件: 要求の本文が 1 MiB を超える。
	// 内容: 本文を読み切らず 413 too_large になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	oversized := putBody(strings.Repeat("a", bodyLimitBytes+1), emptyContent, 1)

	rec := s.Do(http.MethodPut, pagePath(created.ID), asStaff(staff), withBody(oversized))

	assertResponse(t, rec, http.StatusRequestEntityTooLarge, mustJSON(t, webapi.ApiError{Code: webapi.CodeTooLarge, Message: messageTooLargeText}))
}

func TestPutPage_MalformedJSON_Returns400BadRequest(t *testing.T) {
	// 条件: 本文が JSON として解析できない。
	// 内容: 500 ではなく 400 bad_request になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)

	rec := s.Do(http.MethodPut, pagePath(created.ID), asStaff(staff), withBody(`{`))

	assertResponse(t, rec, http.StatusBadRequest, mustJSON(t, webapi.ApiError{Code: webapi.CodeBadRequest, Message: messageBadRequest}))
}

func TestPutPage_TrashedPage_Returns409InTrash(t *testing.T) {
	// 条件: ゴミ箱にあるページを保存する。
	// 内容: 409 in_trash になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	s.trashPage(t, staff, created.ID)

	rec := s.Do(http.MethodPut, pagePath(created.ID), asStaff(staff), withBody(putBody(pageTitle, emptyContent, 1)))

	assertResponse(t, rec, http.StatusConflict, mustJSON(t, webapi.ApiError{Code: webapi.CodeInTrash, Message: messageInTrashText}))
}

func TestPutPage_StaffRoleRemovedAfter10Minutes_Returns403(t *testing.T) {
	// 条件: ログイン後にスタッフのロールを外され、再確認の間隔（10 分）を過ぎる。
	// 内容: 保存が 403 forbidden で拒否される。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	s.Members.SetMembers(guildmember.Member{UserID: staffUserID, DisplayName: staffName})
	s.Advance(webauth.RecheckInterval + time.Second)

	rec := s.Do(http.MethodPut, pagePath(created.ID), asStaff(staff), withBody(putBody(pageTitle, emptyContent, 1)))

	assertResponse(t, rec, http.StatusForbidden, mustJSON(t, webapi.ApiError{Code: webapi.CodeForbidden, Message: messageForbidden}))
}

func TestPatchPageOrder_Staff_Returns204(t *testing.T) {
	// 条件: スタッフが並び順を変える。
	// 内容: 204 になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)

	rec := s.Do(http.MethodPatch, pagePath(created.ID)+"/order", asStaff(staff), withBody(`{"order":"a1"}`))

	assertResponse(t, rec, http.StatusNoContent, "")
}

func TestPatchPageOrder_Staff_ListReflectsNewOrder(t *testing.T) {
	// 条件: 2 件のページの並び順を入れ替える。
	// 内容: 一覧が新しい order の順で返る。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	first := s.createPage(t, staff, `{"title":"一つ目","order":"a0"}`)
	second := s.createPage(t, staff, `{"title":"二つ目","order":"a1"}`)
	s.Do(http.MethodPatch, pagePath(first.ID)+"/order", asStaff(staff), withBody(`{"order":"a2"}`))

	rec := s.Do(http.MethodGet, pathPages, withCookie(staff))

	assertResponse(t, rec, http.StatusOK, mustJSON(t, []webapi.PageSummaryDTO{
		{ID: second.ID, Title: "二つ目", Order: secondOrder},
		{ID: first.ID, Title: "一つ目", Order: "a2"},
	}))
}

func TestPatchPageOrder_InvalidKey_Returns400InvalidValue(t *testing.T) {
	// 条件: 並び順として不正なキー（"~"）を PATCH する。
	// 内容: 400 invalid_value になる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)

	rec := s.Do(http.MethodPatch, pagePath(created.ID)+"/order", asStaff(staff), withBody(`{"order":"~"}`))

	assertResponse(t, rec, http.StatusBadRequest, mustJSON(t, webapi.ApiError{Code: webapi.CodeInvalidValue, Message: messageInvalidOrder}))
}

func TestPostPage_AfterInvalidReorderAttempt_Returns201(t *testing.T) {
	// 条件: 不正なキーの PATCH が拒否された後に、order を省略してページを作る。
	// 内容: 不正なキーが保存されていないため、500 にならず 201 で作れる。
	s := newTestServer(t)
	staff := s.StaffCookie(t)
	created := s.createPage(t, staff, `{"title":"題","order":"a0"}`)
	s.Do(http.MethodPatch, pagePath(created.ID)+"/order", asStaff(staff), withBody(`{"order":"~"}`))

	rec := s.Do(http.MethodPost, pathPages, asStaff(staff), withBody(`{"title":"次"}`))

	if rec.Code != http.StatusCreated {
		t.Fatalf("want 201, got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestDeletePage_Member_Returns403Forbidden(t *testing.T) {
	// 条件: スタッフでない参加者が削除する。
	// 内容: 403 forbidden になり、ページは残る。
	s := newTestServer(t)
	created := s.createPage(t, s.StaffCookie(t), `{"title":"題","order":"a0"}`)
	member := s.MemberCookie(t)

	rec := s.Do(http.MethodDelete, pagePath(created.ID), asStaff(member))

	assertResponse(t, rec, http.StatusForbidden, mustJSON(t, webapi.ApiError{Code: webapi.CodeForbidden, Message: messageForbidden}))
}
