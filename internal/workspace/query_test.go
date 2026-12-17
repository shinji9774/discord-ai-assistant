package workspace_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"discord-ai-assistant/internal/workspace"
)

const viewQueryCasesPath = "../../testdata/workspace/view_query_cases.json"

type viewQueryCase struct {
	Name    string `json:"name"`
	Columns []struct {
		ID      workspace.ColumnID   `json:"id"`
		Name    string               `json:"name"`
		Type    workspace.ColumnType `json:"type"`
		Options []struct {
			Label string `json:"label"`
			Color string `json:"color"`
		} `json:"options"`
	} `json:"columns"`
	Rows []struct {
		ID    workspace.RowID                        `json:"id"`
		Order string                                 `json:"order"`
		Cells map[workspace.ColumnID]json.RawMessage `json:"cells"`
	} `json:"rows"`
	View struct {
		Filters []struct {
			ColumnID workspace.ColumnID `json:"columnId"`
			Op       workspace.FilterOp `json:"op"`
			Value    string             `json:"value"`
		} `json:"filters"`
		Sorts []struct {
			ColumnID   workspace.ColumnID `json:"columnId"`
			Descending bool               `json:"descending"`
		} `json:"sorts"`
	} `json:"view"`
	ExpectedRowIDs []workspace.RowID `json:"expectedRowIds"`
}

func (c viewQueryCase) columns() []workspace.Column {
	cols := []workspace.Column{}
	for _, raw := range c.Columns {
		col := workspace.Column{ID: raw.ID, Name: raw.Name, Type: raw.Type}
		for _, o := range raw.Options {
			col.Options = append(col.Options, workspace.SelectOption{Label: o.Label, Color: o.Color})
		}
		cols = append(cols, col)
	}
	return cols
}

// rows は期待値ファイルの JSON の値を、そのままセルの値に詰めて行を作る。
func (c viewQueryCase) rows() []workspace.Row {
	rows := []workspace.Row{}
	for _, raw := range c.Rows {
		cells := map[workspace.ColumnID]workspace.Cell{}
		for id, v := range raw.Cells {
			cells[id] = workspace.Cell{Value: v}
		}
		rows = append(rows, workspace.Row{ID: raw.ID, Order: raw.Order, Cells: cells})
	}
	return rows
}

func (c viewQueryCase) view() workspace.View {
	v := workspace.View{}
	for _, f := range c.View.Filters {
		v.Filters = append(v.Filters, workspace.Filter{ColumnID: f.ColumnID, Op: f.Op, Value: f.Value})
	}
	for _, s := range c.View.Sorts {
		v.Sorts = append(v.Sorts, workspace.Sort{ColumnID: s.ColumnID, Descending: s.Descending})
	}
	return v
}

func rowIDs(rows []workspace.Row) []workspace.RowID {
	ids := []workspace.RowID{}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}

// 条件: 期待値ファイルの各ケース（6 種類の絞り込み、複数キーの並べ替え、空の値、削除済みの列、型変更で残った値）。
// 内容: ApplyView が返す行 ID の並び全体が expectedRowIds と一致する。
func TestApplyView_SharedCases_ReturnExpectedRowOrder(t *testing.T) {
	data, err := os.ReadFile(viewQueryCasesPath)
	if err != nil {
		t.Fatal(err)
	}
	var cases []viewQueryCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			cols, rows, view := tc.columns(), tc.rows(), tc.view()
			want := tc.ExpectedRowIDs

			got := rowIDs(workspace.ApplyView(view, cols, rows))

			if !reflect.DeepEqual(got, want) {
				t.Errorf("行 ID の並び = %v, want %v", got, want)
			}
		})
	}
}

func visibleColumnFixture() []workspace.Column {
	return []workspace.Column{
		{ID: "c1", Name: "名前", Type: workspace.ColumnText},
		{ID: "c2", Name: "担当", Type: workspace.ColumnPerson},
		{ID: "c3", Name: "期限", Type: workspace.ColumnDate},
	}
}

func columnIDs(cols []workspace.Column) []workspace.ColumnID {
	ids := []workspace.ColumnID{}
	for _, c := range cols {
		ids = append(ids, c.ID)
	}
	return ids
}

// 条件: View の VisibleColumnIDs が空。
// 内容: 表の列がすべて、表の順のまま返る。
func TestVisibleColumns_NoVisibleColumnIDs_ReturnsAllColumns(t *testing.T) {
	cols := visibleColumnFixture()
	view := workspace.View{}

	got := columnIDs(workspace.VisibleColumns(view, cols))

	want := []workspace.ColumnID{"c1", "c2", "c3"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("列 ID = %v, want %v", got, want)
	}
}

// 条件: VisibleColumnIDs が表の列を逆順に挙げ、表に無い列 ID（c9）も含む。
// 内容: 挙げられた列だけが、表の順で返る（VisibleColumnIDs の順ではなく、表に無い ID は無視）。
func TestVisibleColumns_ListedColumnsWithUnknownID_ReturnsListedInTableOrder(t *testing.T) {
	cols := visibleColumnFixture()
	view := workspace.View{VisibleColumnIDs: []workspace.ColumnID{"c3", "c9", "c1"}}

	got := columnIDs(workspace.VisibleColumns(view, cols))

	want := []workspace.ColumnID{"c1", "c3"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("列 ID = %v, want %v", got, want)
	}
}
