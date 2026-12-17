package workspace

import "time"

const (
	// MaxRows は 1 つの表に置ける行数の上限。
	MaxRows = 1000
	// MaxPageContentBytes はページ本文（JSON）のバイト数の上限。
	MaxPageContentBytes = 350 * 1024
	// PageContentWarnRatio は本文が上限のこの割合を超えたら警告する目安。
	PageContentWarnRatio = 0.8
	// MaxCellChanges は 1 回の保存で受け付けるセル変更の数の上限。
	MaxCellChanges = 500
	// MaxTextLength は text 列の値の文字数の上限。
	MaxTextLength = 10000
	// TrashRetention はごみ箱に置いてから完全に削除するまでの期間。
	TrashRetention = 30 * 24 * time.Hour
)
