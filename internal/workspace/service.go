package workspace

import "time"

// Service はワークスペースの操作をまとめ、規則（上限、ゴミ箱、衝突）を守らせる。
// 権限の判定はしない（入口が行う）。
type Service struct {
	store Store
	clock func() time.Time
}

func NewService(store Store, clock func() time.Time) *Service {
	return &Service{store: store, clock: clock}
}
