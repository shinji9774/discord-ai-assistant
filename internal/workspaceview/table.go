package workspaceview

import (
	"context"
	"errors"
	"fmt"

	"github.com/disgoorg/disgo/discord"

	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/workspace"
)

const (
	tableCommandName = "table"
	optionView       = "view"

	reasonViewNotFound = "view_not_found"

	viewNotFoundMessage = "一致するビューがありません"
	viewNoun            = "ビュー"
	viewNameFormat      = "%s / %s"
	viewTitleFormat     = "**%s**"
	rowsShownFormat     = "全 %d 行のうち先頭 %d 行を表示しています"
)

// TableCommand は /table。ワークスペースの表のビューを Discord に表示する。
type TableCommand struct{ d Deps }

var _ command.PrivateReply = (*TableCommand)(nil)

func NewTableCommand(d Deps) *TableCommand { return &TableCommand{d: d} }

func (c *TableCommand) RepliesPrivately() {}

func (c *TableCommand) Definition() discord.SlashCommandCreate {
	return discord.SlashCommandCreate{
		Name:        tableCommandName,
		Description: "ワークスペースの表のビューを表示します",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{
				Name:        optionView,
				Description: "ビューの名前か、表の名前の一部",
				Required:    true,
			},
		},
		Contexts: []discord.InteractionContextType{discord.InteractionContextTypeGuild},
	}
}

func (c *TableCommand) Execute(ctx context.Context, inv command.Invocation) (command.Result, error) {
	if c.d.isOtherGuild(inv) {
		return otherGuildResult(reasonOtherGuild), nil
	}
	name := inv.Options[optionView]
	refs, err := c.d.Service.FindViews(ctx, name)
	if err != nil {
		return command.Result{}, err
	}
	if len(refs) == 0 {
		return command.Guided(viewNotFoundMessage, reasonViewNotFound), nil
	}
	chosen, ok := chooseView(refs, name)
	if !ok {
		return markdownResult(c.candidates(refs)), nil
	}
	return c.show(ctx, inv, chosen)
}

// chooseView は、ビューの名前が完全一致するものがちょうど 1 件ならそれを、完全一致が無ければ 1 件だけの一致を返す。
// 完全一致が 2 件以上なら選べない。
func chooseView(refs []workspace.ViewRef, name string) (workspace.ViewRef, bool) {
	var exact []workspace.ViewRef
	for _, r := range refs {
		if workspace.MatchesExactly(r.ViewName, name) {
			exact = append(exact, r)
		}
	}
	switch {
	case len(exact) == 1:
		return exact[0], true
	case len(exact) == 0 && len(refs) == 1:
		return refs[0], true
	}
	return workspace.ViewRef{}, false
}

func (c *TableCommand) candidates(refs []workspace.ViewRef) string {
	lines := make([]string, 0, len(refs))
	for _, r := range refs {
		label := fmt.Sprintf(viewNameFormat, r.TableName, r.ViewName)
		lines = append(lines, fmt.Sprintf(candidateLine, label, TableURL(c.d.WebBaseURL, r.TableID)))
	}
	return candidateList(viewNoun, lines)
}

func (c *TableCommand) show(ctx context.Context, inv command.Invocation, ref workspace.ViewRef) (command.Result, error) {
	snapshot, err := c.d.Service.GetTable(ctx, ref.TableID)
	if errors.Is(err, workspace.ErrNotFound) || (err == nil && snapshot.Table.Trash != nil) {
		return command.Guided(viewNotFoundMessage, reasonViewNotFound), nil
	}
	if err != nil {
		return command.Result{}, err
	}
	view, ok := findView(snapshot.Views, ref.ViewID)
	if !ok {
		return command.Guided(viewNotFoundMessage, reasonViewNotFound), nil
	}
	cols := snapshot.Table.Columns
	rows := workspace.ApplyView(view, cols, snapshot.Rows)
	body := fmt.Sprintf(viewTitleFormat, fmt.Sprintf(viewNameFormat, ref.TableName, ref.ViewName))
	if text := FormatRows(workspace.VisibleColumns(view, cols), rows, c.d.TableRows); text != "" {
		body += bodyFooterGap + text
	}
	if len(rows) > c.d.TableRows {
		body += bodyFooterGap + fmt.Sprintf(rowsShownFormat, len(rows), c.d.TableRows)
	}
	footer := c.d.link(inv, TableURL(c.d.WebBaseURL, ref.TableID))
	return markdownResult(FitMessage(body, footer)), nil
}

func findView(views []workspace.View, id workspace.ViewID) (workspace.View, bool) {
	for _, v := range views {
		if v.ID == id {
			return v, true
		}
	}
	return workspace.View{}, false
}
