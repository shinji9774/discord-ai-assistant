package workspaceai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"

	"discord-ai-assistant/internal/command"
	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/llm"
	"discord-ai-assistant/internal/reply"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/blocknote"
	"discord-ai-assistant/internal/workspaceview"
)

const (
	commandName   = "workspace"
	optionRequest = "request"

	actionRun    = "run"
	actionCancel = "cancel"

	customIDSeparator = ":"
	customIDParts     = 3 // コマンド名、操作、確認待ちの ID
	buttonCustomIDFmt = "%s" + customIDSeparator + "%s" + customIDSeparator + "%s"

	runButtonLabel    = "実行"
	cancelButtonLabel = "やめる"
)

const (
	cancelledText       = "取りやめました"
	proposalGoneText    = "確認の期限が切れたか、すでに処理しました"
	ownerOnlyText       = "依頼した本人だけが実行できます"
	conflictText        = "対象の行が変更されたため実行しませんでした"
	targetGoneText      = "対象が見つからないため実行しませんでした"
	sourcesHeader       = "根拠:"
	sourceLineFormat    = "- %s「%s」 %s"
	linkFormat          = "[%s](%s)"
	sectionSeparator    = "\n\n"
	bodyReserveUnits    = 100 // footer を切るとき、本文と FitMessage の区切り・省略の案内のために残す UTF-16 のコード単位数
	pageSourceLabel     = "ページ"
	tableSourceLabel    = "表"
	errorUnknownCustom  = "unknown component custom_id: %q"
	errorUnknownAction  = "unknown component action: %q"
	errorFormat         = "%s: %w"
	errorGenerate       = "generate workspace answer"
	errorSaveProposal   = "save proposal"
	errorTakeProposal   = "take proposal"
	errorLoadTable      = "load table"
	errorLoadMember     = "load member"
	errorApplyProposal  = "apply proposal"
	errorConvertContent = "convert markdown"
)

// Deps は Command の依存。
type Deps struct {
	Service   *workspace.Service
	Members   guildmember.Directory
	Pending   PendingStore
	Generator llm.ToolGenerator
	Logger    *slog.Logger
	Clock     func() time.Time

	WebBaseURL, StaffRoleID       string
	MaxOutputTokens, MaxToolTurns int
	SystemPrompt                  string
}

// Command は /workspace。AI がワークスペースを読んで答え、変更はボタンで確認してから実行する。
type Command struct {
	d Deps
}

var (
	_ command.Command          = (*Command)(nil)
	_ command.PrivateReply     = (*Command)(nil)
	_ command.ComponentHandler = (*Command)(nil)
)

func NewCommand(d Deps) *Command { return &Command{d: d} }

// RepliesPrivately は、返信を実行した人だけに見せることを表す。
func (c *Command) RepliesPrivately() {}

func (c *Command) Definition() discord.SlashCommandCreate {
	return discord.SlashCommandCreate{
		Name:        commandName,
		Description: "ワークスペースについて AI に質問・依頼します",
		Options: []discord.ApplicationCommandOption{
			discord.ApplicationCommandOptionString{
				Name:        optionRequest,
				Description: "質問や依頼の内容",
				Required:    true,
			},
		},
		Contexts: []discord.InteractionContextType{discord.InteractionContextTypeGuild},
	}
}

func (c *Command) Execute(ctx context.Context, inv command.Invocation) (command.Result, error) {
	s := &session{userID: inv.UserID, isStaff: c.isStaff(inv)}
	tools, run := newTools(c.d.Service, c.d.Members, s, c.d.Clock, c.d.Logger)
	req := llm.ToolRequest{
		Request: llm.Request{
			System:          c.d.SystemPrompt,
			UserText:        inv.Options[optionRequest],
			MaxOutputTokens: int32(c.d.MaxOutputTokens),
		},
		Tools:    tools,
		Run:      run,
		MaxTurns: c.d.MaxToolTurns,
	}
	result, err := c.d.Generator.GenerateWithTools(ctx, req)
	if err != nil {
		return command.Result{}, fmt.Errorf(errorFormat, errorGenerate, err)
	}
	body := answerBody(result, s)
	footer := c.sourcesSection(s)
	if s.denied || s.proposal == nil {
		return markdown(fit(body, footer)), nil
	}
	if err := c.d.Pending.Save(ctx, *s.proposal); err != nil {
		return command.Result{}, fmt.Errorf(errorFormat, errorSaveProposal, err)
	}
	out := markdown(fit(body, joinSections(s.confirmation, footer)))
	out.Buttons = confirmButtons(s.proposal.ID)
	return out, nil
}

func (c *Command) isStaff(inv command.Invocation) bool {
	return guildmember.IsStaff(inv.MemberRoleIDs, c.d.StaffRoleID)
}

// answerBody は AI の文。スタッフでない人の変更の依頼は、AI の文を捨てて断る。
func answerBody(result llm.Result, s *session) string {
	if s.denied {
		return staffOnlyText
	}
	if result.Truncated {
		return result.Text + sectionSeparator + command.TruncatedNotice
	}
	return result.Text
}

func confirmButtons(id string) []command.Button {
	return []command.Button{
		{Label: runButtonLabel, CustomID: fmt.Sprintf(buttonCustomIDFmt, commandName, actionRun, id), Style: command.ButtonPrimary},
		{Label: cancelButtonLabel, CustomID: fmt.Sprintf(buttonCustomIDFmt, commandName, actionCancel, id), Style: command.ButtonSecondary},
	}
}

// sourcesSection は読んだページ・表のリンクの一覧。読んだものがなければ空文字列。
func (c *Command) sourcesSection(s *session) string {
	if len(s.read) == 0 {
		return ""
	}
	label := workspaceview.LinkLabel(s.isStaff)
	lines := []string{sourcesHeader}
	for _, src := range s.read {
		lines = append(lines, c.sourceLine(src, label))
	}
	return strings.Join(lines, lineBreak)
}

func (c *Command) sourceLine(src source, label string) string {
	if src.Kind == sourceKindPage {
		return fmt.Sprintf(sourceLineFormat, pageSourceLabel, src.Title, link(label, workspaceview.PageURL(c.d.WebBaseURL, workspace.PageID(src.ID))))
	}
	return fmt.Sprintf(sourceLineFormat, tableSourceLabel, src.Title, link(label, workspaceview.TableURL(c.d.WebBaseURL, workspace.TableID(src.ID))))
}

func link(label, url string) string { return fmt.Sprintf(linkFormat, label, url) }

// fit は footer を必ず残して 2000 字以内に収める。footer が空なら、区切りの空行も付けない。
// footer だけで上限を超えるときは、FitMessage が body に使う余地（bodyReserveUnits）を残して footer を切る。
func fit(body, footer string) string {
	fitted := workspaceview.FitMessage(body, clipUTF16(footer, reply.DiscordContentLimit-bodyReserveUnits))
	if footer == "" {
		return strings.TrimSuffix(fitted, sectionSeparator)
	}
	return fitted
}

// clipUTF16 は s が max（UTF-16 のコード単位数）を超えるとき、rune 境界で切って省略を示す文を付ける。
func clipUTF16(s string, max int) string {
	if reply.UTF16Length(s) <= max {
		return s
	}
	budget := max - reply.UTF16Length(truncatedNotice)
	units := 0
	for i, r := range s {
		units += reply.UTF16Length(string(r))
		if units > budget {
			return s[:i] + truncatedNotice
		}
	}
	return s
}

// joinSections は空でない節だけを空行でつなぐ。
func joinSections(sections ...string) string {
	kept := make([]string, 0, len(sections))
	for _, s := range sections {
		if s != "" {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, sectionSeparator)
}

func markdown(text string) command.Result {
	return command.Result{Text: text, Format: command.TextFormatMarkdown}
}

// HandleComponent は確認ボタンの操作を扱う。確認待ちは、押した人を確かめる前に取り出す。
func (c *Command) HandleComponent(ctx context.Context, inv command.Invocation) (command.Result, error) {
	parts := strings.SplitN(inv.ComponentCustomID, customIDSeparator, customIDParts)
	if len(parts) != customIDParts {
		return command.Result{}, fmt.Errorf(errorUnknownCustom, inv.ComponentCustomID)
	}
	action, id := parts[1], parts[2]
	if action != actionRun && action != actionCancel {
		return command.Result{}, fmt.Errorf(errorUnknownAction, action)
	}
	proposal, err := c.d.Pending.Take(ctx, id)
	if errors.Is(err, ErrProposalGone) {
		return markdown(proposalGoneText), nil
	}
	if err != nil {
		return command.Result{}, fmt.Errorf(errorFormat, errorTakeProposal, err)
	}
	if action == actionCancel {
		return markdown(cancelledText), nil
	}
	if proposal.UserID != inv.UserID || !c.isStaff(inv) {
		return markdown(ownerOnlyText), nil
	}
	return c.apply(ctx, proposal)
}

// appliedChange は実行した変更の、過去形の文と Web の URL。
type appliedChange struct{ result, url string }

func (c *Command) apply(ctx context.Context, p Proposal) (command.Result, error) {
	var change appliedChange
	var err error
	if p.Kind == KindCreatePage {
		change, err = c.createPage(ctx, p)
	} else {
		change, err = c.changeRow(ctx, p)
	}
	switch {
	case errors.Is(err, workspace.ErrConflict):
		return markdown(conflictText), nil
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, workspace.ErrInTrash):
		return markdown(targetGoneText), nil
	case err != nil:
		return command.Result{}, fmt.Errorf(errorFormat, errorApplyProposal, err)
	}
	return markdown(fit(change.result, link(workspaceview.LinkLabel(true), change.url))), nil
}

func (c *Command) changeRow(ctx context.Context, p Proposal) (appliedChange, error) {
	snapshot, err := c.d.Service.GetTable(ctx, workspace.TableID(p.TableID))
	if err != nil {
		return appliedChange{}, fmt.Errorf(errorFormat, errorLoadTable, err)
	}
	if snapshot.Table.Trash != nil {
		return appliedChange{}, workspace.ErrNotFound
	}
	added, err := addedOptions(snapshot.Table.Columns, p.Cells)
	if err != nil {
		return appliedChange{}, fmt.Errorf(errorFormat, errorApplyProposal, err)
	}
	lines := rowLines(snapshot.Table.Columns, p.Cells)
	tableID := snapshot.Table.ID
	if p.Kind == KindUpdateRow {
		_, err = c.d.Service.UpdateRowIfUnchanged(ctx, tableID, workspace.RowID(p.RowID), p.Cells, p.BaseCells)
	} else {
		_, err = c.d.Service.AddRow(ctx, tableID, workspace.NewRow{Cells: p.Cells})
	}
	if err != nil {
		return appliedChange{}, err
	}
	return appliedChange{
		result: rowResult(p.Kind, snapshot.Table.Name, lines, added),
		url:    workspaceview.TableURL(c.d.WebBaseURL, tableID),
	}, nil
}

func (c *Command) createPage(ctx context.Context, p Proposal) (appliedChange, error) {
	content, err := blocknote.FromMarkdown(p.Markdown)
	if err != nil {
		return appliedChange{}, fmt.Errorf(errorFormat, errorConvertContent, err)
	}
	member, err := c.d.Members.Member(ctx, p.UserID)
	if err != nil {
		return appliedChange{}, fmt.Errorf(errorFormat, errorLoadMember, err)
	}
	by := workspace.Actor{UserID: p.UserID, Name: member.DisplayName}
	page, err := c.d.Service.CreatePage(ctx, by, workspace.NewPage{Title: p.Title, Content: content})
	if err != nil {
		return appliedChange{}, err
	}
	return appliedChange{
		result: pageResult(p.Title),
		url:    workspaceview.PageURL(c.d.WebBaseURL, page.ID),
	}, nil
}
