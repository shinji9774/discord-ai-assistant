package webapi

import (
	"context"
	"errors"
	"net/http"

	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/workspace"
)

const (
	headerOrigin = "Origin"

	logMessageRequest = "request"
	logKeyMethod      = "method"
	logKeyPath        = "path"
	logKeyStatus      = "status"
	logKeyUserID      = "user_id"
	logKeyDurationMS  = "duration_ms"
)

// errSessionMissing は、認証を通っていない要求がセッション前提のハンドラに届いたことを表す。
var errSessionMissing = errors.New("session is missing from the request context")

type sessionContextKey struct{}

type requestLogContextKey struct{}

// requestLog は logRequests が、認証後に分かる利用者 ID を受け取るための入れ物。
type requestLog struct{ userID string }

// sessionFrom は authenticate が context に入れたセッションを返す。
func sessionFrom(ctx context.Context) (webauth.Session, bool) {
	s, ok := ctx.Value(sessionContextKey{}).(webauth.Session)
	return s, ok
}

// requireSession は authenticate が入れたセッションを返す。無ければ（ミドルウェアの外に置いた誤り）、
// 空のセッションで処理を続けないよう 500 を書いて false を返す。ハンドラはセッションの取り出しにこれを使う。
func (a *api) requireSession(w http.ResponseWriter, r *http.Request) (webauth.Session, bool) {
	session, ok := sessionFrom(r.Context())
	if !ok {
		writeError(w, a.deps.Logger, errSessionMissing)
		return webauth.Session{}, false
	}
	return session, true
}

// actorOf はセッションの利用者を、workspace の操作者にする。
func actorOf(s webauth.Session) workspace.Actor {
	return workspace.Actor{UserID: s.UserID, Name: s.DisplayName}
}

// authenticate はセッションを解決し、書き込み（GET 以外）にはスタッフと Origin を求めて next を呼ぶ。
func (a *api) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, err := a.deps.Auth.Resolve(r.Context(), sessionIDFrom(r))
		if err != nil {
			writeError(w, a.deps.Logger, err)
			return
		}
		ctx := context.WithValue(r.Context(), sessionContextKey{}, session)
		if log, ok := ctx.Value(requestLogContextKey{}).(*requestLog); ok {
			log.userID = session.UserID
		}
		if r.Method != http.MethodGet && !a.mayWrite(session, r) {
			writeAPIError(w, http.StatusForbidden, CodeForbidden, messageForbidden)
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// mayWrite は、スタッフが Web の URL と同じ Origin から書き込もうとしているかを返す。
func (a *api) mayWrite(session webauth.Session, r *http.Request) bool {
	return session.IsStaff && r.Header.Get(headerOrigin) == a.deps.WebOrigin
}

// sessionIDFrom はセッション Cookie の値を返す。無ければ空。
func sessionIDFrom(r *http.Request) string {
	c, err := r.Cookie(webauth.SessionCookieName)
	if errors.Is(err, http.ErrNoCookie) {
		return ""
	}
	return c.Value
}

// statusRecorder は書かれたステータスを覚える。
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

// logRequests は、メソッド、パス、ステータス、利用者 ID、所要時間をログに出す。クエリと本文は出さない。
func (a *api) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := a.deps.Clock()
		entry := &requestLog{}
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), requestLogContextKey{}, entry)))

		a.deps.Logger.Info(logMessageRequest,
			logKeyMethod, r.Method,
			logKeyPath, r.URL.Path,
			logKeyStatus, rec.status,
			logKeyUserID, entry.userID,
			logKeyDurationMS, a.deps.Clock().Sub(start).Milliseconds(),
		)
	})
}
