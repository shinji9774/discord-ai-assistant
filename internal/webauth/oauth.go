package webauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	tokenPath = "/oauth2/token"
	mePath    = "/users/@me"

	grantTypeAuthorizationCode = "authorization_code"
	headerAuthorization        = "Authorization"
	headerContentType          = "Content-Type"
	contentTypeForm            = "application/x-www-form-urlencoded"
	bearerPrefix               = "Bearer "

	errorMessageRequest  = "Discord への %s に失敗しました: %w"
	errorMessageStatus   = "Discord の %s が失敗しました: status %d"
	errorMessageDecode   = "Discord の %s の応答を読めません: %w"
	errorMessageNoUserID = "Discord の %s の応答に id がありません"
)

// OAuthClient は認可コードから利用者 ID を得る。
type OAuthClient interface {
	UserIDFromCode(ctx context.Context, code string) (string, error)
}

type discordOAuth struct {
	client       *http.Client
	baseURL      string
	clientID     string
	clientSecret string
	redirectURL  string
}

// NewDiscordOAuth は baseURL（Discord API の base）に対して動く OAuthClient を返す。
// 利用者のトークンは /users/@me の 1 回だけ使い、保存しない。
func NewDiscordOAuth(client *http.Client, baseURL, clientID, clientSecret, redirectURL string) OAuthClient {
	return &discordOAuth{client: client, baseURL: strings.TrimRight(baseURL, "/"), clientID: clientID, clientSecret: clientSecret, redirectURL: redirectURL}
}

func (o *discordOAuth) UserIDFromCode(ctx context.Context, code string) (string, error) {
	accessToken, err := o.exchangeCode(ctx, code)
	if err != nil {
		return "", err
	}
	return o.readUserID(ctx, accessToken)
}

func (o *discordOAuth) exchangeCode(ctx context.Context, code string) (string, error) {
	form := url.Values{
		"grant_type":    {grantTypeAuthorizationCode},
		"code":          {code},
		"redirect_uri":  {o.redirectURL},
		"client_id":     {o.clientID},
		"client_secret": {o.clientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+tokenPath, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf(errorMessageRequest, tokenPath, err)
	}
	req.Header.Set(headerContentType, contentTypeForm)
	var body struct {
		AccessToken string `json:"access_token"`
	}
	if err := o.doJSON(req, tokenPath, &body); err != nil {
		return "", err
	}
	return body.AccessToken, nil
}

func (o *discordOAuth) readUserID(ctx context.Context, accessToken string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.baseURL+mePath, nil)
	if err != nil {
		return "", fmt.Errorf(errorMessageRequest, mePath, err)
	}
	req.Header.Set(headerAuthorization, bearerPrefix+accessToken)
	var body struct {
		ID string `json:"id"`
	}
	if err := o.doJSON(req, mePath, &body); err != nil {
		return "", err
	}
	if body.ID == "" {
		return "", fmt.Errorf(errorMessageNoUserID, mePath)
	}
	return body.ID, nil
}

// doJSON は req を送り、2xx の本文を out に読む。
func (o *discordOAuth) doJSON(req *http.Request, name string, out any) error {
	resp, err := o.client.Do(req)
	if err != nil {
		return fmt.Errorf(errorMessageRequest, name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf(errorMessageStatus, name, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf(errorMessageDecode, name, err)
	}
	return nil
}
