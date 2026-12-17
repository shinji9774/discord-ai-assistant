package webapi_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/webauth"
)

const (
	loginPath    = "/api/auth/login"
	callbackPath = "/api/auth/callback"
	logoutPath   = "/api/auth/logout"
	membersPath  = "/api/members"

	stateCookieMaxAgeSeconds = 600
	deletedCookieMaxAge      = -1
	maxAgeZero               = 0
)

// startLogin はログインを始め、state Cookie とその値を返す。
func startLogin(t *testing.T, s *testServer) *http.Cookie {
	t.Helper()
	rec := s.Do(http.MethodGet, loginPath)
	c := cookieNamed(t, rec, webauth.StateCookieName)
	return &http.Cookie{Name: c.Name, Value: c.Value}
}

// loginViaCallback は state Cookie を得て callback まで行い、できたセッション Cookie を返す。
func loginViaCallback(t *testing.T, s *testServer, code string) *http.Cookie {
	t.Helper()
	state := startLogin(t, s)
	rec := s.Do(http.MethodGet, callbackPathFor(code, state.Value), withCookie(state))
	session := cookieNamed(t, rec, webauth.SessionCookieName)
	return &http.Cookie{Name: session.Name, Value: session.Value}
}

func callbackPathFor(code, state string) string {
	return callbackPath + "?code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(state)
}

func TestLogin_Get_SetsStateCookieAndRedirectsToDiscord(t *testing.T) {
	// 条件: ログインを始める。
	// 内容: 乱数の state を HttpOnly・Secure・SameSite=Lax・Path=/・10 分の Cookie に入れ、
	//       同じ state を付けた Discord の認可画面へ 302 でリダイレクトする。
	s := newTestServer(t)

	rec := s.Do(http.MethodGet, loginPath)

	got := cookieNamed(t, rec, webauth.StateCookieName)
	want := http.Cookie{
		Name: webauth.StateCookieName, Value: got.Value, Path: "/", MaxAge: stateCookieMaxAgeSeconds,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	location := rec.Header().Get("Location")
	wantLocation := s.Auth.LoginURL(got.Value)
	if got.Value == "" || !reflect.DeepEqual(got, want) || rec.Code != http.StatusFound || location != wantLocation {
		t.Fatalf("cookie %+v, status %d, location %s (want %s)", got, rec.Code, location, wantLocation)
	}
}

func TestCallback_Success_SetsSessionCookieAndRedirectsToTop(t *testing.T) {
	// 条件: state が一致し、参加者の認可コードで callback する。
	// 内容: セッション Cookie（HttpOnly・Secure・SameSite=Lax・Path=/・Max-Age=SessionTTL）を付けて / へ 302 する。
	//       state Cookie は消す。
	s := newTestServer(t)
	state := startLogin(t, s)

	rec := s.Do(http.MethodGet, callbackPathFor(staffAuthCode, state.Value), withCookie(state))

	session := cookieNamed(t, rec, webauth.SessionCookieName)
	wantSession := http.Cookie{
		Name: webauth.SessionCookieName, Value: session.Value, Path: "/", MaxAge: int(webauth.SessionTTL.Seconds()),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	stateAfter := cookieNamed(t, rec, webauth.StateCookieName)
	if !reflect.DeepEqual(session, wantSession) || rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("session %+v, status %d, location %s", session, rec.Code, rec.Header().Get("Location"))
	}
	if stateAfter.MaxAge >= maxAgeZero {
		t.Fatalf("state cookie %+v", stateAfter)
	}
}

func TestCallback_Success_SessionCookieCanReadMe(t *testing.T) {
	// 条件: callback で得たセッション Cookie を使う。
	// 内容: /api/me を読める（200）。
	s := newTestServer(t)
	session := loginViaCallback(t, s, staffAuthCode)

	rec := s.Do(http.MethodGet, mePath, withCookie(session))

	if rec.Code != http.StatusOK {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}

func TestCallback_NotMember_RedirectsWithLoginError(t *testing.T) {
	// 条件: サーバーの参加者でない人の認可コードで callback する。
	// 内容: /?login_error=not_member へ 302 し、セッションは作らない（1.2）。state Cookie は消す。
	s := newTestServer(t)
	state := startLogin(t, s)

	rec := s.Do(http.MethodGet, callbackPathFor(outsiderAuthCode, state.Value), withCookie(state))

	stateAfter := cookieNamed(t, rec, webauth.StateCookieName)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?login_error=not_member" ||
		len(s.Store.Keys()) != 0 || stateAfter.MaxAge >= maxAgeZero {
		t.Fatalf("status %d, location %s, keys %v, state %+v", rec.Code, rec.Header().Get("Location"), s.Store.Keys(), stateAfter)
	}
}

func TestCallback_StateMismatch_DoesNotCreateSession(t *testing.T) {
	// 条件: state Cookie と、クエリの state が違う。state Cookie が無い場合も同じ。
	// 内容: どちらも /?login_error=state へ 302 し、セッションは 1 つも作らない。state Cookie は消す。
	cases := []struct {
		name       string
		queryState string
		useCookie  bool
	}{
		{"state が違う", "other", true},
		{"state Cookie がない", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t)
			var opts []func(*request)
			if tc.useCookie {
				opts = append(opts, withCookie(startLogin(t, s)))
			}

			rec := s.Do(http.MethodGet, callbackPathFor(staffAuthCode, tc.queryState), opts...)

			stateAfter := cookieNamed(t, rec, webauth.StateCookieName)
			if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?login_error=state" || stateAfter.MaxAge >= maxAgeZero {
				t.Fatalf("status %d, location %s, state %+v", rec.Code, rec.Header().Get("Location"), stateAfter)
			}
			if keys := s.Store.Keys(); len(keys) != 0 {
				t.Fatalf("セッションが作られました: %v", keys)
			}
		})
	}
}

func TestCallback_LoginFails_RedirectsWithFailedAndLogsError(t *testing.T) {
	// 条件: state は一致するが、認可コードから利用者 ID を得られない。
	// 内容: /?login_error=failed へ 302 し、エラーの詳細はログに出す。セッションは作らない。
	s := newTestServer(t)
	state := startLogin(t, s)

	rec := s.Do(http.MethodGet, callbackPathFor(brokenAuthCode, state.Value), withCookie(state))

	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/?login_error=failed" ||
		len(s.Store.Keys()) != 0 || !strings.Contains(s.Logs.String(), "unknown code") {
		t.Fatalf("status %d, location %s, keys %v, logs %s", rec.Code, rec.Header().Get("Location"), s.Store.Keys(), s.Logs.String())
	}
}

func TestLogout_ThenMe_Returns401(t *testing.T) {
	// 条件: ログイン済みの利用者がログアウトした後、同じ Cookie で /api/me を読む。
	// 内容: ログアウトは 204 でセッション Cookie を消す Set-Cookie を返し、/api/me は 401 になる（1.6）。
	s := newTestServer(t)
	cookie := s.StaffCookie(t)
	logout := s.Do(http.MethodPost, logoutPath, withCookie(cookie))

	me := s.Do(http.MethodGet, mePath, withCookie(cookie))

	deleted := cookieNamed(t, logout, webauth.SessionCookieName)
	wantDeleted := http.Cookie{
		Name: webauth.SessionCookieName, Path: "/", MaxAge: deletedCookieMaxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	}
	if logout.Code != http.StatusNoContent || !reflect.DeepEqual(deleted, wantDeleted) {
		t.Fatalf("logout %d, cookie %+v", logout.Code, deleted)
	}
	if me.Code != http.StatusUnauthorized || bodyOf(me) != unauthenticatedBody {
		t.Fatalf("me %d %s", me.Code, bodyOf(me))
	}
}

func TestMe_Staff_ReturnsUserIDNameAndIsStaffTrue(t *testing.T) {
	// 条件: スタッフが /api/me を読む。
	// 内容: userId、name、isStaff=true を返す（1.3、1.4）。
	s := newTestServer(t)

	rec := s.Do(http.MethodGet, mePath, withCookie(s.StaffCookie(t)))

	want := `{"userId":"u-staff","name":"staff","isStaff":true}`
	if bodyOf(rec) != want {
		t.Fatalf("want %s, got %s", want, bodyOf(rec))
	}
}

func TestMe_NonStaff_ReturnsIsStaffFalse(t *testing.T) {
	// 条件: 一般の参加者が /api/me を読む。
	// 内容: userId、name、isStaff=false を返す（1.3、1.4）。
	s := newTestServer(t)

	rec := s.Do(http.MethodGet, mePath, withCookie(s.MemberCookie(t)))

	want := `{"userId":"u-member","name":"member","isStaff":false}`
	if bodyOf(rec) != want {
		t.Fatalf("want %s, got %s", want, bodyOf(rec))
	}
}

func TestMe_WithoutMiddleware_Returns500AndLogs(t *testing.T) {
	// 条件: authenticate を通さずに、セッション前提のハンドラが呼ばれる（ミドルウェアの外に置いた誤り）。
	// 内容: 空のセッションで 200 を返さず、500 internal を返し、原因をログに出す。
	s := newTestServer(t)
	handler := webapi.MeHandlerWithoutMiddleware(webapi.Deps{Logger: slog.New(slog.NewJSONHandler(s.Logs, nil))})
	rec := httptest.NewRecorder()

	handler(rec, httptest.NewRequest(http.MethodGet, mePath, nil))

	const wantBody = `{"code":"internal","message":"サーバーでエラーが発生しました。"}`
	if rec.Code != http.StatusInternalServerError || bodyOf(rec) != wantBody || !strings.Contains(s.Logs.String(), "session is missing") {
		t.Fatalf("got %d %s, logs %s", rec.Code, bodyOf(rec), s.Logs.String())
	}
}

func TestMembers_Query_ReturnsAtMost10(t *testing.T) {
	// 条件: 部分一致する参加者が 15 人いる。
	// 内容: 表示名順に先頭の MemberSearchLimit（10）人だけを id と name で返す（4.5）。
	s := newTestServer(t)
	cookie := s.StaffCookie(t)
	staff := guildmember.Member{UserID: staffUserID, DisplayName: staffName, RoleIDs: []string{staffRoleID}}
	candidates := []guildmember.Member{}
	for i := 1; i <= 15; i++ {
		candidates = append(candidates, guildmember.Member{UserID: fmt.Sprintf("u%02d", i), DisplayName: fmt.Sprintf("candidate-%02d", i)})
	}
	s.Members.SetMembers(append(candidates, staff)...)
	var wantItems []string
	for _, m := range candidates[:webapi.MemberSearchLimit] {
		wantItems = append(wantItems, fmt.Sprintf(`{"id":%q,"name":%q}`, m.UserID, m.DisplayName))
	}
	want := "[" + strings.Join(wantItems, ",") + "]"

	rec := s.Do(http.MethodGet, membersPath+"?q=candidate", withCookie(cookie))

	if rec.Code != http.StatusOK || bodyOf(rec) != want {
		t.Fatalf("want %s, got %d %s", want, rec.Code, bodyOf(rec))
	}
}

func TestMembers_NoMatch_ReturnsEmptyArray(t *testing.T) {
	// 条件: 一致する参加者がいない。
	// 内容: null ではなく空の配列を返す。
	s := newTestServer(t)

	rec := s.Do(http.MethodGet, membersPath+"?q=nobody", withCookie(s.StaffCookie(t)))

	if rec.Code != http.StatusOK || bodyOf(rec) != "[]" {
		t.Fatalf("got %d %s", rec.Code, bodyOf(rec))
	}
}
