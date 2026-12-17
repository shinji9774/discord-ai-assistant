package webauth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"discord-ai-assistant/internal/webauth"
)

const (
	testClientID     = "client-1"
	testClientSecret = "secret-1"
	testRedirectURL  = "https://example.test/api/auth/callback"
	testAccessToken  = "token-abc"
)

func TestUserIDFromCode_ExchangesCodeAndReadsMe(t *testing.T) {
	// 条件: /oauth2/token と /users/@me に答える Discord の fake。
	// 内容: コードを交換し、得たトークンで /users/@me を呼んで id を返す。
	var tokenForm url.Values
	var meAuthorization string
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth2/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		tokenForm = r.PostForm
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": testAccessToken})
	})
	mux.HandleFunc("/users/@me", func(w http.ResponseWriter, r *http.Request) {
		meAuthorization = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "u1"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	oauth := webauth.NewDiscordOAuth(srv.Client(), srv.URL, testClientID, testClientSecret, testRedirectURL)

	got, err := oauth.UserIDFromCode(context.Background(), "code-1")

	if err != nil {
		t.Fatal(err)
	}
	wantForm := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {"code-1"},
		"redirect_uri":  {testRedirectURL},
		"client_id":     {testClientID},
		"client_secret": {testClientSecret},
	}
	if !reflect.DeepEqual(wantForm, tokenForm) {
		t.Fatalf("token form: want %v, got %v", wantForm, tokenForm)
	}
	if want := "Bearer " + testAccessToken; meAuthorization != want {
		t.Fatalf("authorization: want %q, got %q", want, meAuthorization)
	}
	if got != "u1" {
		t.Fatalf("want u1, got %q", got)
	}
}

func TestUserIDFromCode_TokenEndpointRejects_ReturnsErrorWithStatus(t *testing.T) {
	// 条件: /oauth2/token が 400 を返す。
	// 内容: ステータスを含むエラーを返す。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	oauth := webauth.NewDiscordOAuth(srv.Client(), srv.URL, testClientID, testClientSecret, testRedirectURL)

	_, err := oauth.UserIDFromCode(context.Background(), "bad")

	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("want error containing 400, got %v", err)
	}
}
