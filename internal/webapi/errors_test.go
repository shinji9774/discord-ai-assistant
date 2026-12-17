package webapi_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/workspace"
)

func TestWriteError_EachError_MapsToStatusAndApiError(t *testing.T) {
	// 条件: workspace・webauth のエラーと、JSON の解析失敗、想定外のエラー。
	// 内容: HTTP ステータスと ApiError の本文が、設計書の対応表どおりになる。
	//       latest を持つのは ConflictError だけ。500 の本文は内部のエラーの詳細を含まない。
	latestPage := workspace.Page{
		PageMeta: workspace.PageMeta{ID: "p1", Title: "題", Order: "a0"},
		Content:  json.RawMessage(`[{"type":"paragraph"}]`),
		Version:  3,
	}
	var syntaxErr error = json.Unmarshal([]byte("{"), new(any))
	const (
		internalDetail = "dynamo: connection refused"
		messageConfl   = "他の人の変更と衝突しました。"
	)
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{"未ログイン", webauth.ErrUnauthenticated, http.StatusUnauthorized,
			`{"code":"unauthenticated","message":"ログインしてください。"}`},
		{"参加者でない", webauth.ErrNotMember, http.StatusForbidden,
			`{"code":"not_member","message":"このサーバーの参加者ではありません。"}`},
		{"ErrNotFound", workspace.ErrNotFound, http.StatusNotFound,
			`{"code":"not_found","message":"見つかりません。"}`},
		{"ErrConflict", workspace.ErrConflict, http.StatusConflict,
			`{"code":"conflict","message":"` + messageConfl + `"}`},
		{"ConflictError は latest を持つ", &workspace.ConflictError{Latest: latestPage}, http.StatusConflict,
			`{"code":"conflict","message":"` + messageConfl + `","latest":` +
				`{"id":"p1","title":"題","order":"a0","content":[{"type":"paragraph"}],"version":3,"inTrash":false}}`},
		{"ConflictError をラップしても latest を持つ", fmt.Errorf("保存: %w", &workspace.ConflictError{Latest: latestPage}), http.StatusConflict,
			`{"code":"conflict","message":"` + messageConfl + `","latest":` +
				`{"id":"p1","title":"題","order":"a0","content":[{"type":"paragraph"}],"version":3,"inTrash":false}}`},
		{"CellConflictError は latest を持たない", &workspace.CellConflictError{Latest: workspace.Cell{Version: 2}}, http.StatusConflict,
			`{"code":"conflict","message":"` + messageConfl + `"}`},
		{"ErrRowLimit", workspace.ErrRowLimit, http.StatusConflict,
			`{"code":"row_limit","message":"行数の上限に達しています。"}`},
		{"ErrTooLarge", workspace.ErrTooLarge, http.StatusRequestEntityTooLarge,
			`{"code":"too_large","message":"サイズの上限を超えています。"}`},
		{"ErrInTrash", workspace.ErrInTrash, http.StatusConflict,
			`{"code":"in_trash","message":"ゴミ箱にあるため変更できません。"}`},
		{"InvalidValueError は Reason を message にする", &workspace.InvalidValueError{Reason: "日付の形式が正しくありません"}, http.StatusBadRequest,
			`{"code":"invalid_value","message":"日付の形式が正しくありません"}`},
		{"要求の本文が上限を超えた", &http.MaxBytesError{Limit: 1}, http.StatusRequestEntityTooLarge,
			`{"code":"too_large","message":"サイズの上限を超えています。"}`},
		{"JSON の解析失敗", webapi.BadRequest(syntaxErr), http.StatusBadRequest,
			`{"code":"bad_request","message":"リクエストの形式が正しくありません。"}`},
		{"それ以外は 500 で詳細を返さない", errors.New(internalDetail), http.StatusInternalServerError,
			`{"code":"internal","message":"サーバーでエラーが発生しました。"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			var logs strings.Builder
			logger := slog.New(slog.NewJSONHandler(&logs, nil))

			webapi.WriteError(rec, logger, tc.err)

			got := rec.Result()
			body, _ := io.ReadAll(got.Body)
			if got.StatusCode != tc.wantStatus || strings.TrimSpace(string(body)) != tc.wantBody {
				t.Fatalf("want %d %s, got %d %s", tc.wantStatus, tc.wantBody, got.StatusCode, body)
			}
			if got.Header.Get("Content-Type") != "application/json" {
				t.Fatalf("Content-Type: %q", got.Header.Get("Content-Type"))
			}
		})
	}
}

func TestWriteError_UnexpectedError_LogsDetailButNotInBody(t *testing.T) {
	// 条件: 想定外のエラー。
	// 内容: 詳細はログに出し、応答の本文には出さない。
	const internalDetail = "dynamo: connection refused"
	rec := httptest.NewRecorder()
	var logs strings.Builder
	logger := slog.New(slog.NewJSONHandler(&logs, nil))

	webapi.WriteError(rec, logger, errors.New(internalDetail))

	if !strings.Contains(logs.String(), internalDetail) || strings.Contains(bodyOf(rec), internalDetail) {
		t.Fatalf("logs %s, body %s", logs.String(), bodyOf(rec))
	}
}

func TestActorOf_Session_ReturnsActorWithUserIDAndName(t *testing.T) {
	// 条件: ログイン中のセッション。
	// 内容: 利用者 ID と表示名を持つ workspace.Actor になる。
	session := webauth.Session{UserID: "u1", DisplayName: "alice", IsStaff: true}

	got := webapi.ActorOf(session)

	want := workspace.Actor{UserID: "u1", Name: "alice"}
	if got != want {
		t.Fatalf("want %+v, got %+v", want, got)
	}
}
