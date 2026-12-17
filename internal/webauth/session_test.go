package webauth_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/guildmember/guildmembertest"
	"discord-ai-assistant/internal/webauth"
	"discord-ai-assistant/internal/webauth/webauthtest"
)

const (
	staffRoleID = "role-staff"
	loginCode   = "code-1"
	aliceID     = "u1"
	randomBytes = 32
	// randomBytes 個の 0x01 から得るセッション ID（base64url、パディングなし）。
	fixedSessionID = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE"
	// fixedSessionID の SHA-256 の hex。
	fixedSessionIDHash = "56d5fa7333f6d747db42c239407e5da4c32f4c79f35d092b134fd35a402d9c5c"
)

var loginTime = time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

// stubOAuth はどのコードでも userID を返す OAuthClient。
type stubOAuth struct{ userID string }

func (o stubOAuth) UserIDFromCode(context.Context, string) (string, error) { return o.userID, nil }

// scenario はログインの前提（fake と固定の時計・乱数源）をまとめる。
type scenario struct {
	auth    webauth.Authenticator
	members *guildmembertest.Directory
	store   *webauthtest.SessionStore
	now     time.Time
}

func newScenario(members ...guildmember.Member) *scenario {
	sc := &scenario{
		members: guildmembertest.NewDirectory(members...),
		store:   webauthtest.NewSessionStore(),
		now:     loginTime,
	}
	random := bytes.NewReader(bytes.Repeat([]byte{0x01}, randomBytes))
	cfg := webauth.Config{ClientID: "c", RedirectURL: "r", StaffRoleID: staffRoleID}
	sc.auth = webauth.NewAuthenticator(cfg, stubOAuth{userID: aliceID}, sc.members, sc.store,
		func() time.Time { return sc.now }, random)
	return sc
}

func alice(roleIDs ...string) guildmember.Member {
	return guildmember.Member{UserID: aliceID, DisplayName: "alice", RoleIDs: roleIDs}
}

func TestCompleteLogin_NotGuildMember_ReturnsErrNotMember(t *testing.T) {
	// 条件: 利用者がサーバーの参加者でない。
	// 内容: ErrNotMember を返し、セッションを保存しない。
	sc := newScenario()

	_, _, err := sc.auth.CompleteLogin(context.Background(), loginCode)

	if !errors.Is(err, webauth.ErrNotMember) || !errors.Is(err, guildmember.ErrNotMember) {
		t.Fatalf("want ErrNotMember, got %v", err)
	}
	if keys := sc.store.Keys(); len(keys) != 0 {
		t.Fatalf("want no session, got %v", keys)
	}
}

func TestCompleteLogin_StaffRole_SessionIsStaff(t *testing.T) {
	// 条件: 利用者がスタッフロールを持つ参加者。
	// 内容: セッションが IsStaff で、期限がログインから 7 日後になる。
	sc := newScenario(alice(staffRoleID))

	_, got, err := sc.auth.CompleteLogin(context.Background(), loginCode)

	if err != nil {
		t.Fatal(err)
	}
	want := webauth.Session{
		UserID: aliceID, DisplayName: "alice", IsStaff: true,
		CheckedAt: loginTime, ExpiresAt: loginTime.Add(7 * 24 * time.Hour),
	}
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("want %+v, got %+v", want, got)
	}
}

func TestCompleteLogin_StoresOnlyHashOfSessionID(t *testing.T) {
	// 条件: 乱数源が 0x01 の 32 バイトで固定されている。
	// 内容: 返るセッション ID は固定値で、保存のキーはその SHA-256 の hex だけ（ID そのものは無い）。
	sc := newScenario(alice())

	gotID, _, err := sc.auth.CompleteLogin(context.Background(), loginCode)

	if err != nil {
		t.Fatal(err)
	}
	if gotID != fixedSessionID {
		t.Fatalf("session id: want %q, got %q", fixedSessionID, gotID)
	}
	if want, got := []string{fixedSessionIDHash}, sc.store.Keys(); !reflect.DeepEqual(want, got) {
		t.Fatalf("store keys: want %v, got %v", want, got)
	}
}

func loggedIn(t *testing.T, sc *scenario) string {
	t.Helper()
	id, _, err := sc.auth.CompleteLogin(context.Background(), loginCode)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestResolve_After10MinutesRoleRemoved_SessionNotStaff(t *testing.T) {
	// 条件: スタッフでログイン後、ロールが外された。
	// 内容: 9 分 59 秒では判定し直さず IsStaff のまま。10 分で判定し直して IsStaff が false になる。
	sc := newScenario(alice(staffRoleID))
	id := loggedIn(t, sc)
	sc.members.SetMembers(alice())

	sc.now = loginTime.Add(10*time.Minute - time.Second)
	before, errBefore := sc.auth.Resolve(context.Background(), id)
	sc.now = loginTime.Add(10 * time.Minute)
	after, errAfter := sc.auth.Resolve(context.Background(), id)

	if errBefore != nil || errAfter != nil {
		t.Fatal(errBefore, errAfter)
	}
	if !before.IsStaff || after.IsStaff {
		t.Fatalf("want staff before and not staff after, got %v and %v", before.IsStaff, after.IsStaff)
	}
	if want := loginTime.Add(10 * time.Minute); !after.CheckedAt.Equal(want) {
		t.Fatalf("CheckedAt: want %v, got %v", want, after.CheckedAt)
	}
	if want := loginTime.Add(7 * 24 * time.Hour); !after.ExpiresAt.Equal(want) {
		t.Fatalf("ExpiresAt must not be extended: want %v, got %v", want, after.ExpiresAt)
	}
}

func TestResolve_After10MinutesLeftGuild_ReturnsErrNotMemberAndDeletes(t *testing.T) {
	// 条件: ログイン後に利用者がサーバーを抜けた。
	// 内容: 10 分後の Resolve が ErrNotMember を返し、セッションを消す。
	sc := newScenario(alice())
	id := loggedIn(t, sc)
	sc.members.SetMembers()
	sc.now = loginTime.Add(webauth.RecheckInterval)

	_, err := sc.auth.Resolve(context.Background(), id)

	if !errors.Is(err, webauth.ErrNotMember) {
		t.Fatalf("want ErrNotMember, got %v", err)
	}
	if keys := sc.store.Keys(); len(keys) != 0 {
		t.Fatalf("want session deleted, got %v", keys)
	}
}

func TestResolve_After7Days_ReturnsErrUnauthenticated(t *testing.T) {
	// 条件: ログインから 7 日が経った。
	// 内容: ErrUnauthenticated を返し、セッションを消す。
	sc := newScenario(alice())
	id := loggedIn(t, sc)
	sc.now = loginTime.Add(webauth.SessionTTL)

	_, err := sc.auth.Resolve(context.Background(), id)

	if !errors.Is(err, webauth.ErrUnauthenticated) {
		t.Fatalf("want ErrUnauthenticated, got %v", err)
	}
	if keys := sc.store.Keys(); len(keys) != 0 {
		t.Fatalf("want session deleted, got %v", keys)
	}
}

func TestResolve_EmptySessionID_ReturnsErrUnauthenticated(t *testing.T) {
	// 条件: セッション ID が空。
	// 内容: ErrUnauthenticated を返す。
	sc := newScenario(alice())

	_, err := sc.auth.Resolve(context.Background(), "")

	if !errors.Is(err, webauth.ErrUnauthenticated) {
		t.Fatalf("want ErrUnauthenticated, got %v", err)
	}
}

func TestResolve_UnknownSessionID_ReturnsErrUnauthenticated(t *testing.T) {
	// 条件: 保存されていないセッション ID。
	// 内容: ErrUnauthenticated を返す。
	sc := newScenario(alice())

	_, err := sc.auth.Resolve(context.Background(), "unknown")

	if !errors.Is(err, webauth.ErrUnauthenticated) {
		t.Fatalf("want ErrUnauthenticated, got %v", err)
	}
}

// failingDirectory は Member が常に Discord の障害を返す Directory。
type failingDirectory struct {
	guildmember.Directory
	err error
}

func (d failingDirectory) Member(context.Context, string) (guildmember.Member, error) {
	return guildmember.Member{}, d.err
}

func TestResolve_RecheckFailsWithOutage_ReturnsWrappedErrorAndKeepsSession(t *testing.T) {
	// 条件: 判定し直しのとき、Discord の障害で Member が ErrNotMember 以外のエラーを返す。
	// 内容: セッションを消さず、そのエラーを包んで返す（通さない側に倒す）。
	sc := newScenario(alice())
	id := loggedIn(t, sc)
	outage := errors.New("discord is down")
	cfg := webauth.Config{StaffRoleID: staffRoleID}
	auth := webauth.NewAuthenticator(cfg, stubOAuth{userID: aliceID}, failingDirectory{err: outage}, sc.store,
		func() time.Time { return loginTime.Add(webauth.RecheckInterval) }, bytes.NewReader(nil))

	_, err := auth.Resolve(context.Background(), id)

	if !errors.Is(err, outage) {
		t.Fatalf("want wrapped outage, got %v", err)
	}
	if want, got := []string{fixedSessionIDHash}, sc.store.Keys(); !reflect.DeepEqual(want, got) {
		t.Fatalf("session must remain: want %v, got %v", want, got)
	}
}

func TestLogout_ExistingSession_DeletesIt(t *testing.T) {
	// 条件: ログイン済みのセッション。
	// 内容: Logout 後は保存が空になり、Resolve が ErrUnauthenticated を返す。
	sc := newScenario(alice())
	id := loggedIn(t, sc)

	err := sc.auth.Logout(context.Background(), id)

	if err != nil {
		t.Fatal(err)
	}
	if _, err := sc.auth.Resolve(context.Background(), id); !errors.Is(err, webauth.ErrUnauthenticated) {
		t.Fatalf("want ErrUnauthenticated, got %v", err)
	}
}

func TestLogout_UnknownSession_ReturnsNoError(t *testing.T) {
	// 条件: 保存されていないセッション ID。
	// 内容: エラーにならない。
	sc := newScenario(alice())

	err := sc.auth.Logout(context.Background(), "unknown")

	if err != nil {
		t.Fatalf("want nil, got %v", err)
	}
}

func TestLoginURL_State_ReturnsDiscordAuthorizeURL(t *testing.T) {
	// 条件: client_id、redirect_uri、state を持つ設定。
	// 内容: Discord の authorize URL を、仕様の順序のクエリで返す。
	cfg := webauth.Config{ClientID: "client-1", RedirectURL: "https://example.test/cb"}
	auth := webauth.NewAuthenticator(cfg, nil, nil, nil, time.Now, nil)

	got := auth.LoginURL("st ate")

	want := "https://discord.com/oauth2/authorize?response_type=code&client_id=client-1&scope=identify" +
		"&redirect_uri=https%3A%2F%2Fexample.test%2Fcb&state=st+ate&prompt=none"
	if got != want {
		t.Fatalf("want %q, got %q", want, got)
	}
}

// deletingDirectory は Member の呼び出し中に、store からセッションを消す Directory（別タブの Logout を模す）。
type deletingDirectory struct {
	guildmember.Directory
	store  *webauthtest.SessionStore
	idHash string
}

func (d deletingDirectory) Member(ctx context.Context, userID string) (guildmember.Member, error) {
	_ = d.store.Delete(ctx, d.idHash)
	return d.Directory.Member(ctx, userID)
}

func TestResolve_LoggedOutDuringRecheck_ReturnsErrUnauthenticated(t *testing.T) {
	// 条件: 判定し直しの Member の呼び出し中に、別の要求がセッションを消した。
	// 内容: セッションを復活させず、ErrUnauthenticated を返す。
	sc := newScenario(alice())
	id := loggedIn(t, sc)
	members := deletingDirectory{Directory: sc.members, store: sc.store, idHash: fixedSessionIDHash}
	cfg := webauth.Config{StaffRoleID: staffRoleID}
	auth := webauth.NewAuthenticator(cfg, stubOAuth{userID: aliceID}, members, sc.store,
		func() time.Time { return loginTime.Add(webauth.RecheckInterval) }, bytes.NewReader(nil))

	_, err := auth.Resolve(context.Background(), id)

	if !errors.Is(err, webauth.ErrUnauthenticated) {
		t.Fatalf("want ErrUnauthenticated, got %v", err)
	}
	if keys := sc.store.Keys(); len(keys) != 0 {
		t.Fatalf("session must not be revived, got %v", keys)
	}
}
