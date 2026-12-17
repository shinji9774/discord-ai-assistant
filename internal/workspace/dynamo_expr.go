package workspace

import (
	"fmt"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	// conditionJoiner は条件式をつなぐ演算子。
	conditionJoiner = " AND "
	// setJoiner は SET の代入をつなぐ区切り。
	setJoiner = ", "
	// firstCellVersion は新しいセルの version。
	firstCellVersion = 1
	// versionIncrement はページの保存で version を進める量。
	versionIncrement = 1
	// rowCountStep は行の追加・削除で rowCount を増減する量。
	rowCountStep = 1

	placeholderCells  = "#cells"
	placeholderVer    = "#ver"
	placeholderSK     = "#" + attrSK
	placeholderColumn = "#c"
)

// writeExpression は UpdateItem に渡す更新式・条件式と、そのプレースホルダの対応。
// プレースホルダは名前から決定的に付ける（列は ID の昇順の番号）。
type writeExpression struct {
	Update    string
	Condition string
	Names     map[string]string
	Values    map[string]types.AttributeValue
}

// attributeNames は式に使う属性名のプレースホルダ（# + 属性名）を作る。
func attributeNames(names ...string) map[string]string {
	refs := make(map[string]string, len(names))
	for _, n := range names {
		refs["#"+n] = n
	}
	return refs
}

// buildPageContentUpdate はページの本文の保存。order と deletedAt は書かない。
// version の一致とゴミ箱でないことを条件にする。
func buildPageContentUpdate(c PageContent, expectedVersion int) writeExpression {
	return writeExpression{
		Update:    "SET #title = :title, #content = :content, #embeddedTableIds = :embeddedTableIds, #version = #version + :one",
		Condition: "#version = :expectedVersion AND attribute_not_exists(#deletedAt)",
		Names:     attributeNames(attrTitle, attrContent, attrEmbeddedTableIDs, attrVersion, attrDeletedAt),
		Values: map[string]types.AttributeValue{
			":title":            stringAttr(c.Title),
			":content":          stringAttr(string(c.Content)),
			":embeddedTableIds": tableIDsAttr(c.EmbeddedTableIDs),
			":expectedVersion":  numberAttr(expectedVersion),
			":one":              numberAttr(versionIncrement),
		},
	}
}

// buildCellUpdate は 1 つのセルの更新。baseVersion が 0 なら新しいセルとして、行の存在と、セルがまだ無いことを条件にする。
func buildCellUpdate(colID ColumnID, v CellValue, baseVersion int) writeExpression {
	e := writeExpression{
		Update: "SET #cells.#col = :cell",
		Names:  map[string]string{placeholderCells: attrCells, "#col": string(colID)},
		Values: map[string]types.AttributeValue{":cell": cellAttr(v, baseVersion+1)},
	}
	if baseVersion == 0 {
		e.Condition = "attribute_exists(#SK) AND attribute_not_exists(#cells.#col)"
		e.Names[placeholderSK] = attrSK
		return e
	}
	e.Condition = "#cells.#col.#ver = :base"
	e.Names[placeholderVer] = attrCellVer
	e.Values[":base"] = numberAttr(baseVersion)
	return e
}

// buildRowCondition は、書き込むセルが無いときの AI の行の変更の条件（Update は空）。expected のセルの ver の一致と行の存在を条件にする。
func buildRowCondition(expected map[ColumnID]int) writeExpression {
	return buildRowExpression(nil, expected)
}

// buildRowUpdate は AI の行の変更。expected のセルは ver の一致、
// expected になく cells の書き込み先になるセルは、まだ無いことを条件にする（行の存在も条件）。
// 書き込むセルの version は、expected があればその値 + 1、なければ 1。
// 書き込むセルが無ければ Update は空（条件だけの式）で、使わない #cells は Names に入れない。
func buildRowUpdate(cells map[ColumnID]CellValue, expected map[ColumnID]int) writeExpression {
	return buildRowExpression(cells, expected)
}

func buildRowExpression(cells map[ColumnID]CellValue, expected map[ColumnID]int) writeExpression {
	e := writeExpression{
		Names:  map[string]string{placeholderSK: attrSK},
		Values: map[string]types.AttributeValue{},
	}
	conditions := []string{"attribute_exists(#SK)"}
	var assignments []string
	for i, colID := range unionColumnIDs(cells, expected) {
		column := fmt.Sprintf("%s%d", placeholderColumn, i)
		e.Names[placeholderCells] = attrCells
		e.Names[column] = string(colID)
		version, recorded := expected[colID]
		if recorded {
			verValue := fmt.Sprintf(":ver%d", i)
			e.Names[placeholderVer] = attrCellVer
			e.Values[verValue] = numberAttr(version)
			conditions = append(conditions, fmt.Sprintf("%s.%s.%s = %s", placeholderCells, column, placeholderVer, verValue))
		} else {
			conditions = append(conditions, fmt.Sprintf("attribute_not_exists(%s.%s)", placeholderCells, column))
		}
		value, written := cells[colID]
		if !written {
			continue
		}
		cellValue := fmt.Sprintf(":cell%d", i)
		e.Values[cellValue] = cellAttr(value, version+firstCellVersion)
		assignments = append(assignments, fmt.Sprintf("%s.%s = %s", placeholderCells, column, cellValue))
	}
	if len(assignments) > 0 {
		e.Update = "SET " + strings.Join(assignments, setJoiner)
	}
	e.Condition = strings.Join(conditions, conditionJoiner)
	return e
}

// buildRowDeleteGuard は、行の Delete の条件。読んだ時点の行から変わっていない（セルの数と、各セルの ver が同じ）ことを確かめる。
func buildRowDeleteGuard(row Row) writeExpression {
	e := writeExpression{
		Names:  map[string]string{placeholderSK: attrSK, placeholderCells: attrCells},
		Values: map[string]types.AttributeValue{":n": numberAttr(len(row.Cells))},
	}
	conditions := []string{"attribute_exists(#SK)", "size(#cells) = :n"}
	for i, colID := range sortedCellColumnIDs(row.Cells) {
		column := fmt.Sprintf("%s%d", placeholderColumn, i)
		verValue := fmt.Sprintf(":ver%d", i)
		e.Names[column] = string(colID)
		e.Names[placeholderVer] = attrCellVer
		e.Values[verValue] = numberAttr(row.Cells[colID].Version)
		conditions = append(conditions, fmt.Sprintf("%s.%s.%s = %s", placeholderCells, column, placeholderVer, verValue))
	}
	e.Condition = strings.Join(conditions, conditionJoiner)
	return e
}

func sortedCellColumnIDs(cells map[ColumnID]Cell) []ColumnID {
	ids := make([]ColumnID, 0, len(cells))
	for id := range cells {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// unionColumnIDs は 2 つのマップのキーの和集合を、ID の昇順で返す。
func unionColumnIDs(cells map[ColumnID]CellValue, expected map[ColumnID]int) []ColumnID {
	seen := make(map[ColumnID]struct{}, len(cells)+len(expected))
	for id := range cells {
		seen[id] = struct{}{}
	}
	for id := range expected {
		seen[id] = struct{}{}
	}
	ids := make([]ColumnID, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

// buildTableMetaUpdate は表のメタ情報の更新。rowCount とゴミ箱の状態は書かない。
// version の一致とゴミ箱でないことを条件にする。
func buildTableMetaUpdate(t Table, expectedVersion int) (writeExpression, error) {
	columns, err := marshalAttr(attrColumns, t.Columns)
	if err != nil {
		return writeExpression{}, err
	}
	return writeExpression{
		Update:    "SET #name = :name, #columns = :columns, #GSI1SK = :name, #version = :next",
		Condition: "#version = :expectedVersion AND attribute_not_exists(#deletedAt)",
		Names:     attributeNames(attrName, attrColumns, attrGSI1SK, attrVersion, attrDeletedAt),
		Values: map[string]types.AttributeValue{
			":name":            stringAttr(t.Name),
			":columns":         columns,
			":next":            numberAttr(expectedVersion + versionIncrement),
			":expectedVersion": numberAttr(expectedVersion),
		},
	}, nil
}

// buildOrderUpdate はページの並び順の更新。GSI1 の並び順も同じ値にする。
func buildOrderUpdate(order string) writeExpression {
	return writeExpression{
		Update:    "SET #order = :order, #GSI1SK = :order",
		Condition: "attribute_exists(#PK)",
		Names:     attributeNames(attrOrder, attrGSI1SK, attrPK),
		Values:    map[string]types.AttributeValue{":order": stringAttr(order)},
	}
}

// buildTrashSet は、ゴミ箱に入れる印と ttl をメタ情報に書く。
func buildTrashSet(mark TrashMark) writeExpression {
	return writeExpression{
		Update:    "SET #deletedAt = :deletedAt, #deletedBy = :deletedBy, #ttl = :ttl",
		Condition: "attribute_exists(#PK)",
		Names:     attributeNames(attrDeletedAt, attrDeletedBy, attrTTL, attrPK),
		Values: map[string]types.AttributeValue{
			":deletedAt": stringAttr(formatDeletedAt(mark.DeletedAt)),
			":deletedBy": actorAttr(mark.DeletedBy),
			":ttl":       numberAttr64(mark.PurgeAt.Unix()),
		},
	}
}

// buildTrashClear は、メタ情報からゴミ箱の印と ttl を外す。
func buildTrashClear() writeExpression {
	return writeExpression{
		Update:    "REMOVE #deletedAt, #deletedBy, #ttl",
		Condition: "attribute_exists(#PK)",
		Names:     attributeNames(attrDeletedAt, attrDeletedBy, attrTTL, attrPK),
	}
}

// buildTTLSet は行やビューに ttl を付ける。
func buildTTLSet(mark TrashMark) writeExpression {
	return writeExpression{
		Update:    "SET #ttl = :ttl",
		Condition: "attribute_exists(#PK)",
		Names:     attributeNames(attrTTL, attrPK),
		Values:    map[string]types.AttributeValue{":ttl": numberAttr64(mark.PurgeAt.Unix())},
	}
}

// buildTTLRemove は行やビューから ttl を外す。
func buildTTLRemove() writeExpression {
	return writeExpression{
		Update:    "REMOVE #ttl",
		Condition: "attribute_exists(#PK)",
		Names:     attributeNames(attrTTL, attrPK),
	}
}

// buildRowInsertCounter はメタ情報の rowCount を 1 増やす。ゴミ箱の表か、rowLimit に達していれば条件で失敗する。
// ゴミ箱の判定が要るのは、表をゴミ箱に移す操作が子項目のキーを集めた後に行が入ると、ttl の無い行が残るため。
func buildRowInsertCounter(rowLimit int) writeExpression {
	return writeExpression{
		Update:    "SET #rowCount = #rowCount + :one",
		Condition: "attribute_not_exists(#deletedAt) AND #rowCount < :limit",
		Names:     attributeNames(attrRowCount, attrDeletedAt),
		Values: map[string]types.AttributeValue{
			":one":   numberAttr(rowCountStep),
			":limit": numberAttr(rowLimit),
		},
	}
}

// buildRowDeleteCounter はメタ情報の rowCount を 1 減らす。0 より大きいことを条件にする。
func buildRowDeleteCounter() writeExpression {
	return writeExpression{
		Update:    "SET #rowCount = #rowCount - :one",
		Condition: "#rowCount > :zero",
		Names:     attributeNames(attrRowCount),
		Values: map[string]types.AttributeValue{
			":one":  numberAttr(rowCountStep),
			":zero": numberAttr(0),
		},
	}
}

// buildRowAbsentCondition は、その行がまだ無いことを条件にする（行の Put 用）。
func buildRowAbsentCondition() writeExpression {
	return writeExpression{Condition: "attribute_not_exists(#SK)", Names: map[string]string{placeholderSK: attrSK}}
}

// buildActiveTableGuard は、表のメタ情報があり、ゴミ箱にないことを条件にする。
func buildActiveTableGuard() writeExpression {
	return writeExpression{
		Condition: "attribute_exists(#PK) AND attribute_not_exists(#deletedAt)",
		Names:     attributeNames(attrPK, attrDeletedAt),
	}
}

// buildAbsentCondition は、項目がまだ無いことを条件にする（ページとメタ情報の新規作成用）。
func buildAbsentCondition() writeExpression {
	return writeExpression{Condition: "attribute_not_exists(#PK)", Names: attributeNames(attrPK)}
}

// buildPartitionCondition は、パーティションキー（属性名と値を指定）の Query 用の条件。
func buildPartitionCondition(attr, value string) writeExpression {
	return writeExpression{
		Condition: "#pk = :pk",
		Names:     map[string]string{"#pk": attr},
		Values:    map[string]types.AttributeValue{":pk": stringAttr(value)},
	}
}

// buildChildKeyCondition は、表の行とビュー（SK が ROW# 以降）だけを Query する条件。
// SK の辞書順は META < ROW# < VIEW# なので、ROW# 以上でメタ情報を除ける。
func buildChildKeyCondition(id TableID) writeExpression {
	return writeExpression{
		Condition: "#pk = :pk AND #sk >= :rows",
		Names:     map[string]string{"#pk": attrPK, "#sk": attrSK},
		Values: map[string]types.AttributeValue{
			":pk":   stringAttr(tableKey(id)),
			":rows": stringAttr(prefixRow),
		},
	}
}

// buildViewKeyCondition は、表のビューだけ（SK が VIEW# で始まる）を Query する条件。
func buildViewKeyCondition(id TableID) writeExpression {
	return writeExpression{
		Condition: "#pk = :pk AND begins_with(#sk, :views)",
		Names:     map[string]string{"#pk": attrPK, "#sk": attrSK},
		Values: map[string]types.AttributeValue{
			":pk":    stringAttr(tableKey(id)),
			":views": stringAttr(prefixView),
		},
	}
}

func (e writeExpression) names() map[string]string {
	if len(e.Names) == 0 {
		return nil
	}
	return e.Names
}

func (e writeExpression) values() map[string]types.AttributeValue {
	if len(e.Values) == 0 {
		return nil
	}
	return e.Values
}

func (e writeExpression) update() *string    { return optionalString(e.Update) }
func (e writeExpression) condition() *string { return optionalString(e.Condition) }

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
