package workspace

import (
	"context"
	"sort"
)

// TrashPage はページをゴミ箱に移す。既にゴミ箱にあれば ErrInTrash。
func (s *Service) TrashPage(ctx context.Context, by Actor, id PageID) error {
	page, err := s.store.GetPage(ctx, id)
	if err != nil {
		return err
	}
	if page.Trash != nil {
		return ErrInTrash
	}
	return s.store.SetPageTrash(ctx, id, s.newTrashMark(by))
}

// TrashTable は表をゴミ箱に移す。既にゴミ箱にあれば ErrInTrash。
// 行とビューの ttl は Store の責務。
func (s *Service) TrashTable(ctx context.Context, by Actor, id TableID) error {
	table, err := s.tableMeta(ctx, id)
	if err != nil {
		return err
	}
	if table.Trash != nil {
		return ErrInTrash
	}
	return s.store.SetTableTrash(ctx, id, s.newTrashMark(by))
}

// RestorePage はゴミ箱のページを戻す。ゴミ箱にないページは何もしない。
// 期限（PurgeAt）を過ぎたページは、もう無いものとして ErrNotFound。
func (s *Service) RestorePage(ctx context.Context, id PageID) error {
	page, err := s.store.GetPage(ctx, id)
	if err != nil {
		return err
	}
	if page.Trash == nil {
		return nil
	}
	if s.isExpired(*page.Trash) {
		return ErrNotFound
	}
	return s.store.SetPageTrash(ctx, id, nil)
}

// RestoreTable はゴミ箱の表を戻す。ゴミ箱にない表は何もしない。
// 期限（PurgeAt）を過ぎた表は、もう無いものとして ErrNotFound。
func (s *Service) RestoreTable(ctx context.Context, id TableID) error {
	table, err := s.tableMeta(ctx, id)
	if err != nil {
		return err
	}
	if table.Trash == nil {
		return nil
	}
	if s.isExpired(*table.Trash) {
		return ErrNotFound
	}
	return s.store.SetTableTrash(ctx, id, nil)
}

// ListTrash は期限（PurgeAt）を過ぎていないゴミ箱のページと表を、削除が新しい順に返す。
func (s *Service) ListTrash(ctx context.Context) ([]TrashItem, error) {
	pages, err := s.store.ListPageMetas(ctx)
	if err != nil {
		return nil, err
	}
	tables, err := s.store.ListTableMetas(ctx)
	if err != nil {
		return nil, err
	}
	var items []TrashItem
	for _, p := range pages {
		if p.Trash != nil && !s.isExpired(*p.Trash) {
			items = append(items, TrashItem{Kind: TrashPage, ID: string(p.ID), Name: p.Title, Mark: *p.Trash})
		}
	}
	for _, t := range tables {
		if t.Trash != nil && !s.isExpired(*t.Trash) {
			items = append(items, TrashItem{Kind: TrashTable, ID: string(t.ID), Name: t.Name, Mark: *t.Trash})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Mark.DeletedAt.After(items[j].Mark.DeletedAt) })
	return items, nil
}

func (s *Service) newTrashMark(by Actor) *TrashMark {
	now := s.clock()
	return &TrashMark{DeletedAt: now, DeletedBy: by, PurgeAt: now.Add(TrashRetention)}
}

// isExpired は PurgeAt を過ぎたかを返す。DynamoDB の TTL による削除は遅れることがあるため、読み出し時にも見る。
func (s *Service) isExpired(mark TrashMark) bool {
	return s.clock().After(mark.PurgeAt)
}
