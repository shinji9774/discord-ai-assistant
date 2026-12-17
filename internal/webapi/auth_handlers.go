package webapi

import (
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net/http"

	"discord-ai-assistant/internal/webauth"
)

const (
	// stateBytes は OAuth の state の乱数の長さ（256 bit）。
	stateBytes = 32
	// stateCookieMaxAge は state Cookie の有効秒数（10 分）。
	stateCookieMaxAge = 600
	// deleteCookieMaxAge は、ブラウザに Cookie を消させる Max-Age。
	deleteCookieMaxAge = -1

	queryParamState = "state"
	queryParamCode  = "code"

	redirectTop           = "/"
	redirectLoginErrState = "/?login_error=state"
	redirectLoginErrNot   = "/?login_error=not_member"
	redirectLoginErrFail  = "/?login_error=failed"

	logMessageLoginFailed  = "login failed"
	logMessageLogoutFailed = "logout failed"
	logMessageStateFailed  = "state generation failed"
)

func (a *api) login(w http.ResponseWriter, r *http.Request) {
	state, err := a.newState()
	if err != nil {
		a.deps.Logger.Error(logMessageStateFailed, logKeyError, err)
		writeAPIError(w, http.StatusInternalServerError, CodeInternal, messageInternal)
		return
	}
	http.SetCookie(w, authCookie(webauth.StateCookieName, state, stateCookieMaxAge))
	http.Redirect(w, r, a.deps.Auth.LoginURL(state), http.StatusFound)
}

func (a *api) callback(w http.ResponseWriter, r *http.Request) {
	stateOK := stateMatches(r)
	http.SetCookie(w, authCookie(webauth.StateCookieName, "", deleteCookieMaxAge))
	if !stateOK {
		http.Redirect(w, r, redirectLoginErrState, http.StatusFound)
		return
	}
	sessionID, _, err := a.deps.Auth.CompleteLogin(r.Context(), r.URL.Query().Get(queryParamCode))
	if errors.Is(err, webauth.ErrNotMember) {
		http.Redirect(w, r, redirectLoginErrNot, http.StatusFound)
		return
	}
	if err != nil {
		a.deps.Logger.Error(logMessageLoginFailed, logKeyError, err)
		http.Redirect(w, r, redirectLoginErrFail, http.StatusFound)
		return
	}
	http.SetCookie(w, authCookie(webauth.SessionCookieName, sessionID, int(webauth.SessionTTL.Seconds())))
	http.Redirect(w, r, redirectTop, http.StatusFound)
}

func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, authCookie(webauth.SessionCookieName, "", deleteCookieMaxAge))
	if err := a.deps.Auth.Logout(r.Context(), sessionIDFrom(r)); err != nil {
		a.deps.Logger.Error(logMessageLogoutFailed, logKeyError, err)
		writeAPIError(w, http.StatusInternalServerError, CodeInternal, messageInternal)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// newState は OAuth の state にする乱数（base64url）を作る。
func (a *api) newState() (string, error) {
	buf := make([]byte, stateBytes)
	if _, err := io.ReadFull(a.deps.Random, buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// stateMatches は、state Cookie とクエリの state が空でなく一致するかを、定数時間で比べる。
func stateMatches(r *http.Request) bool {
	c, err := r.Cookie(webauth.StateCookieName)
	if err != nil || c.Value == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(r.URL.Query().Get(queryParamState))) == 1
}

// authCookie は認証用の Cookie（HttpOnly、Secure、SameSite=Lax、Path=/）を作る。
func authCookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}
