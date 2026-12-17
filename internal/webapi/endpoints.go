package webapi

import (
	"errors"
	"fmt"
	"net/url"
)

const (
	pathAuthCallbackURL = "/api/auth/callback"
	rootPath            = "/"

	errorMessageParseBaseURL = "web base url を解析できません: %w"
)

// errInvalidBaseURL は、web base url が scheme://host（末尾のスラッシュは可）の形でないことを表す。
var errInvalidBaseURL = errors.New("web base url は scheme://host の形で、パス・クエリ・フラグメントを含められません")

// WebEndpoints は、Web の URL から決まる 2 つの値。
type WebEndpoints struct {
	Origin      string // Origin ヘッダの検査に使う scheme://host
	RedirectURL string // Discord の OAuth2 に登録するリダイレクト URL
}

// NewWebEndpoints は web base url（scheme://host。末尾のスラッシュは可）から WebEndpoints を作る。
// その形でない URL は、Origin が合わず全書き込みが拒まれるため、エラーにする。
func NewWebEndpoints(webBaseURL string) (WebEndpoints, error) {
	u, err := url.Parse(webBaseURL)
	if err != nil {
		return WebEndpoints{}, fmt.Errorf(errorMessageParseBaseURL, err)
	}
	hasExtra := (u.Path != "" && u.Path != rootPath) || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil || u.Opaque != ""
	if u.Scheme == "" || u.Host == "" || hasExtra {
		return WebEndpoints{}, errInvalidBaseURL
	}
	origin := u.Scheme + "://" + u.Host
	return WebEndpoints{Origin: origin, RedirectURL: origin + pathAuthCallbackURL}, nil
}
