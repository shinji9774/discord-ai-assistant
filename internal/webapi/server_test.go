package webapi_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/guildmember/guildmembertest"
	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/webauth/webauthtest"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/workspacetest"
)

// 後続の Task のテストが使い回す、テスト用サーバーの前提。
const (
	staffRoleID = "role-staff"
	webOrigin   = "https://workspace.example"

	staffUserID    = "u-staff"
	staffName      = "staff"
	memberUserID   = "u-member"
	memberName     = "member"
	staffAuthCode  = "code-staff"
	memberAuthCode = "code-member"
	// サーバーの参加者でない人に対応する認可コード。
	outsiderAuthCode = "code-outsider"
	outsiderUserID   = "u-outsider"
	// 利用者 ID を得られない（OAuthClient が失敗する）認可コード。
	brokenAuthCode = "code-broken"
)

var serverStartTime = time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

// fakeOAuth は認可コードから利用者 ID を返す OAuthClient。未知のコードは失敗する。
type fakeOAuth struct{ users map[string]string }

func (o fakeOAuth) UserIDFromCode(_ context.Context, code string) (string, error) {
	userID, ok := o.users[code]
	if !ok {
		return "", errors.New("unknown code")
	}
	return userID, nil
}

// counterReader は Read のたびに 1 つずつ増える値で埋める、決定的な乱数源。
type counterReader struct{ n byte }

func (r *counterReader) Read(p []byte) (int, error) {
	r.n++
	for i := range p {
		p[i] = r.n
	}
	return len(p), nil
}

// testServer は本物の Service と Authenticator を fake の記憶域につないだ webapi。
type testServer struct {
	Handler   http.Handler
	Store     *webauthtest.SessionStore
	Members   *guildmembertest.Directory
	Workspace *workspace.Service
	Auth      webauth.Authenticator
	Logs      *bytes.Buffer
	now       time.Time
}

// newTestServer は、スタッフ（staffUserID）と一般の参加者（memberUserID）がいるサーバーを返す。
func newTestServer(t *testing.T) *testServer {
	t.Helper()
	s := &testServer{
		Store: webauthtest.NewSessionStore(),
		Members: guildmembertest.NewDirectory(
			guildmember.Member{UserID: staffUserID, DisplayName: staffName, RoleIDs: []string{staffRoleID}},
			guildmember.Member{UserID: memberUserID, DisplayName: memberName},
		),
		Logs: &bytes.Buffer{},
		now:  serverStartTime,
	}
	clock := func() time.Time { return s.now }
	random := &counterReader{}
	oauth := fakeOAuth{users: map[string]string{
		staffAuthCode:    staffUserID,
		memberAuthCode:   memberUserID,
		outsiderAuthCode: outsiderUserID,
	}}
	cfg := webauth.Config{ClientID: "client", RedirectURL: webOrigin + "/api/auth/callback", StaffRoleID: staffRoleID}
	s.Auth = webauth.NewAuthenticator(cfg, oauth, s.Members, s.Store, clock, random)
	s.Workspace = workspace.NewService(workspacetest.NewMemoryStore(), clock)
	s.Handler = webapi.NewHandler(webapi.Deps{
		Auth:      s.Auth,
		Members:   s.Members,
		Workspace: s.Workspace,
		WebOrigin: webOrigin,
		Logger:    slog.New(slog.NewJSONHandler(s.Logs, nil)),
		Clock:     clock,
		Random:    random,
	})
	return s
}

// Advance は時計を進める。
func (s *testServer) Advance(d time.Duration) { s.now = s.now.Add(d) }

// loginCookie は認可コードでログインし、そのセッション Cookie を返す。
func (s *testServer) loginCookie(t *testing.T, code string) *http.Cookie {
	t.Helper()
	sessionID, _, err := s.Auth.CompleteLogin(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: webauth.SessionCookieName, Value: sessionID}
}

// StaffCookie はスタッフでログイン済みのセッション Cookie を返す。
func (s *testServer) StaffCookie(t *testing.T) *http.Cookie { return s.loginCookie(t, staffAuthCode) }

// MemberCookie は一般の参加者でログイン済みのセッション Cookie を返す。
func (s *testServer) MemberCookie(t *testing.T) *http.Cookie {
	return s.loginCookie(t, memberAuthCode)
}

// Request は組み立て済みの要求。
type request struct {
	method, path, origin string
	body                 string
	cookies              []*http.Cookie
}

// Do は要求を送り、記録した応答を返す。
func (s *testServer) Do(method, path string, opts ...func(*request)) *httptest.ResponseRecorder {
	req := &request{method: method, path: path}
	for _, opt := range opts {
		opt(req)
	}
	httpReq := httptest.NewRequest(req.method, req.path, strings.NewReader(req.body))
	for _, c := range req.cookies {
		httpReq.AddCookie(c)
	}
	if req.origin != "" {
		httpReq.Header.Set("Origin", req.origin)
	}
	rec := httptest.NewRecorder()
	s.Handler.ServeHTTP(rec, httpReq)
	return rec
}

// withCookie は要求に Cookie を付ける。
func withCookie(c *http.Cookie) func(*request) {
	return func(r *request) { r.cookies = append(r.cookies, c) }
}

// withOrigin は要求に Origin ヘッダを付ける。
func withOrigin(origin string) func(*request) {
	return func(r *request) { r.origin = origin }
}

// withBody は要求に本文を付ける。
func withBody(body string) func(*request) {
	return func(r *request) { r.body = body }
}

// asStaff は要求にスタッフの Cookie と、書き込みに必要な Origin を付ける。
func asStaff(c *http.Cookie) func(*request) {
	return func(r *request) {
		withCookie(c)(r)
		withOrigin(webOrigin)(r)
	}
}

// cookieNamed は応答が設定した Cookie を名前で返す。無ければ失敗する。
func cookieNamed(t *testing.T, rec *httptest.ResponseRecorder, name string) http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			c.Raw = ""
			return *c
		}
	}
	t.Fatalf("Set-Cookie %s がありません: %v", name, rec.Result().Header["Set-Cookie"])
	return http.Cookie{}
}

// bodyOf は応答の本文を、末尾の改行を除いて返す。
func bodyOf(rec *httptest.ResponseRecorder) string {
	b, _ := io.ReadAll(rec.Result().Body)
	return strings.TrimSpace(string(b))
}
