// Package webauth は Discord OAuth2 のログインと、セッションの管理を担う。
package webauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	"discord-ai-assistant/internal/guildmember"
)

const (
	// SessionCookieName と StateCookieName は Cookie の名前。
	SessionCookieName = "__Host-ws_session"
	StateCookieName   = "__Host-ws_oauth_state"

	// SessionTTL はログインからセッションが有効な期間。
	SessionTTL = 7 * 24 * time.Hour
	// RecheckInterval は、最後の判定からこの時間が過ぎたセッションを、Get Guild Member で判定し直す間隔。
	RecheckInterval = 10 * time.Minute

	// sessionIDBytes はセッション ID の乱数の長さ（256 bit）。
	sessionIDBytes = 32

	authorizeURL = "https://discord.com/oauth2/authorize"

	errorMessageReadRandom = "セッション ID の乱数を読めません: %w"
	errorMessageOAuth      = "利用者 ID を取得できません: %w"
	errorMessageMember     = "参加者を確認できません: %w"
	errorMessageStore      = "セッションの %s に失敗しました: %w"
)

var (
	// ErrUnauthenticated は、有効なセッションが無いことを表す。
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrNotMember は、利用者がサーバーの参加者でないことを表す。guildmember.ErrNotMember と同じ値。
	ErrNotMember = guildmember.ErrNotMember
)

// Session はログイン中の利用者。
type Session struct {
	UserID      string
	DisplayName string
	IsStaff     bool
	CheckedAt   time.Time
	ExpiresAt   time.Time
}

// Authenticator はログインとセッションを扱う。
type Authenticator interface {
	// LoginURL は Discord の認可画面の URL を返す。
	LoginURL(state string) string
	// CompleteLogin はコードを交換し、セッションを作って保存する。参加者でなければ ErrNotMember を返す。
	CompleteLogin(ctx context.Context, code string) (sessionID string, s Session, err error)
	// Resolve はセッションを返す。無い・期限切れなら ErrUnauthenticated、参加者でなくなっていれば ErrNotMember を返す。
	Resolve(ctx context.Context, sessionID string) (Session, error)
	// Logout はセッションを消す。無いセッションでもエラーにしない。
	Logout(ctx context.Context, sessionID string) error
}

// Config は Authenticator の設定。
type Config struct {
	ClientID    string
	RedirectURL string
	StaffRoleID string
}

type authenticator struct {
	cfg     Config
	oauth   OAuthClient
	members guildmember.Directory
	store   SessionStore
	clock   func() time.Time
	random  io.Reader
}

func NewAuthenticator(cfg Config, oauth OAuthClient, members guildmember.Directory, store SessionStore, clock func() time.Time, random io.Reader) Authenticator {
	return &authenticator{cfg: cfg, oauth: oauth, members: members, store: store, clock: clock, random: random}
}

func (a *authenticator) LoginURL(state string) string {
	return authorizeURL +
		"?response_type=code" +
		"&client_id=" + url.QueryEscape(a.cfg.ClientID) +
		"&scope=identify" +
		"&redirect_uri=" + url.QueryEscape(a.cfg.RedirectURL) +
		"&state=" + url.QueryEscape(state) +
		"&prompt=none"
}

func (a *authenticator) CompleteLogin(ctx context.Context, code string) (string, Session, error) {
	userID, err := a.oauth.UserIDFromCode(ctx, code)
	if err != nil {
		return "", Session{}, fmt.Errorf(errorMessageOAuth, err)
	}
	member, err := a.members.Member(ctx, userID)
	if err != nil {
		return "", Session{}, err
	}
	sessionID, err := a.newSessionID()
	if err != nil {
		return "", Session{}, err
	}
	now := a.clock()
	s := Session{
		UserID:      member.UserID,
		DisplayName: member.DisplayName,
		IsStaff:     guildmember.IsStaff(member.RoleIDs, a.cfg.StaffRoleID),
		CheckedAt:   now,
		ExpiresAt:   now.Add(SessionTTL),
	}
	if err := a.store.Save(ctx, hashSessionID(sessionID), s); err != nil {
		return "", Session{}, fmt.Errorf(errorMessageStore, "Save", err)
	}
	return sessionID, s, nil
}

func (a *authenticator) Resolve(ctx context.Context, sessionID string) (Session, error) {
	if sessionID == "" {
		return Session{}, ErrUnauthenticated
	}
	idHash := hashSessionID(sessionID)
	s, err := a.store.Get(ctx, idHash)
	if err != nil {
		return Session{}, err
	}
	now := a.clock()
	if !now.Before(s.ExpiresAt) {
		return Session{}, a.deleteThen(ctx, idHash, ErrUnauthenticated)
	}
	if now.Sub(s.CheckedAt) < RecheckInterval {
		return s, nil
	}
	return a.recheck(ctx, idHash, s, now)
}

// recheck は Get Guild Member で判定し直し、結果を保存する。ExpiresAt は延ばさない。
func (a *authenticator) recheck(ctx context.Context, idHash string, s Session, now time.Time) (Session, error) {
	member, err := a.members.Member(ctx, s.UserID)
	if errors.Is(err, ErrNotMember) {
		return Session{}, a.deleteThen(ctx, idHash, ErrNotMember)
	}
	if err != nil {
		return Session{}, fmt.Errorf(errorMessageMember, err)
	}
	s.CheckedAt = now
	s.IsStaff = guildmember.IsStaff(member.RoleIDs, a.cfg.StaffRoleID)
	s.DisplayName = member.DisplayName
	if err := a.store.Update(ctx, idHash, s); errors.Is(err, ErrUnauthenticated) {
		return Session{}, ErrUnauthenticated
	} else if err != nil {
		return Session{}, fmt.Errorf(errorMessageStore, "Update", err)
	}
	return s, nil
}

// deleteThen はセッションを消し、消せればそのまま result を、消せなければ削除の失敗を返す。
func (a *authenticator) deleteThen(ctx context.Context, idHash string, result error) error {
	if err := a.store.Delete(ctx, idHash); err != nil {
		return fmt.Errorf(errorMessageStore, "Delete", err)
	}
	return result
}

func (a *authenticator) Logout(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	if err := a.store.Delete(ctx, hashSessionID(sessionID)); err != nil {
		return fmt.Errorf(errorMessageStore, "Delete", err)
	}
	return nil
}

func (a *authenticator) newSessionID() (string, error) {
	buf := make([]byte, sessionIDBytes)
	if _, err := io.ReadFull(a.random, buf); err != nil {
		return "", fmt.Errorf(errorMessageReadRandom, err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// hashSessionID は保存のキーにする、セッション ID の SHA-256 の hex を返す。
func hashSessionID(sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(sum[:])
}
