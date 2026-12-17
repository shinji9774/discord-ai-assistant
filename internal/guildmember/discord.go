package guildmember

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// listPageSize は Discord の guild members 一覧の 1 回あたりの最大件数。
const listPageSize = 1000

const (
	botAuthorizationPrefix = "Bot "
	requestErrorPrefix     = "discord request"
)

type discordUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	GlobalName string `json:"global_name"`
	Bot        bool   `json:"bot"`
}

type discordMember struct {
	User  discordUser `json:"user"`
	Nick  string      `json:"nick"`
	Roles []string    `json:"roles"`
}

func (m discordMember) toMember() Member {
	return Member{
		UserID:      m.User.ID,
		DisplayName: displayName(m.Nick, m.User.GlobalName, m.User.Username),
		RoleIDs:     m.Roles,
	}
}

// matches は nick、global_name、username のいずれかに query が（大文字小文字を区別せず）含まれるかを返す。
func (m discordMember) matches(lowerQuery string) bool {
	for _, name := range []string{m.Nick, m.User.GlobalName, m.User.Username} {
		if strings.Contains(strings.ToLower(name), lowerQuery) {
			return true
		}
	}
	return false
}

type discordDirectory struct {
	client   *http.Client
	baseURL  string
	botToken string
	guildID  string
	clock    func() time.Time

	mu        sync.Mutex
	cached    []discordMember
	fetchedAt time.Time
}

// NewDiscordDirectory は Discord の REST で参加者を引く Directory を返す。
func NewDiscordDirectory(client *http.Client, baseURL, botToken, guildID string, clock func() time.Time) Directory {
	return &discordDirectory{
		client:   client,
		baseURL:  strings.TrimSuffix(baseURL, "/"),
		botToken: botToken,
		guildID:  guildID,
		clock:    clock,
	}
}

func (d *discordDirectory) Member(ctx context.Context, userID string) (Member, error) {
	endpoint := fmt.Sprintf("%s/guilds/%s/members/%s", d.baseURL, url.PathEscape(d.guildID), url.PathEscape(userID))
	var member discordMember
	status, err := d.getJSON(ctx, endpoint, &member)
	if status == http.StatusNotFound {
		return Member{}, ErrNotMember
	}
	if err != nil {
		return Member{}, err
	}
	return member.toMember(), nil
}

func (d *discordDirectory) Search(ctx context.Context, query string, limit int) ([]Member, error) {
	if limit <= 0 {
		return []Member{}, nil
	}
	all, err := d.allMembers(ctx)
	if err != nil {
		return nil, err
	}
	lowerQuery := strings.ToLower(query)
	found := []Member{}
	for _, m := range all {
		if m.User.Bot || !m.matches(lowerQuery) {
			continue
		}
		found = append(found, m.toMember())
	}
	slices.SortStableFunc(found, func(a, b Member) int { return cmp.Compare(a.DisplayName, b.DisplayName) })
	if len(found) > limit {
		found = found[:limit]
	}
	return found, nil
}

// allMembers は参加者全員を返す。MemberCacheTTL の間はキャッシュを使う。
func (d *discordDirectory) allMembers(ctx context.Context) ([]discordMember, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cached != nil && d.clock().Sub(d.fetchedAt) < MemberCacheTTL {
		return d.cached, nil
	}
	members, err := d.fetchAllMembers(ctx)
	if err != nil {
		return nil, err
	}
	d.cached = members
	d.fetchedAt = d.clock()
	return members, nil
}

// fetchAllMembers は返る件数が listPageSize 未満になるまで、最後の user.id を after に渡して取得する。
func (d *discordDirectory) fetchAllMembers(ctx context.Context) ([]discordMember, error) {
	all := []discordMember{}
	after := ""
	for {
		page, err := d.fetchPage(ctx, after)
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < listPageSize {
			return all, nil
		}
		after = page[len(page)-1].User.ID
	}
}

func (d *discordDirectory) fetchPage(ctx context.Context, after string) ([]discordMember, error) {
	query := url.Values{"limit": {strconv.Itoa(listPageSize)}}
	if after != "" {
		query.Set("after", after)
	}
	endpoint := fmt.Sprintf("%s/guilds/%s/members?%s", d.baseURL, url.PathEscape(d.guildID), query.Encode())
	var page []discordMember
	if _, err := d.getJSON(ctx, endpoint, &page); err != nil {
		return nil, err
	}
	return page, nil
}

// getJSON は GET して 2xx の本文を out に読む。非 2xx はステータスを含むエラーにし、ステータスも返す。
func (d *discordDirectory) getJSON(ctx context.Context, endpoint string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, fmt.Errorf(requestErrorPrefix+": %w", err)
	}
	req.Header.Set("Authorization", botAuthorizationPrefix+d.botToken)
	resp, err := d.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf(requestErrorPrefix+": %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return resp.StatusCode, fmt.Errorf(requestErrorPrefix+": unexpected status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return resp.StatusCode, fmt.Errorf("discord response: %w", err)
	}
	return resp.StatusCode, nil
}
