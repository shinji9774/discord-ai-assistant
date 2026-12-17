// Package workspaceview は、Web ワークスペースの内容を Discord のメッセージへ整形する。
package workspaceview

import (
	"strings"

	"discord-ai-assistant/internal/reply"
	"discord-ai-assistant/internal/workspace"
)

const (
	truncationNotice = "\n…（続きは Web で読めます）"
	bodyFooterGap    = "\n\n"
	codeFence        = "```"
	fenceClose       = "\n" + codeFence
	emptyCellText    = "（空）"
	staffLinkLabel   = "編集する"
	viewerLinkLabel  = "Web で開く"
	rowSeparator     = "\n\n"
)

// Link は Discord のメッセージに添えるリンク。
type Link struct{ Label, URL string }

// PageURL はページの Web URL を返す。
func PageURL(base string, id workspace.PageID) string {
	return base + "/pages/" + string(id)
}

// TableURL は表の Web URL を返す。
func TableURL(base string, id workspace.TableID) string {
	return base + "/tables/" + string(id)
}

// LinkLabel は閲覧者の権限に応じたリンクの表示名を返す。
func LinkLabel(isStaff bool) string {
	if isStaff {
		return staffLinkLabel
	}
	return viewerLinkLabel
}

// FitMessage は footer を必ず残して、全体を reply.DiscordContentLimit（UTF-16 のコード単位数）以内に収める。
// 収まらない body は rune 境界で切り、続きの案内を付ける。切った位置でコードフェンスが開いたままなら閉じる。
func FitMessage(body string, footer string) string {
	suffix := bodyFooterGap + footer
	if reply.UTF16Length(body)+reply.UTF16Length(suffix) <= reply.DiscordContentLimit {
		return body + suffix
	}
	budget := reply.DiscordContentLimit - reply.UTF16Length(truncationNotice) - reply.UTF16Length(suffix)
	cut := cutUTF16(body, budget)
	if hasOpenFence(cut) {
		cut = cutUTF16(body, budget-reply.UTF16Length(fenceClose))
		if hasOpenFence(cut) {
			cut += fenceClose
		}
	}
	return cut + truncationNotice + suffix
}

// FormatRows は先頭の limit 行を、行ごとの「- 列名: 値」の箇条書きにする。行か列が無ければ空文字列を返す。
func FormatRows(cols []workspace.Column, rows []workspace.Row, limit int) string {
	if len(cols) == 0 {
		return ""
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	blocks := make([]string, 0, len(rows))
	for _, row := range rows {
		blocks = append(blocks, formatRow(cols, row))
	}
	return strings.Join(blocks, rowSeparator)
}

func formatRow(cols []workspace.Column, row workspace.Row) string {
	lines := make([]string, 0, len(cols))
	for _, col := range cols {
		lines = append(lines, "- "+col.Name+": "+cellText(col, row.Cells[col.ID]))
	}
	return strings.Join(lines, "\n")
}

func cellText(col workspace.Column, cell workspace.Cell) string {
	text, ok := workspace.AsText(col, cell.Value)
	if !ok || text == "" {
		return emptyCellText
	}
	return text
}

// cutUTF16 は s を、UTF-16 のコード単位数が n 以下になる最長の rune 境界で切る。
func cutUTF16(s string, n int) string {
	units := 0
	for i, r := range s {
		units += reply.UTF16Length(string(r))
		if units > n {
			return s[:i]
		}
	}
	return s
}

// hasOpenFence は行頭のコードフェンスが奇数個（開いたまま）かを返す。
func hasOpenFence(s string) bool {
	count := 0
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, codeFence) {
			count++
		}
	}
	return count%2 == 1
}
