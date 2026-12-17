package workspaceai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"discord-ai-assistant/internal/guildmember"
	"discord-ai-assistant/internal/llm"
	"discord-ai-assistant/internal/workspace"
)

const (
	staffOnlyText         = "スタッフだけが変更できます"
	onlyOneProposalText   = "提案は 1 回の依頼で 1 件だけです"
	recordedText          = "提案を記録しました。利用者が確認ボタンを押すと実行されます。このあとは、提案した内容を利用者に伝えて終わってください"
	cellsJSONFormatText   = `cells_json は {"列名": "値"} の JSON で指定してください`
	cellsJSONEmptyText    = "cells_json に変更する列を 1 つ以上指定してください"
	personFormatText      = "人の列は、名前（文字列）か名前の配列で指定してください"
	titleRequiredText     = "title を指定してください"
	unknownColumnsFormat  = "列 %s はありません。列は %s です"
	columnErrorFormat     = "列「%s」: %s"
	ambiguousPersonFormat = "%s を 1 人に決められません"
	nameListSeparator     = "、"
	personSearchLimit     = 100 // 表示名が完全に一致する人を、部分一致の多さで取りこぼさないための件数
)

// rejectProposal は、提案できない状況なら、その理由を返す。スタッフでないかの判定は内容の検証より先に行う。
func (t *toolSet) rejectProposal() (llm.ToolOutput, bool) {
	if !t.s.isStaff {
		t.s.denied = true
		return failure(staffOnlyText), true
	}
	if t.s.proposal != nil {
		return failure(onlyOneProposalText), true
	}
	return llm.ToolOutput{}, false
}

// record は提案を、ID・提案者・期限を埋めて session に記録する。
func (t *toolSet) record(p Proposal, confirmation string) llm.ToolOutput {
	p.ID = NewProposalID()
	p.UserID = t.s.userID
	p.ExpiresAt = t.clock().Add(ProposalTTL)
	t.s.proposal = &p
	t.s.confirmation = confirmation
	return success(recordedText)
}

func (t *toolSet) proposeAddRow(ctx context.Context, input map[string]string) llm.ToolOutput {
	if out, rejected := t.rejectProposal(); rejected {
		return out
	}
	snapshot, err := t.activeTable(ctx, input[paramTableID])
	if err != nil {
		return t.failureOf(ctx, toolProposeAddRow, err)
	}
	resolved, err := t.resolveCells(ctx, snapshot.Table.Columns, input[paramCellsJSON])
	if err != nil {
		return t.failureOf(ctx, toolProposeAddRow, err)
	}
	proposal := Proposal{Kind: KindAddRow, TableID: string(snapshot.Table.ID), Cells: resolved.cells}
	return t.record(proposal, rowConfirmation(KindAddRow, snapshot.Table.Name, resolved.lines, resolved.added))
}

func (t *toolSet) proposeUpdateRow(ctx context.Context, input map[string]string) llm.ToolOutput {
	if out, rejected := t.rejectProposal(); rejected {
		return out
	}
	snapshot, err := t.activeTable(ctx, input[paramTableID])
	if err != nil {
		return t.failureOf(ctx, toolProposeUpdateRow, err)
	}
	row, found := findRow(snapshot.Rows, workspace.RowID(input[paramRowID]))
	if !found {
		return t.failureOf(ctx, toolProposeUpdateRow, workspace.ErrNotFound)
	}
	resolved, err := t.resolveCells(ctx, snapshot.Table.Columns, input[paramCellsJSON])
	if err != nil {
		return t.failureOf(ctx, toolProposeUpdateRow, err)
	}
	proposal := Proposal{
		Kind:      KindUpdateRow,
		TableID:   string(snapshot.Table.ID),
		RowID:     string(row.ID),
		Cells:     resolved.cells,
		BaseCells: cellVersions(row),
	}
	return t.record(proposal, rowConfirmation(KindUpdateRow, snapshot.Table.Name, resolved.lines, resolved.added))
}

func (t *toolSet) proposeCreatePage(_ context.Context, input map[string]string) llm.ToolOutput {
	if out, rejected := t.rejectProposal(); rejected {
		return out
	}
	title := strings.TrimSpace(input[paramTitle])
	if title == "" {
		return failure(titleRequiredText)
	}
	proposal := Proposal{Kind: KindCreatePage, Title: title, Markdown: input[paramMarkdown]}
	return t.record(proposal, pageConfirmation(title))
}

func findRow(rows []workspace.Row, id workspace.RowID) (workspace.Row, bool) {
	for _, r := range rows {
		if r.ID == id {
			return r, true
		}
	}
	return workspace.Row{}, false
}

func cellVersions(row workspace.Row) map[workspace.ColumnID]int {
	versions := make(map[workspace.ColumnID]int, len(row.Cells))
	for id, c := range row.Cells {
		versions[id] = c.Version
	}
	return versions
}

// resolvedCells は cells_json を列 ID と正規化した値にしたもの。lines と added は確認メッセージ用。
type resolvedCells struct {
	cells map[workspace.ColumnID]workspace.CellValue
	lines []cellLine
	added []addedOption
}

// resolveCells は cells_json の列名を列 ID に、人の名前を参加者に変え、値を列の型で検証する。
// lines は表の列の順に並べる。
func (t *toolSet) resolveCells(ctx context.Context, columns []workspace.Column, cellsJSON string) (resolvedCells, error) {
	var inputs map[string]json.RawMessage
	if err := json.Unmarshal([]byte(cellsJSON), &inputs); err != nil {
		return resolvedCells{}, &toolError{cellsJSONFormatText}
	}
	if len(inputs) == 0 {
		return resolvedCells{}, &toolError{cellsJSONEmptyText}
	}
	if err := checkColumnNames(columns, inputs); err != nil {
		return resolvedCells{}, err
	}
	resolved := resolvedCells{cells: map[workspace.ColumnID]workspace.CellValue{}}
	for _, col := range columns {
		input, given := inputs[col.Name]
		if !given {
			continue
		}
		if err := t.resolveCell(ctx, col, input, &resolved); err != nil {
			return resolvedCells{}, withColumnName(col, err)
		}
	}
	return resolved, nil
}

// withColumnName は、値の不正の理由にどの列かを添える。それ以外のエラーはそのまま返す。
func withColumnName(col workspace.Column, err error) error {
	var invalid *workspace.InvalidValueError
	if !errors.As(err, &invalid) {
		return err
	}
	return &toolError{fmt.Sprintf(columnErrorFormat, col.Name, invalid.Reason)}
}

func (t *toolSet) resolveCell(ctx context.Context, col workspace.Column, input json.RawMessage, resolved *resolvedCells) error {
	value, err := t.withPeopleResolved(ctx, col, input)
	if err != nil {
		return err
	}
	normalized, newOptions, err := workspace.NormalizeValue(col, value)
	if err != nil {
		return err
	}
	text, _ := workspace.AsText(col, normalized)
	if text == "" {
		text = emptyValueText
	}
	resolved.cells[col.ID] = normalized
	resolved.lines = append(resolved.lines, cellLine{Column: col.Name, Value: text})
	if len(newOptions) > 0 {
		resolved.added = append(resolved.added, addedOption{Column: col.Name, Labels: optionLabels(newOptions)})
	}
	return nil
}

func optionLabels(options []workspace.SelectOption) []string {
	labels := make([]string, 0, len(options))
	for _, o := range options {
		labels = append(labels, o.Label)
	}
	return labels
}

func checkColumnNames(columns []workspace.Column, inputs map[string]json.RawMessage) error {
	known := make(map[string]bool, len(columns))
	names := make([]string, 0, len(columns))
	for _, c := range columns {
		known[c.Name] = true
		names = append(names, fmt.Sprintf(quotedLabelFormat, c.Name))
	}
	var unknown []string
	for name := range inputs {
		if !known[name] {
			unknown = append(unknown, fmt.Sprintf(quotedLabelFormat, name))
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return &toolError{fmt.Sprintf(unknownColumnsFormat, strings.Join(unknown, nameListSeparator), strings.Join(names, nameListSeparator))}
}

// withPeopleResolved は person 列の名前（文字列か名前の配列）を、参加者の配列にする。ほかの列の値はそのまま返す。
func (t *toolSet) withPeopleResolved(ctx context.Context, col workspace.Column, input json.RawMessage) (json.RawMessage, error) {
	if col.Type != workspace.ColumnPerson || string(bytes.TrimSpace(input)) == "null" {
		return input, nil
	}
	names, err := decodeNames(input)
	if err != nil {
		return nil, err
	}
	people := make([]workspace.Person, 0, len(names))
	for _, name := range names {
		person, err := t.resolvePerson(ctx, name)
		if err != nil {
			return nil, err
		}
		people = append(people, person)
	}
	return json.Marshal(people)
}

func decodeNames(input json.RawMessage) ([]string, error) {
	var single string
	if err := json.Unmarshal(input, &single); err == nil {
		return []string{single}, nil
	}
	var names []string
	if err := json.Unmarshal(input, &names); err != nil {
		return nil, &toolError{personFormatText}
	}
	return names, nil
}

// resolvePerson は名前から 1 人に決める。表示名が完全に一致する人がちょうど 1 人ならその人に、
// 完全一致がなければ部分一致がちょうど 1 人のときにその人に決める。大文字・小文字は区別しない（Search と同じ）。
func (t *toolSet) resolvePerson(ctx context.Context, name string) (workspace.Person, error) {
	members, err := t.members.Search(ctx, name, personSearchLimit)
	if err != nil {
		return workspace.Person{}, err
	}
	if exact := exactNameMatches(members, name); len(exact) > 0 {
		members = exact
	}
	if len(members) != 1 {
		return workspace.Person{}, &toolError{fmt.Sprintf(ambiguousPersonFormat, name)}
	}
	return personOf(members[0]), nil
}

func exactNameMatches(members []guildmember.Member, name string) []guildmember.Member {
	var exact []guildmember.Member
	for _, m := range members {
		if strings.ToLower(m.DisplayName) == strings.ToLower(name) {
			exact = append(exact, m)
		}
	}
	return exact
}

func personOf(m guildmember.Member) workspace.Person {
	return workspace.Person{ID: m.UserID, Name: m.DisplayName}
}
