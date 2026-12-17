package webapi_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"discord-ai-assistant/internal/webauth"
)

const (
	unauthenticatedBody = `{"code":"unauthenticated","message":"ログインしてください。"}`
	forbiddenBody       = `{"code":"forbidden","message":"この操作を行う権限がありません。"}`
	notMemberBody       = `{"code":"not_member","message":"このサーバーの参加者ではありません。"}`
	foreignOrigin       = "https://evil.example"
	mePath              = "/api/me"
)

func TestAPI_NoSession_Returns401WithoutContent(t *testing.T) {
	// 条件: セッション Cookie が無い要求（読み出し）。
	// 内容: 401 と ApiError だけを返し、内容は含まない（1.1）。
	s := newTestServer(t)

	rec := s.Do(http.MethodGet, mePath)

	if rec.Code != http.StatusUnauthorized || bodyOf(rec) != unauthenticatedBody {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestAPI_NonStaffWrite_Returns403Forbidden(t *testing.T) {
	// 条件: スタッフでない参加者が、正しい Origin で書き込み（GET 以外）を行う。
	// 内容: 403 forbidden になる（1.3）。
	s := newTestServer(t)

	rec := s.Do(http.MethodPost, mePath, withCookie(s.MemberCookie(t)), withOrigin(webOrigin))

	if rec.Code != http.StatusForbidden || bodyOf(rec) != forbiddenBody {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestAPI_WriteWithForeignOrigin_Returns403Forbidden(t *testing.T) {
	// 条件: スタッフが、Web の URL と違う Origin、または Origin なしで書き込みを行う。
	// 内容: どちらも 403 forbidden になる。
	cases := []struct {
		name string
		opts []func(*request)
	}{
		{"別の Origin", []func(*request){withOrigin(foreignOrigin)}},
		{"Origin なし", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t)
			opts := append([]func(*request){withCookie(s.StaffCookie(t))}, tc.opts...)

			rec := s.Do(http.MethodPost, mePath, opts...)

			if rec.Code != http.StatusForbidden || bodyOf(rec) != forbiddenBody {
				t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
			}
		})
	}
}

func TestAPI_StaffWriteWithOwnOrigin_PassesMiddleware(t *testing.T) {
	// 条件: スタッフが、Web の URL と同じ Origin で書き込みを行う（/api/me に書き込みの経路は無い）。
	// 内容: ミドルウェアは通り、ルーティングの 405 になる（403 ではない）。
	s := newTestServer(t)

	rec := s.Do(http.MethodPost, mePath, withCookie(s.StaffCookie(t)), withOrigin(webOrigin))

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestAPI_NonStaffRead_ReturnsOK(t *testing.T) {
	// 条件: スタッフでない参加者が、Origin なしで読み出し（GET）を行う。
	// 内容: 200 になる（読み出しは参加者なら誰でもできる）。
	s := newTestServer(t)

	rec := s.Do(http.MethodGet, mePath, withCookie(s.MemberCookie(t)))

	if rec.Code != http.StatusOK {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestAPI_MemberLeftAfterRecheck_Returns403NotMember(t *testing.T) {
	// 条件: ログイン後に参加者でなくなり、再確認の間隔が過ぎてから要求する。
	// 内容: 403 not_member になる（1.5）。
	s := newTestServer(t)
	cookie := s.StaffCookie(t)
	s.Members.SetMembers()
	s.Advance(webauth.RecheckInterval + time.Minute)

	rec := s.Do(http.MethodGet, mePath, withCookie(cookie))

	if rec.Code != http.StatusForbidden || bodyOf(rec) != notMemberBody {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestAPI_SessionExpired_Returns401(t *testing.T) {
	// 条件: ログインから SessionTTL を過ぎてから要求する。
	// 内容: 401 unauthenticated になる（1.7）。
	s := newTestServer(t)
	cookie := s.StaffCookie(t)
	s.Advance(webauth.SessionTTL + time.Minute)

	rec := s.Do(http.MethodGet, mePath, withCookie(cookie))

	if rec.Code != http.StatusUnauthorized || bodyOf(rec) != unauthenticatedBody {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestAPI_Request_LogsMethodPathStatusUserIDAndDuration(t *testing.T) {
	// 条件: ログイン済みのスタッフが /api/me を読む。
	// 内容: メソッド、パス、ステータス、利用者 ID、所要時間をログに出す（時計は固定なので所要時間は 0）。
	//       クエリや本文は出さない。
	s := newTestServer(t)
	cookie := s.StaffCookie(t)

	s.Do(http.MethodGet, mePath+"?q=secret", withCookie(cookie))

	var got map[string]any
	if err := json.Unmarshal(s.Logs.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, s.Logs.String())
	}
	delete(got, "time")
	want := map[string]any{
		"level": "INFO", "msg": "request",
		"method": "GET", "path": "/api/me", "status": float64(200), "user_id": staffUserID, "duration_ms": float64(0),
	}
	if !equalJSON(want, got) {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func equalJSON(want, got map[string]any) bool {
	w, _ := json.Marshal(want)
	g, _ := json.Marshal(got)
	return string(w) == string(g)
}
