package workspace

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

const (
	// deletedAtLayout は deletedAt の保存形式。
	deletedAtLayout = time.RFC3339Nano
	// emptyCellValue は値が空のセルを保存するときの JSON。
	emptyCellValue = "null"
	// attrActorUserID と attrActorName は deletedBy の中の属性名。
	attrActorUserID = "userId"
	attrActorName   = "name"

	errorMessageMissingAttribute = "属性 %s がありません"
	errorMessageInvalidAttribute = "属性 %s の形式が不正です: %w"
	errorMessageMarshalAttribute = "failed to marshal attribute %s: %w"
)

// item は DynamoDB の 1 項目。
type item = map[string]types.AttributeValue

func stringAttr(s string) types.AttributeValue { return &types.AttributeValueMemberS{Value: s} }

func numberAttr(n int) types.AttributeValue { return numberAttr64(int64(n)) }

func numberAttr64(n int64) types.AttributeValue {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(n, 10)}
}

func tableIDsAttr(ids []TableID) types.AttributeValue {
	list := make([]types.AttributeValue, 0, len(ids))
	for _, id := range ids {
		list = append(list, stringAttr(string(id)))
	}
	return &types.AttributeValueMemberL{Value: list}
}

// marshalAttr は、列・フィルタなど、文字列と数値だけの構造体を保存形式にする。
// 保存形式の属性名は、構造体の dynamodbav タグで固定している。
func marshalAttr(name string, v any) (types.AttributeValue, error) {
	av, err := attributevalue.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf(errorMessageMarshalAttribute, name, err)
	}
	return av, nil
}

func cellAttr(v CellValue, version int) types.AttributeValue {
	value := string(v)
	if value == "" {
		value = emptyCellValue
	}
	return &types.AttributeValueMemberM{Value: item{
		attrCellV:   stringAttr(value),
		attrCellVer: numberAttr(version),
	}}
}

func actorAttr(a Actor) types.AttributeValue {
	return &types.AttributeValueMemberM{Value: item{
		attrActorUserID: stringAttr(a.UserID),
		attrActorName:   stringAttr(a.Name),
	}}
}

func formatDeletedAt(t time.Time) string { return t.UTC().Format(deletedAtLayout) }

// putTrash は mark があれば、メタ情報にゴミ箱の印と ttl を足す。
func putTrash(it item, mark *TrashMark) {
	if mark == nil {
		return
	}
	it[attrDeletedAt] = stringAttr(formatDeletedAt(mark.DeletedAt))
	it[attrDeletedBy] = actorAttr(mark.DeletedBy)
	it[attrTTL] = numberAttr64(mark.PurgeAt.Unix())
}

// itemReader は項目から属性を順に読み、最初の失敗だけを覚える。
type itemReader struct {
	item item
	err  error
}

func (r *itemReader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

func (r *itemReader) str(name string) string {
	v, ok := r.item[name].(*types.AttributeValueMemberS)
	if !ok {
		r.fail(fmt.Errorf(errorMessageMissingAttribute, name))
		return ""
	}
	return v.Value
}

func (r *itemReader) int64(name string) int64 {
	v, ok := r.item[name].(*types.AttributeValueMemberN)
	if !ok {
		r.fail(fmt.Errorf(errorMessageMissingAttribute, name))
		return 0
	}
	n, err := strconv.ParseInt(v.Value, 10, 64)
	if err != nil {
		r.fail(fmt.Errorf(errorMessageInvalidAttribute, name, err))
	}
	return n
}

func (r *itemReader) int(name string) int { return int(r.int64(name)) }

// unmarshal は name の属性を dst に読む。属性が無い・NULL のときは dst を変えない。
func (r *itemReader) unmarshal(name string, dst any) {
	v, ok := r.item[name]
	if !ok {
		return
	}
	if err := attributevalue.Unmarshal(v, dst); err != nil {
		r.fail(fmt.Errorf(errorMessageInvalidAttribute, name, err))
	}
}

func (r *itemReader) tableIDs(name string) []TableID {
	ids := []TableID{}
	var raw []string
	r.unmarshal(name, &raw)
	for _, id := range raw {
		ids = append(ids, TableID(id))
	}
	return ids
}

func (r *itemReader) trash() *TrashMark {
	if _, trashed := r.item[attrDeletedAt]; !trashed {
		return nil
	}
	deletedAt, err := time.Parse(deletedAtLayout, r.str(attrDeletedAt))
	if err != nil {
		r.fail(fmt.Errorf(errorMessageInvalidAttribute, attrDeletedAt, err))
	}
	by := &itemReader{item: mapAttr(r.item[attrDeletedBy])}
	mark := &TrashMark{
		DeletedAt: deletedAt.UTC(),
		DeletedBy: Actor{UserID: by.str(attrActorUserID), Name: by.str(attrActorName)},
		PurgeAt:   time.Unix(r.int64(attrTTL), 0).UTC(),
	}
	r.fail(by.err)
	return mark
}

func mapAttr(v types.AttributeValue) item {
	m, ok := v.(*types.AttributeValueMemberM)
	if !ok {
		return item{}
	}
	return m.Value
}

// pageToItem はページを保存形式にする。GSI1 には order を並び順として持たせる。
func pageToItem(p Page) item {
	it := item{
		attrPK:               stringAttr(pageKey(p.ID)),
		attrSK:               stringAttr(sortKeyMeta),
		attrGSI1PK:           stringAttr(gsi1PagePartition),
		attrGSI1SK:           stringAttr(p.Order),
		attrTitle:            stringAttr(p.Title),
		attrContent:          stringAttr(string(p.Content)),
		attrOrder:            stringAttr(p.Order),
		attrVersion:          numberAttr(p.Version),
		attrEmbeddedTableIDs: tableIDsAttr(p.EmbeddedTableIDs),
	}
	putTrash(it, p.Trash)
	return it
}

// pageMetaFromItem は GSI1 の射影（本文と version を含まない）からも読める。
func pageMetaFromItem(it item) (PageMeta, error) {
	r := &itemReader{item: it}
	meta := PageMeta{
		ID:               PageID(strings.TrimPrefix(r.str(attrPK), prefixPage)),
		Title:            r.str(attrTitle),
		Order:            r.str(attrOrder),
		EmbeddedTableIDs: r.tableIDs(attrEmbeddedTableIDs),
		Trash:            r.trash(),
	}
	return meta, r.err
}

func pageFromItem(it item) (Page, error) {
	meta, err := pageMetaFromItem(it)
	if err != nil {
		return Page{}, err
	}
	r := &itemReader{item: it}
	page := Page{
		PageMeta: meta,
		Content:  json.RawMessage(r.str(attrContent)),
		Version:  r.int(attrVersion),
	}
	return page, r.err
}

// tableToItem は表のメタ情報を保存形式にする。GSI1 には name を並び順として持たせる。
func tableToItem(t Table) (item, error) {
	columns, err := marshalAttr(attrColumns, t.Columns)
	if err != nil {
		return nil, err
	}
	it := item{
		attrPK:       stringAttr(tableKey(t.ID)),
		attrSK:       stringAttr(sortKeyMeta),
		attrGSI1PK:   stringAttr(gsi1TablePartition),
		attrGSI1SK:   stringAttr(t.Name),
		attrName:     stringAttr(t.Name),
		attrColumns:  columns,
		attrRowCount: numberAttr(t.RowCount),
		attrVersion:  numberAttr(t.Version),
	}
	putTrash(it, t.Trash)
	return it, nil
}

// tableSummaryFromItem は GSI1 の射影（列・rowCount・version を含まない）から、ID、Name、Trash だけを読む。
func tableSummaryFromItem(it item) (Table, error) {
	r := &itemReader{item: it}
	t := Table{
		ID:    TableID(strings.TrimPrefix(r.str(attrPK), prefixTable)),
		Name:  r.str(attrName),
		Trash: r.trash(),
	}
	return t, r.err
}

func tableFromItem(it item) (Table, error) {
	t, err := tableSummaryFromItem(it)
	if err != nil {
		return Table{}, err
	}
	r := &itemReader{item: it}
	r.unmarshal(attrColumns, &t.Columns)
	t.RowCount = r.int(attrRowCount)
	t.Version = r.int(attrVersion)
	return t, r.err
}

func rowToItem(id TableID, row Row) item {
	cells := make(item, len(row.Cells))
	for colID, c := range row.Cells {
		cells[string(colID)] = cellAttr(c.Value, c.Version)
	}
	return item{
		attrPK:    stringAttr(tableKey(id)),
		attrSK:    stringAttr(rowSortKey(row.ID)),
		attrOrder: stringAttr(row.Order),
		attrCells: &types.AttributeValueMemberM{Value: cells},
	}
}

func rowFromItem(it item) (Row, error) {
	r := &itemReader{item: it}
	row := Row{
		ID:    RowID(strings.TrimPrefix(r.str(attrSK), prefixRow)),
		Order: r.str(attrOrder),
		Cells: map[ColumnID]Cell{},
	}
	for colID, v := range mapAttr(it[attrCells]) {
		cell, err := cellFromAttr(v)
		if err != nil {
			return Row{}, fmt.Errorf(errorMessageInvalidAttribute, attrCells+"."+colID, err)
		}
		row.Cells[ColumnID(colID)] = cell
	}
	return row, r.err
}

func cellFromAttr(v types.AttributeValue) (Cell, error) {
	r := &itemReader{item: mapAttr(v)}
	cell := Cell{Value: json.RawMessage(r.str(attrCellV)), Version: r.int(attrCellVer)}
	return cell, r.err
}

func viewToItem(id TableID, v View) (item, error) {
	filters, err := marshalAttr(attrFilters, v.Filters)
	if err != nil {
		return nil, err
	}
	sorts, err := marshalAttr(attrSorts, v.Sorts)
	if err != nil {
		return nil, err
	}
	visibleColumnIDs, err := marshalAttr(attrVisibleColumnIDs, v.VisibleColumnIDs)
	if err != nil {
		return nil, err
	}
	return item{
		attrPK:               stringAttr(tableKey(id)),
		attrSK:               stringAttr(viewSortKey(v.ID)),
		attrName:             stringAttr(v.Name),
		attrLayout:           stringAttr(string(v.Layout)),
		attrFilters:          filters,
		attrSorts:            sorts,
		attrVisibleColumnIDs: visibleColumnIDs,
		attrDateColumnID:     stringAttr(string(v.DateColumnID)),
		attrOrder:            stringAttr(v.Order),
	}, nil
}

func viewFromItem(it item) (View, error) {
	r := &itemReader{item: it}
	v := View{
		ID:           ViewID(strings.TrimPrefix(r.str(attrSK), prefixView)),
		Name:         r.str(attrName),
		Layout:       Layout(r.str(attrLayout)),
		DateColumnID: ColumnID(r.str(attrDateColumnID)),
		Order:        r.str(attrOrder),
	}
	r.unmarshal(attrFilters, &v.Filters)
	r.unmarshal(attrSorts, &v.Sorts)
	r.unmarshal(attrVisibleColumnIDs, &v.VisibleColumnIDs)
	return v, r.err
}
