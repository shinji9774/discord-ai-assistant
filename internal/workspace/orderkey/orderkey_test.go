package orderkey_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"discord-ai-assistant/internal/workspace/orderkey"
)

const afterCasesPath = "testdata/after_cases.json"

type afterCase struct {
	Last     string `json:"last"`
	Expected string `json:"expected"`
}

func loadAfterCases(t *testing.T) []afterCase {
	t.Helper()
	data, err := os.ReadFile(afterCasesPath)
	if err != nil {
		t.Fatalf("共通ケースを読めない: %v", err)
	}
	var cases []afterCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("共通ケースを解釈できない: %v", err)
	}
	return cases
}

// 各ケースの After の結果を、Expected に入れて返す。エラーは "error: ..." として入れる。
func applyAfter(cases []afterCase) []afterCase {
	results := make([]afterCase, len(cases))
	for i, c := range cases {
		got, err := orderkey.After(c.Last)
		if err != nil {
			got = "error: " + err.Error()
		}
		results[i] = afterCase{Last: c.Last, Expected: got}
	}
	return results
}

func describeMismatches(want, got []afterCase) string {
	var lines []string
	for i := range want {
		if want[i] != got[i] {
			lines = append(lines, fmt.Sprintf("After(%q): want %q, got %q", want[i].Last, want[i].Expected, got[i].Expected))
		}
	}
	return strings.Join(lines, "\n")
}

// 条件: npm の fractional-indexing(3.x) が作った共通ケース（200 回の連続、中間のキー、桁の境目）。
// 内容: 全ケースの After の結果を、ライブラリの期待値の一覧とまとめて比べる。一致すれば合格。
func TestAfter_SharedCases_MatchFractionalIndexing(t *testing.T) {
	want := loadAfterCases(t)

	got := applyAfter(want)

	if !reflect.DeepEqual(want, got) {
		t.Errorf("ライブラリと一致しないケースがある:\n%s", describeMismatches(want, got))
	}
}

// 条件: ライブラリの validateOrderKey がエラーにする不正なキーを渡す。
// 内容: どのキーでも ErrInvalidKey のエラーになる。
func TestAfter_InvalidKey_ReturnsError(t *testing.T) {
	tests := []struct {
		name string
		last string
	}{
		{"先頭が整数部の桁数を表さない文字", "0"},
		{"整数部より短い", "b0"},
		{"末尾が0の小数部", "a10"},
		{"最小の整数", "A" + strings.Repeat("0", 26)},
		// Go 側の追加規則。ライブラリは例外にしないが、base62 以外の文字を含むキーは不正とする。
		{"base62以外の文字を含む", "a-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := orderkey.After(tt.last)

			if !errors.Is(err, orderkey.ErrInvalidKey) {
				t.Errorf("After(%q) = %q, %v; ErrInvalidKey になるべき", tt.last, got, err)
			}
		})
	}
}

func TestValid_EachKey_ReturnsWhetherItIsUsable(t *testing.T) {
	// 条件: 有効なキー、小数部つきのキー、空文字、base62 以外の文字、整数部が足りないキー、末尾が 0 の小数部。
	// 内容: After が受け付けるキーだけが true になる。空文字は false（After の「最初のキー」は別の意味）。
	cases := []struct {
		name string
		key  string
		want bool
	}{
		{"最初のキー", "a0", true},
		{"小数部つき", "a0V", true},
		{"空文字", "", false},
		{"base62 以外の文字", "~", false},
		{"整数部が足りない", "a", false},
		{"小数部の末尾が 0", "a00", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := orderkey.Valid(tc.key)

			if got != tc.want {
				t.Fatalf("Valid(%q) = %v, want %v", tc.key, got, tc.want)
			}
		})
	}
}
