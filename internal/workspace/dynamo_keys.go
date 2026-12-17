package workspace

// DynamoDB の単一テーブルのキーと属性の名前。物理モデルは design.md「物理モデル」を参照。
const (
	attrPK     = "PK"
	attrSK     = "SK"
	attrGSI1PK = "GSI1PK"
	attrGSI1SK = "GSI1SK"
	attrTTL    = "ttl"

	attrTitle            = "title"
	attrContent          = "content"
	attrOrder            = "order"
	attrVersion          = "version"
	attrEmbeddedTableIDs = "embeddedTableIds"
	attrDeletedAt        = "deletedAt"
	attrDeletedBy        = "deletedBy"

	attrName     = "name"
	attrColumns  = "columns"
	attrRowCount = "rowCount"

	attrCells   = "cells"
	attrCellV   = "v"
	attrCellVer = "ver"

	attrLayout           = "layout"
	attrFilters          = "filters"
	attrSorts            = "sorts"
	attrVisibleColumnIDs = "visibleColumnIds"
	attrDateColumnID     = "dateColumnId"

	// GSI1 はページとメタ情報だけが持つ疎なインデックス。
	indexGSI1 = "GSI1"

	prefixPage  = "PAGE#"
	prefixTable = "TABLE#"
	prefixRow   = "ROW#"
	prefixView  = "VIEW#"

	// sortKeyMeta はページと表のメタ情報の SK。
	sortKeyMeta = "META"

	// gsi1PagePartition と gsi1TablePartition は GSI1 のパーティション値。
	gsi1PagePartition  = "PAGE"
	gsi1TablePartition = "TABLE"
)

func pageKey(id PageID) string   { return prefixPage + string(id) }
func tableKey(id TableID) string { return prefixTable + string(id) }
func rowSortKey(id RowID) string { return prefixRow + string(id) }
func viewSortKey(id ViewID) string {
	return prefixView + string(id)
}
