package workspace_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"discord-ai-assistant/internal/workspace"
)

const cellValueCasesPath = "../../testdata/workspace/cell_value_cases.json"

type cellValueCase struct {
	Name   string `json:"name"`
	Column struct {
		Type    workspace.ColumnType `json:"type"`
		Options []struct {
			Label string `json:"label"`
			Color string `json:"color"`
		} `json:"options"`
	} `json:"column"`
	Input        json.RawMessage `json:"input"`
	Expected     any             `json:"expected"`
	AddedOptions []string        `json:"addedOptions"`
	Invalid      bool            `json:"invalid"`
}

// normalizeOutcome は比較用に、正規化結果・追加された選択肢のラベル・不正かどうかをまとめた形。
type normalizeOutcome struct {
	Normalized   any
	AddedOptions []string
	Invalid      bool
}

func (c cellValueCase) column() workspace.Column {
	col := workspace.Column{ID: "c1", Name: "列", Type: c.Column.Type}
	for _, o := range c.Column.Options {
		col.Options = append(col.Options, workspace.SelectOption{Label: o.Label, Color: o.Color})
	}
	return col
}

func (c cellValueCase) expectedOutcome() normalizeOutcome {
	return normalizeOutcome{Normalized: c.Expected, AddedOptions: labelsOrEmpty(c.AddedOptions), Invalid: c.Invalid}
}

func labelsOrEmpty(labels []string) []string {
	if labels == nil {
		return []string{}
	}
	return labels
}

func actualOutcome(t *testing.T, col workspace.Column, input workspace.CellValue) normalizeOutcome {
	t.Helper()
	normalized, added, err := workspace.NormalizeValue(col, input)
	labels := []string{}
	for _, o := range added {
		labels = append(labels, o.Label)
	}
	if err != nil {
		return normalizeOutcome{AddedOptions: labels, Invalid: true}
	}
	var decoded any
	if err := json.Unmarshal(normalized, &decoded); err != nil {
		t.Fatalf("正規化結果が JSON ではない: %v", err)
	}
	return normalizeOutcome{Normalized: decoded, AddedOptions: labels}
}

// 共通の期待値ファイルの各ケースを NormalizeValue に通し、
// 正規化結果・追加された選択肢・不正かどうかが期待値と一致することを確かめる。
func TestNormalizeValue_SharedCases_MatchExpected(t *testing.T) {
	data, err := os.ReadFile(cellValueCasesPath)
	if err != nil {
		t.Fatal(err)
	}
	var cases []cellValueCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			want := tc.expectedOutcome()

			got := actualOutcome(t, tc.column(), tc.Input)

			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

// date 列に日付として読めない値（型変更の残りなど）が入っているとき、AsText は ("", false) を返す。
func TestAsText_ValueLeftFromOtherType_TreatedAsEmpty(t *testing.T) {
	col := workspace.Column{ID: "c1", Name: "期限", Type: workspace.ColumnDate}
	value := workspace.CellValue(`"来週"`)

	text, ok := workspace.AsText(col, value)

	if got, want := (struct {
		Text string
		OK   bool
	}{text, ok}), (struct {
		Text string
		OK   bool
	}{"", false}); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// 既存の選択肢が色の数ちょうどあるとき、新しいラベルの色は OptionColors の先頭に巻き戻る。
func TestNormalizeValue_SelectOptionsAsManyAsColors_NewOptionColorWrapsToFirst(t *testing.T) {
	col := workspace.Column{ID: "c1", Name: "状態", Type: workspace.ColumnSelect}
	for _, color := range workspace.OptionColors {
		col.Options = append(col.Options, workspace.SelectOption{Label: "既存-" + color, Color: color})
	}
	want := []workspace.SelectOption{{Label: "新規", Color: workspace.OptionColors[0]}}

	_, got, _ := workspace.NormalizeValue(col, workspace.CellValue(`"新規"`))

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
