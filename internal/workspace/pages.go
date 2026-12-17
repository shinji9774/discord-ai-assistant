package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"discord-ai-assistant/internal/workspace/blocknote"
	"discord-ai-assistant/internal/workspace/orderkey"
	"github.com/google/uuid"
)

const (
	// initialPageVersion は作成直後のページの version。
	initialPageVersion = 1
	// emptyPageContent は本文の指定がないページの本文。
	emptyPageContent = "[]"
)

// ListPages はゴミ箱のページを除き、Order 順に返す。
func (s *Service) ListPages(ctx context.Context) ([]PageSummary, error) {
	metas, err := s.activePageMetas(ctx)
	if err != nil {
		return nil, err
	}
	return summarizePages(metas), nil
}

// CreatePage は in.Order が空なら、全ページ（ゴミ箱を含む）の最後の Order の後ろに作る。
// in.Order が空でなく、有効な並び順キーでもなければ *InvalidValueError。
func (s *Service) CreatePage(ctx context.Context, by Actor, in NewPage) (Page, error) {
	if err := checkOptionalOrder(in.Order); err != nil {
		return Page{}, err
	}
	order := in.Order
	if order == "" {
		var err error
		if order, err = s.nextPageOrder(ctx); err != nil {
			return Page{}, err
		}
	}
	content := in.Content
	if content == nil {
		content = json.RawMessage(emptyPageContent)
	}
	page := Page{
		PageMeta: PageMeta{
			ID:               PageID(uuid.NewString()),
			Title:            in.Title,
			Order:            order,
			EmbeddedTableIDs: []TableID{},
		},
		Content: content,
		Version: initialPageVersion,
	}
	if err := s.store.CreatePage(ctx, page); err != nil {
		return Page{}, err
	}
	return page, nil
}

// GetPage はゴミ箱のページも、Trash を付けて返す（編集画面でゴミ箱にあることを示すため）。
func (s *Service) GetPage(ctx context.Context, id PageID) (Page, error) {
	return s.store.GetPage(ctx, id)
}

// SavePage はタイトル、本文、EmbeddedTableIDs、version だけを書き換える。
func (s *Service) SavePage(ctx context.Context, by Actor, in SavePageInput) (Page, error) {
	if len(in.Content) > MaxPageContentBytes {
		return Page{}, ErrTooLarge
	}
	tableIDs, err := blocknote.EmbeddedTableIDs(in.Content)
	if err != nil {
		return Page{}, fmt.Errorf("本文から表の埋め込みを取り出せません: %w", err)
	}
	content := PageContent{
		Title:            in.Title,
		Content:          in.Content,
		EmbeddedTableIDs: toTableIDs(tableIDs),
	}
	return s.store.UpdatePageContent(ctx, in.ID, content, in.BaseVersion)
}

// ReorderPage は version を変えずに並び順だけを変える。order が有効な並び順キーでなければ *InvalidValueError。
func (s *Service) ReorderPage(ctx context.Context, id PageID, order string) error {
	if err := checkOrder(order); err != nil {
		return err
	}
	return s.store.UpdatePageOrder(ctx, id, order)
}

// FindPages はタイトルの部分一致（大文字小文字を区別しない）で探し、完全一致を先頭にする。
func (s *Service) FindPages(ctx context.Context, titlePart string) ([]PageSummary, error) {
	metas, err := s.activePageMetas(ctx)
	if err != nil {
		return nil, err
	}
	want := normalizeForMatch(titlePart)
	var exact, partial []PageMeta
	for _, m := range metas {
		switch {
		case MatchesExactly(m.Title, titlePart):
			exact = append(exact, m)
		case strings.Contains(normalizeForMatch(m.Title), want):
			partial = append(partial, m)
		}
	}
	return summarizePages(append(exact, partial...)), nil
}

// activePageMetas はゴミ箱のページを除き、Order 順に返す。
// 期限（PurgeAt）を過ぎたページもゴミ箱にあるものなので、同じく除かれる。
func (s *Service) activePageMetas(ctx context.Context) ([]PageMeta, error) {
	metas, err := s.store.ListPageMetas(ctx)
	if err != nil {
		return nil, err
	}
	active := make([]PageMeta, 0, len(metas))
	for _, m := range metas {
		if m.Trash == nil {
			active = append(active, m)
		}
	}
	sortPageMetas(active)
	return active, nil
}

func (s *Service) nextPageOrder(ctx context.Context) (string, error) {
	metas, err := s.store.ListPageMetas(ctx)
	if err != nil {
		return "", err
	}
	last := ""
	for _, m := range metas {
		if m.Order > last {
			last = m.Order
		}
	}
	return orderkey.After(last)
}

// sortPageMetas は Order 順に並べる。Order が同じときは ID で決め、並びを一意にする。
// GSI1 は結果整合のため、作成直後の 2 ページが同じ Order になりうる。
func sortPageMetas(metas []PageMeta) {
	sort.Slice(metas, func(i, j int) bool {
		if metas[i].Order != metas[j].Order {
			return metas[i].Order < metas[j].Order
		}
		return metas[i].ID < metas[j].ID
	})
}

func summarizePages(metas []PageMeta) []PageSummary {
	summaries := make([]PageSummary, 0, len(metas))
	for _, m := range metas {
		summaries = append(summaries, PageSummary{ID: m.ID, Title: m.Title, Order: m.Order})
	}
	return summaries
}

func toTableIDs(ids []string) []TableID {
	tableIDs := make([]TableID, 0, len(ids))
	for _, id := range ids {
		tableIDs = append(tableIDs, TableID(id))
	}
	return tableIDs
}
