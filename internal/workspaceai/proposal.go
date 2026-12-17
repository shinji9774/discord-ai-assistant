// Package workspaceai は /workspace の AI の回答と、確認ボタンつきの変更を扱う。
package workspaceai

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"discord-ai-assistant/internal/workspace"
)

// ProposalTTL は確認待ちの有効期間。interaction のトークンの期限（15 分）に合わせる。
const ProposalTTL = 15 * time.Minute

type ProposalKind string

const (
	KindAddRow     ProposalKind = "add_row"
	KindUpdateRow  ProposalKind = "update_row"
	KindCreatePage ProposalKind = "create_page"
)

// Proposal は AI が提案した変更。確認のボタンが押されるまで PendingStore に置く。
type Proposal struct {
	ID        string
	UserID    string
	Kind      ProposalKind
	TableID   string
	RowID     string
	Cells     map[workspace.ColumnID]workspace.CellValue
	BaseCells map[workspace.ColumnID]int // update_row のときの、行の全セルの version
	Title     string
	Markdown  string
	ExpiresAt time.Time
}

// NewProposalID は確認待ちの ID を作る。UUID なのでボタンの custom_id（100 字以内）に収まる。
func NewProposalID() string { return uuid.NewString() }

// ExpiredAt は now が期限（ExpiresAt）以降なら true。期限ちょうどで期限切れとする。
func (p Proposal) ExpiredAt(now time.Time) bool { return !now.Before(p.ExpiresAt) }

const (
	cellLineFormat        = "- %s: %s"
	quotedLabelFormat     = "「%s」"
	labelSeparator        = "、"
	emptyValueText        = "（空）"
	addedOptionLineFormat = "列「%s」の選択肢に%s"
)

// phrasing は、変更の内容を示す文の言い回し。確認メッセージ（これから行う）と実行後の返信（行った）で使い分ける。
type phrasing struct {
	addRow, updateRow, createPage, addedOptionSuffix string
}

var (
	confirmPhrasing = phrasing{
		addRow:            "表「%s」に行を追加します。",
		updateRow:         "表「%s」の行を変更します。",
		createPage:        "ページ「%s」を作成します。",
		addedOptionSuffix: "を加えます。",
	}
	donePhrasing = phrasing{
		addRow:            "表「%s」に行を追加しました。",
		updateRow:         "表「%s」の行を変更しました。",
		createPage:        "ページ「%s」を作成しました。",
		addedOptionSuffix: "を加えました。",
	}
)

// cellLine は確認メッセージの「列名: 値」の 1 行。Value は人が読む形（人は表示名）。
type cellLine struct{ Column, Value string }

// addedOption は、選択肢にないラベルを加える列。
type addedOption struct {
	Column string
	Labels []string
}

// rowConfirmation は、行の追加（KindAddRow）か変更（KindUpdateRow）を、人が読んで判断できる文にする。
func rowConfirmation(kind ProposalKind, tableName string, lines []cellLine, added []addedOption) string {
	return rowMessage(confirmPhrasing, kind, tableName, lines, added)
}

// rowResult は、実行した行の追加か変更を、rowConfirmation と同じ組み立てで過去形の文にする。
func rowResult(kind ProposalKind, tableName string, lines []cellLine, added []addedOption) string {
	return rowMessage(donePhrasing, kind, tableName, lines, added)
}

func rowMessage(p phrasing, kind ProposalKind, tableName string, lines []cellLine, added []addedOption) string {
	format := p.addRow
	if kind == KindUpdateRow {
		format = p.updateRow
	}
	out := []string{fmt.Sprintf(format, tableName)}
	for _, l := range lines {
		out = append(out, fmt.Sprintf(cellLineFormat, l.Column, l.Value))
	}
	for _, a := range added {
		quoted := make([]string, 0, len(a.Labels))
		for _, label := range a.Labels {
			quoted = append(quoted, fmt.Sprintf(quotedLabelFormat, label))
		}
		out = append(out, fmt.Sprintf(addedOptionLineFormat, a.Column, strings.Join(quoted, labelSeparator))+p.addedOptionSuffix)
	}
	return strings.Join(out, "\n")
}

// addedOptions は、提案のセルのうち、列の選択肢にないラベルを、列ごとにまとめる。
func addedOptions(columns []workspace.Column, cells map[workspace.ColumnID]workspace.CellValue) ([]addedOption, error) {
	var added []addedOption
	for _, col := range columns {
		value, ok := cells[col.ID]
		if !ok {
			continue
		}
		_, newOptions, err := workspace.NormalizeValue(col, value)
		if err != nil {
			return nil, err
		}
		if len(newOptions) > 0 {
			added = append(added, addedOption{Column: col.Name, Labels: optionLabels(newOptions)})
		}
	}
	return added, nil
}

// rowLines は、提案のセルを表の列の順に「列名: 値」の行にする。実行後に確認メッセージを組み立て直すために使う。
func rowLines(columns []workspace.Column, cells map[workspace.ColumnID]workspace.CellValue) []cellLine {
	var lines []cellLine
	for _, col := range columns {
		value, ok := cells[col.ID]
		if !ok {
			continue
		}
		text, _ := workspace.AsText(col, value)
		if text == "" {
			text = emptyValueText
		}
		lines = append(lines, cellLine{Column: col.Name, Value: text})
	}
	return lines
}

// pageConfirmation は、ページの作成（KindCreatePage）を、人が読んで判断できる文にする。
func pageConfirmation(title string) string {
	return fmt.Sprintf(confirmPhrasing.createPage, title)
}

// pageResult は、実行したページの作成を過去形の文にする。
func pageResult(title string) string {
	return fmt.Sprintf(donePhrasing.createPage, title)
}
