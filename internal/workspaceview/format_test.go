package workspaceview

import (
	"strings"
	"testing"
	"unicode/utf8"

	"discord-ai-assistant/internal/reply"
	"discord-ai-assistant/internal/workspace"
)

const testFooter = "編集する: https://example.com/pages/p1"

// 条件: 3000 字の日本語 body（上限 2000 字を超える）。
// 期待: 結果が 2000 rune 以内で、footer で終わり、壊れた UTF-8 を含まない。
func TestFitMessage_JapaneseOverLimit_CutsByRuneWithinLimit(t *testing.T) {
	body := strings.Repeat("あ", 3000)

	got := FitMessage(body, testFooter)

	if n := utf8.RuneCountInString(got); n > reply.DiscordContentLimit {
		t.Errorf("rune 数 = %d, 上限 %d 以内であるべき", n, reply.DiscordContentLimit)
	}
	if !strings.HasSuffix(got, "\n\n"+testFooter) {
		t.Errorf("footer で終わるべき: 末尾 = %q", got[len(got)-80:])
	}
	if !utf8.ValidString(got) {
		t.Error("壊れた UTF-8 を含む")
	}
}

// 条件: コードフェンスを開いたまま上限を超える body。
// 期待: 切った後にフェンスを閉じてから続きの案内と footer が付き、上限に収まる。
func TestFitMessage_CutInsideCodeFence_ClosesFence(t *testing.T) {
	body := "```go\n" + strings.Repeat("x", 3000) + "\n```"
	cut := reply.DiscordContentLimit - len([]rune("\n```"+truncationNotice+"\n\n"+testFooter)) - len([]rune("```go\n"))

	got := FitMessage(body, testFooter)

	want := "```go\n" + strings.Repeat("x", cut) + "\n```" + truncationNotice + "\n\n" + testFooter
	if got != want {
		t.Errorf("FitMessage 不一致\n got(末尾)=%q\nwant(末尾)=%q", tail(got), tail(want))
	}
}

// 条件: 上限に収まる body。
// 期待: 切らずに body + 空行 + footer をそのまま返す。
func TestFitMessage_WithinLimit_ReturnsBodyAndFooter(t *testing.T) {
	body := "短い本文"

	got := FitMessage(body, testFooter)

	want := "短い本文\n\n" + testFooter
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// 条件: 列 name(text)・status(select, 選択肢 1 つ)。1 行目は name のみ値あり、
// 2 行目は削除済みの列 gone のセルと、select 列に残った数値 123（型変更の残りで文字列にできない値）を持つ。
// 期待: 列にない ID のセルは出さず、正規化できない値と未入力は「（空）」。行の間は空行 1 つ。
func TestFormatRows_DeletedColumnAndLeftoverValue_ShowsEmpty(t *testing.T) {
	cols := []workspace.Column{
		{ID: "name", Name: "名前", Type: workspace.ColumnText},
		{ID: "status", Name: "状態", Type: workspace.ColumnSelect, Options: []workspace.SelectOption{{Label: "未着手"}}},
	}
	rows := []workspace.Row{
		{ID: "r1", Cells: map[workspace.ColumnID]workspace.Cell{
			"name": {Value: workspace.CellValue(`"牛乳"`)},
		}},
		{ID: "r2", Cells: map[workspace.ColumnID]workspace.Cell{
			"name":   {Value: workspace.CellValue(`"卵"`)},
			"status": {Value: workspace.CellValue(`123`)},
			"gone":   {Value: workspace.CellValue(`"消えた列の値"`)},
		}},
	}

	got := FormatRows(cols, rows, 10)

	want := "- 名前: 牛乳\n- 状態: （空）\n\n- 名前: 卵\n- 状態: （空）"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func tail(s string) string {
	r := []rune(s)
	if len(r) > 60 {
		r = r[len(r)-60:]
	}
	return string(r)
}

// 条件: サロゲートペアになる絵文字（UTF-16 で 2 単位）だけの 1500 個（rune 数では上限内、UTF-16 では 3000 単位）の本文。
// 期待: 結果の UTF-16 長が Discord の上限以内になり、末尾に footer が残る。
func TestFitMessage_SurrogatePairBody_FitsUTF16Limit(t *testing.T) {
	body := strings.Repeat("😀", 1500)

	got := FitMessage(body, testFooter)

	if n := reply.UTF16Length(got); n > reply.DiscordContentLimit || !strings.HasSuffix(got, testFooter) {
		t.Errorf("UTF-16 長 = %d（上限 %d）、末尾 = %q", n, reply.DiscordContentLimit, tail(got))
	}
}

// 条件: 表示する列が 0 個（ビューの表示列が表の列と 1 つも一致しない場合に VisibleColumns が返す空）で、行は 2 行ある。
// 期待: 改行だけの文字列ではなく、空文字列を返す。
func TestFormatRows_NoColumns_ReturnsEmpty(t *testing.T) {
	rows := []workspace.Row{{ID: "r1"}, {ID: "r2"}}

	got := FormatRows(nil, rows, 10)

	if got != "" {
		t.Errorf("got %q, want 空文字列", got)
	}
}
