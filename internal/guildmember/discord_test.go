package guildmember_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"discord-ai-assistant/internal/guildmember"
)

const (
	testGuildID   = "guild-1"
	testBotToken  = "token-x"
	pageSize      = 1000
	extraMembers  = 5
	searchLimit   = 10
	afterCacheTTL = guildmember.MemberCacheTTL + time.Second
)

type fakeUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name,omitempty"`
	Bot        bool   `json:"bot,omitempty"`
}

type fakeGuildMember struct {
	User  fakeUser `json:"user"`
	Nick  string   `json:"nick,omitempty"`
	Roles []string `json:"roles"`
}

// fakeDiscord は Discord の guild members REST を返す httptest.Server とリクエスト記録を持つ。
type fakeDiscord struct {
	server   *httptest.Server
	members  []fakeGuildMember // ID の昇順
	requests atomic.Int32
	mu       sync.Mutex
	queries  []string
	auth     string
}

func newFakeDiscord(t *testing.T, members ...fakeGuildMember) *fakeDiscord {
	t.Helper()
	f := &fakeDiscord{members: members}
	f.server = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeDiscord) handle(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	f.mu.Lock()
	f.auth = r.Header.Get("Authorization")
	f.queries = append(f.queries, r.URL.RequestURI())
	f.mu.Unlock()
	if r.URL.Path == fmt.Sprintf("/guilds/%s/members", testGuildID) {
		f.handleList(w, r)
		return
	}
	for _, m := range f.members {
		if r.URL.Path == fmt.Sprintf("/guilds/%s/members/%s", testGuildID, m.User.ID) {
			_ = json.NewEncoder(w).Encode(m)
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func (f *fakeDiscord) handleList(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	after := r.URL.Query().Get("after")
	page := []fakeGuildMember{}
	for _, m := range f.members {
		if m.User.ID <= after || len(page) >= limit {
			continue
		}
		page = append(page, m)
	}
	_ = json.NewEncoder(w).Encode(page)
}

func (f *fakeDiscord) recorded() (auth string, queries []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.auth, append([]string(nil), f.queries...)
}

func (f *fakeDiscord) directory(clock func() time.Time) guildmember.Directory {
	return guildmember.NewDiscordDirectory(f.server.Client(), f.server.URL, testBotToken, testGuildID, clock)
}

func fixedClock() func() time.Time {
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	return func() time.Time { return now }
}

func requireNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func assertEqual(t *testing.T, want, got any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Errorf("want %#v, got %#v", want, got)
	}
}

func assertErrorContains(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), substr) {
		t.Errorf("want error containing %q, got %v", substr, err)
	}
}

func displayNames(members []guildmember.Member) []string {
	names := []string{}
	for _, m := range members {
		names = append(names, m.DisplayName)
	}
	return names
}

func TestMember_NotInGuild_ReturnsErrNotMember(t *testing.T) {
	// 条件: Discord が 404 を返す（サーバーに参加していないユーザー）。
	// 内容: Member が guildmember.ErrNotMember を返す。
	fake := newFakeDiscord(t)
	dir := fake.directory(fixedClock())

	_, err := dir.Member(context.Background(), "u-unknown")

	if !errors.Is(err, guildmember.ErrNotMember) {
		t.Errorf("want ErrNotMember, got %v", err)
	}
}

func TestMember_InGuild_ReturnsMemberWithRolesAndBotAuthorization(t *testing.T) {
	// 条件: 参加者が存在する。
	// 内容: 表示名とロールを返し、Authorization ヘッダは "Bot <token>" になる。
	fake := newFakeDiscord(t, fakeGuildMember{
		User: fakeUser{ID: "u1", Username: "alice"}, Nick: "Alice N", Roles: []string{"r1", "r2"},
	})
	dir := fake.directory(fixedClock())

	got, err := dir.Member(context.Background(), "u1")

	requireNoError(t, err)
	assertEqual(t, guildmember.Member{UserID: "u1", DisplayName: "Alice N", RoleIDs: []string{"r1", "r2"}}, got)
	auth, _ := fake.recorded()
	assertEqual(t, "Bot "+testBotToken, auth)
}

func TestMember_DiscordServerError_ReturnsErrorWithStatus(t *testing.T) {
	// 条件: Discord が 500 を返す。
	// 内容: ステータスを含むエラーを返し、ErrNotMember にはならない。
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	dir := guildmember.NewDiscordDirectory(server.Client(), server.URL, testBotToken, testGuildID, fixedClock())

	_, err := dir.Member(context.Background(), "u1")

	assertErrorContains(t, err, "500")
	if errors.Is(err, guildmember.ErrNotMember) {
		t.Errorf("must not be ErrNotMember: %v", err)
	}
}

func TestSearch_MatchesGlobalNameSubstring_ReturnsMember(t *testing.T) {
	// 条件: global_name の途中の文字列（大文字小文字違い）で検索する。bot は同名でも含まれる。
	// 内容: 該当する人だけが返り、bot は除かれる。
	fake := newFakeDiscord(t,
		fakeGuildMember{User: fakeUser{ID: "u1", Username: "alice", GlobalName: "Alice Wonder"}},
		fakeGuildMember{User: fakeUser{ID: "u2", Username: "bob", GlobalName: "Bob"}},
		fakeGuildMember{User: fakeUser{ID: "u3", Username: "wonderbot", Bot: true}},
	)
	dir := fake.directory(fixedClock())

	got, err := dir.Search(context.Background(), "onDER", searchLimit)

	requireNoError(t, err)
	assertEqual(t, []guildmember.Member{{UserID: "u1", DisplayName: "Alice Wonder"}}, got)
}

func TestSearch_MoreThan1000Members_FollowsAfterCursor(t *testing.T) {
	// 条件: 参加者が 1000 人を超える（1005 人）。
	// 内容: 最後の user.id を after に渡して続きを取得し、2 ページ目の人も見つかる。
	members := []fakeGuildMember{}
	for i := 0; i < pageSize+extraMembers; i++ {
		id := fmt.Sprintf("%05d", i)
		members = append(members, fakeGuildMember{User: fakeUser{ID: id, Username: "user" + id}})
	}
	fake := newFakeDiscord(t, members...)
	dir := fake.directory(fixedClock())

	got, err := dir.Search(context.Background(), "user01004", searchLimit)

	requireNoError(t, err)
	assertEqual(t, []string{"user01004"}, displayNames(got))
	_, queries := fake.recorded()
	assertEqual(t, []string{
		"/guilds/guild-1/members?limit=1000",
		"/guilds/guild-1/members?after=00999&limit=1000",
	}, queries)
}

// cachedDirectory は 1 度検索済み（キャッシュ済み）の Directory と、時計を進める関数を返す。
func cachedDirectory(t *testing.T) (*fakeDiscord, guildmember.Directory, func(time.Duration)) {
	t.Helper()
	fake := newFakeDiscord(t, fakeGuildMember{User: fakeUser{ID: "u1", Username: "alice"}})
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	dir := fake.directory(func() time.Time { return now })
	_, err := dir.Search(context.Background(), "alice", searchLimit)
	requireNoError(t, err)
	return fake, dir, func(d time.Duration) { now = now.Add(d) }
}

func TestSearch_WithinCacheTTL_DoesNotCallDiscordAgain(t *testing.T) {
	// 条件: 1 度検索した後、TTL 内に同じ Directory で再度検索する。
	// 内容: Discord への要求数が増えない。
	fake, dir, advance := cachedDirectory(t)
	before := fake.requests.Load()
	advance(guildmember.MemberCacheTTL - time.Second)

	_, err := dir.Search(context.Background(), "alice", searchLimit)

	requireNoError(t, err)
	assertEqual(t, before, fake.requests.Load())
}

func TestSearch_AfterCacheTTL_CallsDiscordAgain(t *testing.T) {
	// 条件: 1 度検索した後、時計を TTL（5 分）より進めて再度検索する。
	// 内容: Discord への要求数が増える。
	fake, dir, advance := cachedDirectory(t)
	before := fake.requests.Load()
	advance(afterCacheTTL)

	_, err := dir.Search(context.Background(), "alice", searchLimit)

	requireNoError(t, err)
	if fake.requests.Load() <= before {
		t.Errorf("want requests to increase after TTL: %d -> %d", before, fake.requests.Load())
	}
}

func TestSearch_NonPositiveLimit_ReturnsEmpty(t *testing.T) {
	// 条件: limit が 0 以下。
	// 内容: panic せず空のスライスを返す。
	fake := newFakeDiscord(t, fakeGuildMember{User: fakeUser{ID: "u1", Username: "alice"}})
	dir := fake.directory(fixedClock())

	got, err := dir.Search(context.Background(), "alice", 0)

	requireNoError(t, err)
	assertEqual(t, []guildmember.Member{}, got)
}

func TestSearch_DiscordServerError_ReturnsErrorWithStatus(t *testing.T) {
	// 条件: Discord が 503 を返す。
	// 内容: ステータスを含むエラーを返す。
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	dir := guildmember.NewDiscordDirectory(server.Client(), server.URL, testBotToken, testGuildID, fixedClock())

	_, err := dir.Search(context.Background(), "a", searchLimit)

	assertErrorContains(t, err, "503")
}
