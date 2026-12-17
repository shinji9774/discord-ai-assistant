package workspaceview

import (
	"fmt"
	"strings"

	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/workspace"
)

const (
	// maxCandidates は、複数のページやビューが一致したときに一覧へ載せる件数の上限。
	maxCandidates = 10

	reasonOtherGuild = "other_guild"

	otherGuildMessage = "このコマンドはワークスペースのサーバでだけ使えます"
	candidateHeader   = "一致する%sが %d 件あります"
	candidateLimitFmt = "（%d 件まで表示します）"
	candidateLine     = "- [%s](%s)"
	linkFormat        = "[%s](%s)"
	trailingNewlines  = "\n"
)

// Deps は /page と /table が使うワークスペースと、Web へのリンクの組み立てに必要な設定。
type Deps struct {
	Service     *workspace.Service
	WebBaseURL  string
	GuildID     string
	StaffRoleID string
	TableRows   int // /table が表示する行数の上限
}

func (d Deps) isOtherGuild(inv command.Invocation) bool {
	return inv.GuildID != d.GuildID
}

// link は実行者の権限に合わせた表示名で、url へのリンクを作る。
func (d Deps) link(inv command.Invocation, url string) string {
	label := LinkLabel(guildmember.IsStaff(inv.MemberRoleIDs, d.StaffRoleID))
	return fmt.Sprintf(linkFormat, label, url)
}

func otherGuildResult(reason string) command.Result {
	return command.Guided(otherGuildMessage, reason)
}

func markdownResult(text string) command.Result {
	return command.Result{Text: text, Format: command.TextFormatMarkdown}
}

// candidateList は、件数の案内と、先頭 maxCandidates 件分のリンクの行を、1 件 1 行で並べる。
// noun は「ページ」「ビュー」。lines は一致した全件分のリンクの行。
func candidateList(noun string, lines []string) string {
	header := fmt.Sprintf(candidateHeader, noun, len(lines))
	if len(lines) > maxCandidates {
		header += fmt.Sprintf(candidateLimitFmt, maxCandidates)
		lines = lines[:maxCandidates]
	}
	return fitWithoutFooter(strings.Join(append([]string{header}, lines...), "\n"))
}

// fitWithoutFooter は footer の無いメッセージを上限に収める。末尾に footer の区切りの空行を残さない。
func fitWithoutFooter(body string) string {
	return strings.TrimRight(FitMessage(body, ""), trailingNewlines)
}

// trimBlock は Markdown の末尾の改行を落とす。footer との間の空行を 1 つにそろえるため。
func trimBlock(s string) string {
	return strings.TrimRight(s, trailingNewlines)
}
