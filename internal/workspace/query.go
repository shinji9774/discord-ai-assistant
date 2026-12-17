package workspace

import (
	"encoding/json"
	"sort"
	"strings"
)

// ApplyView は View の絞り込み（すべて AND）と並べ替えを行に適用し、新しいスライスで返す。
// cols にない列を参照する条件・並べ替えは無視する。同値の行は元の Order 順になる。
func ApplyView(v View, cols []Column, rows []Row) []Row {
	colByID := make(map[ColumnID]Column, len(cols))
	for _, c := range cols {
		colByID[c.ID] = c
	}
	ordered := append([]Row(nil), rows...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Order < ordered[j].Order })

	filtered := filterRows(ordered, v.Filters, colByID)
	sortRows(filtered, v.Sorts, colByID)
	return filtered
}

func filterRows(rows []Row, filters []Filter, colByID map[ColumnID]Column) []Row {
	result := []Row{}
	for _, r := range rows {
		if matchesAll(r, filters, colByID) {
			result = append(result, r)
		}
	}
	return result
}

func matchesAll(r Row, filters []Filter, colByID map[ColumnID]Column) bool {
	for _, f := range filters {
		col, ok := colByID[f.ColumnID]
		if !ok {
			continue
		}
		if !matchesFilter(col, r.Cells[col.ID].Value, f) {
			return false
		}
	}
	return true
}

func matchesFilter(col Column, v CellValue, f Filter) bool {
	text, _ := AsText(col, v)
	switch f.Op {
	case FilterOpEquals:
		return matchesEquals(col, v, text, f.Value)
	case FilterOpContains:
		return strings.Contains(strings.ToLower(text), strings.ToLower(f.Value))
	case FilterOpIsEmpty:
		return text == ""
	case FilterOpIsNotEmpty:
		return text != ""
	case FilterOpBefore:
		return col.Type != ColumnDate || (text != "" && text < f.Value)
	case FilterOpAfter:
		return col.Type != ColumnDate || (text != "" && text > f.Value)
	}
	return true
}

func matchesEquals(col Column, v CellValue, text, want string) bool {
	switch col.Type {
	case ColumnMultiSelect, ColumnPerson:
		for _, e := range elements(col, v) {
			if e == want {
				return true
			}
		}
		return false
	}
	return text == want
}

// elements は multiSelect のラベル、person の名前を要素ごとに返す。解釈できない値は空。
func elements(col Column, v CellValue) []string {
	normalized, _, err := NormalizeValue(col, v)
	if err != nil {
		return nil
	}
	if col.Type == ColumnMultiSelect {
		var labels []string
		_ = json.Unmarshal(normalized, &labels)
		return labels
	}
	var people []Person
	_ = json.Unmarshal(normalized, &people)
	names := make([]string, 0, len(people))
	for _, p := range people {
		names = append(names, p.Name)
	}
	return names
}

// sortRows は rows が Order 順であることを前提に、安定ソートで同値の順を保つ。
func sortRows(rows []Row, sorts []Sort, colByID map[ColumnID]Column) {
	var active []Sort
	for _, s := range sorts {
		if _, ok := colByID[s.ColumnID]; ok {
			active = append(active, s)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		for _, s := range active {
			col := colByID[s.ColumnID]
			a, _ := AsText(col, rows[i].Cells[col.ID].Value)
			b, _ := AsText(col, rows[j].Cells[col.ID].Value)
			if c := compareText(a, b, s.Descending); c != 0 {
				return c < 0
			}
		}
		return false
	})
}

// compareText は空の値を昇順・降順のどちらでも最後にして、a が先なら負、後なら正、同値なら 0 を返す。
func compareText(a, b string, descending bool) int {
	switch {
	case a == b:
		return 0
	case a == "":
		return 1
	case b == "":
		return -1
	}
	if (a < b) != descending {
		return -1
	}
	return 1
}

// VisibleColumns は View が表示する列を、cols の順のまま返す。
// VisibleColumnIDs が空なら cols をそのまま返す。cols にない ID は無視する。
func VisibleColumns(v View, cols []Column) []Column {
	if len(v.VisibleColumnIDs) == 0 {
		return cols
	}
	visible := make(map[ColumnID]bool, len(v.VisibleColumnIDs))
	for _, id := range v.VisibleColumnIDs {
		visible[id] = true
	}
	result := []Column{}
	for _, c := range cols {
		if visible[c.ID] {
			result = append(result, c)
		}
	}
	return result
}
