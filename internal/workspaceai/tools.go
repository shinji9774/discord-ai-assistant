package workspaceai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/llm"
	"discord-ai-assistant/internal/workspace"
	"discord-ai-assistant/internal/workspace/blocknote"
)

const (
	maxSearchResults = 10
	maxPageChars     = 8000
	maxTableRows     = 200
)

const (
	toolSearchWorkspace   = "search_workspace"
	toolReadPage          = "read_page"
	toolReadTable         = "read_table"
	toolProposeAddRow     = "propose_add_row"
	toolProposeUpdateRow  = "propose_update_row"
	toolProposeCreatePage = "propose_create_page"

	paramQuery     = "query"
	paramPageID    = "page_id"
	paramTableID   = "table_id"
	paramRowID     = "row_id"
	paramCellsJSON = "cells_json"
	paramTitle     = "title"
	paramMarkdown  = "markdown"
)

const (
	sourceKindPage  = "page"
	sourceKindTable = "table"
)

const (
	msgToolFailed = "workspace tool failed"
	logKeyTool    = "tool"
	logKeyError   = "error"

	notFoundText      = "見つかりません"
	internalErrorText = "内部エラーのため処理できませんでした"
	noHitsText        = "見つかりませんでした"
	truncatedNotice   = "\n…（以降は省略しました）"

	pageTextFormat       = "# %s\n\n%s"
	searchPageLineFormat = "- ページ「%s」 page_id=%s %s"
	searchRowLineFormat  = "- 表「%s」の行 table_id=%s row_id=%s %s"

	tableHeaderFormat   = "表: %s"
	tableColumnsHeader  = "列:"
	columnLineFormat    = "- %s (%s)"
	optionsSuffixFormat = " 選択肢: %s"
	rowsHeaderFormat    = "行（%d 件中 %d 件を表示）:"
	rowLineFormat       = "- row_id=%s"
	rowCellFormat       = " | %s: %s"
	optionSeparator     = ", "
	lineBreak           = "\n"
)

// session は 1 回の /workspace の実行ごとに作る。
type session struct {
	userID       string
	isStaff      bool
	proposal     *Proposal // 1 件まで
	confirmation string    // proposal の確認メッセージ
	read         []source  // 読んだページ・表（回答の根拠のリンク）
	denied       bool      // スタッフでない人が提案ツールを呼んだ
}

type source struct{ Kind, ID, Title string }

// toolError は、AI に直させるために、そのままツールの結果として返す文。
type toolError struct{ text string }

func (e *toolError) Error() string { return e.text }

type toolHandler func(ctx context.Context, input map[string]string) llm.ToolOutput

type toolSet struct {
	svc     *workspace.Service
	members guildmember.Directory
	s       *session
	clock   func() time.Time
	logger  *slog.Logger
}

// newTools は AI に渡す 6 つのツールの定義と、それを実行する ToolRunner を返す。
func newTools(svc *workspace.Service, members guildmember.Directory, s *session, clock func() time.Time, logger *slog.Logger) ([]llm.Tool, llm.ToolRunner) {
	t := &toolSet{svc: svc, members: members, s: s, clock: clock, logger: logger}
	handlers := map[string]toolHandler{
		toolSearchWorkspace:   t.searchWorkspace,
		toolReadPage:          t.readPage,
		toolReadTable:         t.readTable,
		toolProposeAddRow:     t.proposeAddRow,
		toolProposeUpdateRow:  t.proposeUpdateRow,
		toolProposeCreatePage: t.proposeCreatePage,
	}
	run := func(ctx context.Context, call llm.ToolCall) llm.ToolOutput {
		handler, ok := handlers[call.Name]
		if !ok {
			return failure(fmt.Sprintf("%s というツールはありません", call.Name))
		}
		return handler(ctx, call.Input)
	}
	return toolDefinitions(), run
}

func toolDefinitions() []llm.Tool {
	const cellsJSONHelp = `{"列名": "値"} の JSON。列名は表の列名と完全に同じにする。人の列は名前（複数なら名前の配列）、複数選択の列はラベルの配列で指定する`
	return []llm.Tool{
		{
			Name:        toolSearchWorkspace,
			Description: "ワークスペースのページと表の行を、文字列で検索する。最大 10 件を返す。",
			Parameters:  []llm.ToolParameter{{Name: paramQuery, Description: "検索する文字列"}},
		},
		{
			Name:        toolReadPage,
			Description: "ページの本文を Markdown で読む。長い本文は途中までになる。",
			Parameters:  []llm.ToolParameter{{Name: paramPageID, Description: "ページの ID"}},
		},
		{
			Name:        toolReadTable,
			Description: "表の列と行を読む。行は 200 件までになる。",
			Parameters:  []llm.ToolParameter{{Name: paramTableID, Description: "表の ID"}},
		},
		{
			Name:        toolProposeAddRow,
			Description: "表に行を追加する提案を記録する。実際の追加は、利用者が確認ボタンを押したときに行われる。提案は 1 回の依頼で 1 件だけ。",
			Parameters: []llm.ToolParameter{
				{Name: paramTableID, Description: "表の ID"},
				{Name: paramCellsJSON, Description: cellsJSONHelp},
			},
		},
		{
			Name:        toolProposeUpdateRow,
			Description: "表の行の値を変更する提案を記録する。実際の変更は、利用者が確認ボタンを押したときに行われる。提案は 1 回の依頼で 1 件だけ。",
			Parameters: []llm.ToolParameter{
				{Name: paramTableID, Description: "表の ID"},
				{Name: paramRowID, Description: "変更する行の ID"},
				{Name: paramCellsJSON, Description: cellsJSONHelp + "。変更する列だけを指定する"},
			},
		},
		{
			Name:        toolProposeCreatePage,
			Description: "ページを作成する提案を記録する。実際の作成は、利用者が確認ボタンを押したときに行われる。提案は 1 回の依頼で 1 件だけ。",
			Parameters: []llm.ToolParameter{
				{Name: paramTitle, Description: "ページのタイトル"},
				{Name: paramMarkdown, Description: "ページの本文（Markdown）"},
			},
		},
	}
}

func success(text string) llm.ToolOutput { return llm.ToolOutput{Text: text} }

func failure(text string) llm.ToolOutput { return llm.ToolOutput{Text: text, Failed: true} }

// failureOf は、AI に直させる誤り（toolError、値の不正）は理由を、見つからないは「見つかりません」を、それ以外は内部エラーを返す。
// 内部エラーは AI に原因を見せないので、原因を追えるようログに残す。
func (t *toolSet) failureOf(ctx context.Context, tool string, err error) llm.ToolOutput {
	var te *toolError
	var invalid *workspace.InvalidValueError
	switch {
	case errors.As(err, &te), errors.As(err, &invalid):
		return failure(err.Error())
	case errors.Is(err, workspace.ErrNotFound):
		return failure(notFoundText)
	}
	t.logger.ErrorContext(ctx, msgToolFailed, logKeyTool, tool, logKeyError, err.Error())
	return failure(internalErrorText)
}

// activeTable はゴミ箱の表を ErrNotFound として扱う。
func (t *toolSet) activeTable(ctx context.Context, id string) (workspace.TableSnapshot, error) {
	snapshot, err := t.svc.GetTable(ctx, workspace.TableID(id))
	if err != nil {
		return workspace.TableSnapshot{}, err
	}
	if snapshot.Table.Trash != nil {
		return workspace.TableSnapshot{}, workspace.ErrNotFound
	}
	return snapshot, nil
}

func (t *toolSet) markRead(src source) {
	if slices.Contains(t.s.read, src) {
		return
	}
	t.s.read = append(t.s.read, src)
}

func (t *toolSet) searchWorkspace(ctx context.Context, input map[string]string) llm.ToolOutput {
	hits, err := t.svc.Search(ctx, input[paramQuery], maxSearchResults)
	if err != nil {
		return t.failureOf(ctx, toolSearchWorkspace, err)
	}
	if len(hits) == 0 {
		return success(noHitsText)
	}
	lines := make([]string, 0, len(hits))
	for _, h := range hits {
		lines = append(lines, searchHitLine(h))
	}
	return success(strings.Join(lines, lineBreak))
}

func searchHitLine(h workspace.SearchHit) string {
	if h.PageID != "" {
		return fmt.Sprintf(searchPageLineFormat, h.Title, h.PageID, h.Snippet)
	}
	return fmt.Sprintf(searchRowLineFormat, h.Title, h.TableID, h.RowID, h.Snippet)
}

func (t *toolSet) readPage(ctx context.Context, input map[string]string) llm.ToolOutput {
	page, err := t.svc.GetPage(ctx, workspace.PageID(input[paramPageID]))
	if err == nil && page.Trash != nil {
		err = workspace.ErrNotFound
	}
	if err != nil {
		return t.failureOf(ctx, toolReadPage, err)
	}
	names := &embeddedTableNames{ctx: ctx, svc: t.svc}
	markdown, err := blocknote.ToMarkdown(page.Content, names.name)
	if err != nil {
		return t.failureOf(ctx, toolReadPage, err)
	}
	if names.err != nil {
		return t.failureOf(ctx, toolReadPage, names.err)
	}
	t.markRead(source{Kind: sourceKindPage, ID: string(page.ID), Title: page.Title})
	return success(fmt.Sprintf(pageTextFormat, page.Title, truncateRunes(markdown, maxPageChars)))
}

// truncateRunes は s を max 文字（rune）までにし、切ったときは省略を示す文を付ける。
func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + truncatedNotice
}

// embeddedTableNames は埋め込まれた表の名前を引く。ToMarkdown のコールバックは error を返せないため、
// 表が無い以外の最初のエラーを err に残す。
type embeddedTableNames struct {
	ctx context.Context
	svc *workspace.Service
	err error
}

// name は表の名前を返す。引けない、またはゴミ箱の表なら空文字列を返す。
func (n *embeddedTableNames) name(tableID string) string {
	snapshot, err := n.svc.GetTable(n.ctx, workspace.TableID(tableID))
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

func (t *toolSet) readTable(ctx context.Context, input map[string]string) llm.ToolOutput {
	snapshot, err := t.activeTable(ctx, input[paramTableID])
	if err != nil {
		return t.failureOf(ctx, toolReadTable, err)
	}
	table := snapshot.Table
	t.markRead(source{Kind: sourceKindTable, ID: string(table.ID), Title: table.Name})
	rows := snapshot.Rows
	if len(rows) > maxTableRows {
		rows = rows[:maxTableRows]
	}
	lines := []string{fmt.Sprintf(tableHeaderFormat, table.Name), tableColumnsHeader}
	for _, c := range table.Columns {
		lines = append(lines, columnLine(c))
	}
	lines = append(lines, fmt.Sprintf(rowsHeaderFormat, len(snapshot.Rows), len(rows)))
	for _, r := range rows {
		lines = append(lines, rowLine(table.Columns, r))
	}
	return success(strings.Join(lines, lineBreak))
}

func columnLine(c workspace.Column) string {
	line := fmt.Sprintf(columnLineFormat, c.Name, c.Type)
	if len(c.Options) == 0 {
		return line
	}
	labels := make([]string, 0, len(c.Options))
	for _, o := range c.Options {
		labels = append(labels, o.Label)
	}
	return line + fmt.Sprintf(optionsSuffixFormat, strings.Join(labels, optionSeparator))
}

func rowLine(columns []workspace.Column, r workspace.Row) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf(rowLineFormat, r.ID))
	for _, c := range columns {
		text, _ := workspace.AsText(c, r.Cells[c.ID].Value)
		b.WriteString(fmt.Sprintf(rowCellFormat, c.Name, text))
	}
	return b.String()
}
