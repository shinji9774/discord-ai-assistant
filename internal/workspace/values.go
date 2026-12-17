package workspace

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	thousandsGroupSize = 3
	thousandsSeparator = ","
	dateLayoutISO      = "2006-01-02"
	dateLayoutSlash    = "2006/1/2"
	jsonNull           = "null"
	textListSep        = ", "
)

var linkSchemes = []string{"http://", "https://"}

// OptionColors は選択肢の色。新しい選択肢は、既存の数を色の数で割った余りの位置の色になる。
var OptionColors = []string{"gray", "brown", "orange", "yellow", "green", "blue", "purple", "pink", "red"}

var nullValue = CellValue(jsonNull)

// NormalizeValue は列の型に合わせて値を検証し、正規化した JSON を返す。
// select / multiSelect で選択肢にないラベルは newOptions として返す。err は *InvalidValueError。
func NormalizeValue(col Column, input CellValue) (normalized CellValue, newOptions []SelectOption, err error) {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || string(trimmed) == jsonNull {
		return nullValue, nil, nil
	}
	switch col.Type {
	case ColumnText:
		return normalizeText(trimmed)
	case ColumnSelect:
		return normalizeSelect(col, trimmed)
	case ColumnMultiSelect:
		return normalizeMultiSelect(col, trimmed)
	case ColumnDate:
		return normalizeDate(trimmed)
	case ColumnPerson:
		return normalizePerson(trimmed)
	case ColumnLink:
		return normalizeLink(trimmed)
	}
	return nil, nil, invalid("この列の型には対応していません")
}

// AsText は表示・検索・並べ替え用の文字列を返す。正規化できない値（型変更の残り）は ("", false)。
func AsText(col Column, v CellValue) (string, bool) {
	normalized, _, err := NormalizeValue(col, v)
	if err != nil {
		return "", false
	}
	if string(normalized) == jsonNull {
		return "", true
	}
	switch col.Type {
	case ColumnMultiSelect:
		var labels []string
		_ = json.Unmarshal(normalized, &labels)
		return strings.Join(labels, textListSep), true
	case ColumnPerson:
		var people []Person
		_ = json.Unmarshal(normalized, &people)
		names := make([]string, 0, len(people))
		for _, p := range people {
			names = append(names, p.Name)
		}
		return strings.Join(names, textListSep), true
	}
	var s string
	_ = json.Unmarshal(normalized, &s)
	return s, true
}

// withThousandsSeparator は 10000 を "10,000" のように 3 桁ごとに区切って返す。
func withThousandsSeparator(n int) string {
	digits := strconv.Itoa(n)
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%thousandsGroupSize == 0 {
			b.WriteString(thousandsSeparator)
		}
		b.WriteRune(d)
	}
	return b.String()
}

func invalid(reason string) *InvalidValueError { return &InvalidValueError{Reason: reason} }

func marshalValue(v any) (CellValue, []SelectOption, error) {
	b, err := json.Marshal(v)
	return b, nil, err
}

func decodeString(raw []byte) (string, *InvalidValueError) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", invalid("文字列で入力してください")
	}
	return s, nil
}

func normalizeText(raw []byte) (CellValue, []SelectOption, error) {
	s, bad := decodeString(raw)
	if bad != nil {
		return nil, nil, bad
	}
	if s == "" {
		return nullValue, nil, nil
	}
	if utf8.RuneCountInString(s) > MaxTextLength {
		return nil, nil, invalid(fmt.Sprintf("テキストは %s 文字までです", withThousandsSeparator(MaxTextLength)))
	}
	return marshalValue(s)
}

func normalizeSelect(col Column, raw []byte) (CellValue, []SelectOption, error) {
	label, bad := decodeString(raw)
	if bad != nil {
		return nil, nil, bad
	}
	if label == "" {
		return nullValue, nil, nil
	}
	added := missingOptions(col, []string{label})
	b, err := json.Marshal(label)
	return b, added, err
}

func normalizeMultiSelect(col Column, raw []byte) (CellValue, []SelectOption, error) {
	var labels []string
	if err := json.Unmarshal(raw, &labels); err != nil {
		return nil, nil, invalid("ラベルの配列で入力してください")
	}
	unique := uniqueNonEmpty(labels)
	if len(unique) == 0 {
		return nullValue, nil, nil
	}
	added := missingOptions(col, unique)
	b, err := json.Marshal(unique)
	return b, added, err
}

func uniqueNonEmpty(labels []string) []string {
	seen := map[string]bool{}
	var unique []string
	for _, l := range labels {
		if l == "" || seen[l] {
			continue
		}
		seen[l] = true
		unique = append(unique, l)
	}
	return unique
}

// missingOptions は列にないラベルを、順に色を割り当てた選択肢にして返す。
func missingOptions(col Column, labels []string) []SelectOption {
	known := map[string]bool{}
	for _, o := range col.Options {
		known[o.Label] = true
	}
	var added []SelectOption
	for _, l := range labels {
		if known[l] {
			continue
		}
		color := OptionColors[(len(col.Options)+len(added))%len(OptionColors)]
		added = append(added, SelectOption{Label: l, Color: color})
	}
	return added
}

func normalizeDate(raw []byte) (CellValue, []SelectOption, error) {
	s, bad := decodeString(raw)
	if bad != nil {
		return nil, nil, bad
	}
	if s == "" {
		return nullValue, nil, nil
	}
	for _, layout := range []string{dateLayoutISO, dateLayoutSlash} {
		if t, err := time.Parse(layout, s); err == nil {
			return marshalValue(t.Format(dateLayoutISO))
		}
	}
	return nil, nil, invalid("日付は YYYY-MM-DD か YYYY/M/D の形式で入力してください")
}

func normalizePerson(raw []byte) (CellValue, []SelectOption, error) {
	var people []Person
	if err := json.Unmarshal(raw, &people); err != nil {
		return nil, nil, invalid("参加者の配列で入力してください")
	}
	if len(people) == 0 {
		return nullValue, nil, nil
	}
	for _, p := range people {
		if p.ID == "" {
			return nil, nil, invalid("参加者の ID が必要です")
		}
	}
	return marshalValue(people)
}

func normalizeLink(raw []byte) (CellValue, []SelectOption, error) {
	s, bad := decodeString(raw)
	if bad != nil {
		return nil, nil, bad
	}
	if s == "" {
		return nullValue, nil, nil
	}
	for _, scheme := range linkSchemes {
		if strings.HasPrefix(s, scheme) {
			return marshalValue(s)
		}
	}
	return nil, nil, invalid("リンクは http:// か https:// で始まる URL にしてください")
}
