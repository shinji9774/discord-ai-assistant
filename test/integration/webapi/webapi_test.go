//go:build integration

package webapiit

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/webapi"
	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/test/discordfake"
)

const (
	guildID     = "1100000000000000001"
	staffRoleID = "role-staff"
	staffUserID = "1400000000000000004"
	clientID    = "client-id"
	clientSec   = "client-secret"
	webOrigin   = "https://workspace.example"

	authCode = "code-staff"

	pathLogin    = "/api/auth/login"
	pathCallback = "/api/auth/callback"
	pathPages    = "/api/pages"

	pageContent = `[{"type":"paragraph","content":"こんにちは"}]`
)

// apiServer は DynamoDB Local と Discord の fake につないだ webapi を、本物の HTTP サーバーで動かしたもの。
type apiServer struct {
	URL    string
	client *http.Client
}

func newAPIServer(t *testing.T) *apiServer {
	t.Helper()
	discord := discordfake.New()
	discord.AddJSONFor(http.MethodPost, "/oauth2/token", map[string]string{"access_token": "user-token"})
	discord.AddJSON("/users/@me", map[string]string{"id": staffUserID})
	discord.AddJSON("/guilds/"+guildID+"/members/"+staffUserID, map[string]any{
		"user":  map[string]string{"id": staffUserID, "username": "staff"},
		"nick":  "スタッフ",
		"roles": []string{staffRoleID},
	})
	discordServer := httptest.NewServer(discord)
	t.Cleanup(discordServer.Close)
	discordBase := discordServer.URL // DISCORD_API_BASE_URL と同じく、fake のルート URL をそのまま使う

	endpoints, err := webapi.NewWebEndpoints(webOrigin)
	mustNoError(t, err)
	members := guildmember.NewDiscordDirectory(http.DefaultClient, discordBase, "bot-token", guildID, time.Now)
	oauth := webauth.NewDiscordOAuth(http.DefaultClient, discordBase, clientID, clientSec, endpoints.RedirectURL)
	cfg := webauth.Config{ClientID: clientID, RedirectURL: endpoints.RedirectURL, StaffRoleID: staffRoleID}
	auth := webauth.NewAuthenticator(cfg, oauth, members, newSessionStore(), time.Now, cryptoRandom{})
	handler := webapi.NewHandler(webapi.Deps{
		Auth:      auth,
		Members:   members,
		Workspace: workspace.NewService(workspace.NewDynamoStore(client, tableName), time.Now),
		WebOrigin: endpoints.Origin,
		Logger:    slog.New(slog.DiscardHandler),
		Clock:     time.Now,
		Random:    cryptoRandom{},
	})
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &apiServer{
		URL: server.URL,
		// リダイレクトは追わず、応答の Location と Set-Cookie をそのまま見る。
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	}
}

// do は要求を送り、ステータスと本文を返す。Cookie と Origin は呼び出し側が渡す。
func (s *apiServer) do(t *testing.T, method, path, body string, cookies []*http.Cookie) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", webOrigin)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := s.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res, string(got)
}

// loginAsStaff は、login → callback を通してスタッフのセッション Cookie を返す。
func (s *apiServer) loginAsStaff(t *testing.T) []*http.Cookie {
	t.Helper()
	login, _ := s.do(t, http.MethodGet, pathLogin, "", nil)
	state := cookieNamed(t, login, webauth.StateCookieName)
	query := url.Values{"code": {authCode}, "state": {state.Value}}
	callback, _ := s.do(t, http.MethodGet, pathCallback+"?"+query.Encode(), "", []*http.Cookie{state})
	return []*http.Cookie{cookieNamed(t, callback, webauth.SessionCookieName)}
}

func cookieNamed(t *testing.T, res *http.Response, name string) *http.Cookie {
	t.Helper()
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("Set-Cookie %s がありません: %v", name, res.Header.Values("Set-Cookie"))
	return nil
}
