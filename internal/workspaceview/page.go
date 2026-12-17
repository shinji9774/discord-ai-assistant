package workspaceview

import (
	"context"
	"errors"
	"fmt"

	"github.com/disgoorg/disgo/discord"

	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/blocknote"
)

const (
	pageCommandName = "page"
	optionTitle     = "title"

	reasonPageNotFound = "page_not_found"

	pageNotFoundMessage = "一致するページがありません"
	pageNoun            = "ページ"
	pageTitleFormat     = "**%s**"
)

// PageCommand は /page。ワークスペースのページを Discord に表示する。
type PageCommand struct{ d Deps }

var _ command.PrivateReply = (*PageCommand)(nil)

func NewPageCommand(d Deps) *PageCommand { return &PageCommand{d: d} }

func (c *PageCommand) RepliesPrivately() {}

func (c *PageCommand) Definition() discord.SlashCommandCreate {
	return discord.SlashCommandCreate{
		Name:        pageCommandName,
		Description: "ワークスペースのページを表示します",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{
				Name:        optionTitle,
				Description: "ページのタイトル（一部でもよい）",
				Required:    true,
			},
		},
		Contexts: []discord.InteractionContextType{discord.InteractionContextTypeGuild},
	}
}

func (c *PageCommand) Execute(ctx context.Context, inv command.Invocation) (command.Result, error) {
	if c.d.isOtherGuild(inv) {
		return otherGuildResult(reasonOtherGuild), nil
	}
	title := inv.Options[optionTitle]
	pages, err := c.d.Service.FindPages(ctx, title)
	if err != nil {
		return command.Result{}, err
	}
	if len(pages) == 0 {
		return command.Guided(pageNotFoundMessage, reasonPageNotFound), nil
	}
	chosen, ok := choosePage(pages, title)
	if !ok {
		return markdownResult(c.candidates(pages)), nil
	}
	return c.show(ctx, inv, chosen.ID)
}

// choosePage は、タイトルが完全一致するページがちょうど 1 件ならそれを、完全一致が無ければ 1 件だけの一致を返す。
// 完全一致が 2 件以上なら選べない。
func choosePage(pages []workspace.PageSummary, title string) (workspace.PageSummary, bool) {
	var exact []workspace.PageSummary
	for _, p := range pages {
		if workspace.MatchesExactly(p.Title, title) {
			exact = append(exact, p)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], true
	case len(exact) == 0 && len(pages) == 1:
		return pages[0], true
	}
	return workspace.PageSummary{}, false
}

func (c *PageCommand) candidates(pages []workspace.PageSummary) string {
	lines := make([]string, 0, len(pages))
	for _, p := range pages {
		lines = append(lines, fmt.Sprintf(candidateLine, p.Title, PageURL(c.d.WebBaseURL, p.ID)))
	}
	return candidateList(pageNoun, lines)
}

func (c *PageCommand) show(ctx context.Context, inv command.Invocation, id workspace.PageID) (command.Result, error) {
	page, err := c.d.Service.GetPage(ctx, id)
	if errors.Is(err, workspace.ErrNotFound) || (err == nil && page.Trash != nil) {
		return command.Guided(pageNotFoundMessage, reasonPageNotFound), nil
	}
	if err != nil {
		return command.Result{}, err
	}
	names := &embeddedTableNames{ctx: ctx, service: c.d.Service}
	markdown, err := blocknote.ToMarkdown(page.Content, names.name)
	if err != nil {
		return command.Result{}, fmt.Errorf("ページの本文を Markdown にできません: %w", err)
	}
	if names.err != nil {
		return command.Result{}, fmt.Errorf("埋め込まれた表を読めません: %w", names.err)
	}
	body := fmt.Sprintf(pageTitleFormat, page.Title)
	if text := trimBlock(markdown); text != "" {
		body += bodyFooterGap + text
	}
	footer := c.d.link(inv, PageURL(c.d.WebBaseURL, id))
	return markdownResult(FitMessage(body, footer)), nil
}

// embeddedTableNames は埋め込まれた表の名前を引く。ToMarkdown のコールバックは error を返せないため、
// 表が無い以外の最初のエラーを err に残す。
type embeddedTableNames struct {
	ctx     context.Context
	service *workspace.Service
	err     error
}

// name は表の名前を返す。引けない、またはゴミ箱の表なら空文字列を返し、ToMarkdown は表の名前なしの表記にする。
func (n *embeddedTableNames) name(tableID string) string {
	snapshot, err := n.service.GetTable(n.ctx, workspace.TableID(tableID))
	if errors.Is(err, workspace.ErrNotFound) {
		return ""
	}
	if err != nil {
		if n.err == nil {
			n.err = err
		}
		return ""
	}
	if snapshot.Table.Trash != nil {
		return ""
	}
	return snapshot.Table.Name
}
