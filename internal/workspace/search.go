package workspace

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"discord-ai-assistant/internal/workspace/blocknote"
)

// snippetContextRunes は Snippet が一致箇所の前後に含める文字（rune）の数。
const snippetContextRunes = 40

// Search はゴミ箱でないページ（本文とタイトル）と、ゴミ箱でない表の行のセルを部分一致で探す。
// 大文字小文字は区別しない。ページ（ListPages の順）、表（ListTables の順）の行（Order 順）の順に並べ、limit 件で打ち切る。
func (s *Service) Search(ctx context.Context, text string, limit int) ([]SearchHit, error) {
	if text == "" || limit <= 0 {
		return nil, nil
	}
	tables, err := s.activeTableMetas(ctx)
	if err != nil {
		return nil, err
	}
	hits, err := s.searchPages(ctx, text, limit, tables)
	if err != nil {
		return nil, err
	}
	for _, table := range tables {
		if len(hits) >= limit {
			break
		}
		rowHits, err := s.searchRows(ctx, table.ID, text, limit-len(hits))
		if err != nil {
			return nil, err
		}
		hits = append(hits, rowHits...)
	}
	return hits, nil
}

func (s *Service) searchPages(ctx context.Context, text string, limit int, tables []Table) ([]SearchHit, error) {
	metas, err := s.activePageMetas(ctx)
	if err != nil {
		return nil, err
	}
	tableNames := make(map[string]string, len(tables))
	for _, t := range tables {
		tableNames[string(t.ID)] = t.Name
	}
	var hits []SearchHit
	for _, m := range metas {
		if len(hits) >= limit {
			break
		}
		page, err := s.store.GetPage(ctx, m.ID)
		if errors.Is(err, ErrNotFound) {
			continue // 一覧を取ってから読むまでの間に消えたページは飛ばす
		}
		if err != nil {
			return nil, err
		}
		body, err := blocknote.ToMarkdown(page.Content, func(id string) string { return tableNames[id] })
		if err != nil {
			return nil, fmt.Errorf("本文を Markdown にできません: %w", err)
		}
		snippet, found := snippetAround(body, text)
		if !found {
			snippet, found = snippetAround(page.Title, text)
		}
		if found {
			hits = append(hits, SearchHit{PageID: page.ID, Title: page.Title, Snippet: snippet})
		}
	}
	return hits, nil
}

func (s *Service) searchRows(ctx context.Context, id TableID, text string, limit int) ([]SearchHit, error) {
	snapshot, err := s.store.GetTable(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil, nil // 一覧を取ってから読むまでの間に消えた表は飛ばす
	}
	if err != nil {
		return nil, err
	}
	if snapshot.Table.Trash != nil {
		return nil, nil
	}
	var hits []SearchHit
	for _, row := range snapshot.Rows {
		if len(hits) >= limit {
			break
		}
		if snippet, found := rowSnippet(snapshot.Table.Columns, row, text); found {
			hits = append(hits, SearchHit{TableID: id, RowID: row.ID, Title: snapshot.Table.Name, Snippet: snippet})
		}
	}
	return hits, nil
}

// rowSnippet は列の順に見て、最初に一致したセルの Snippet を返す。
func rowSnippet(columns []Column, row Row, text string) (string, bool) {
	for _, col := range columns {
		cellText, _ := AsText(col, row.Cells[col.ID].Value)
		if snippet, found := snippetAround(cellText, text); found {
			return snippet, true
		}
	}
	return "", false
}

// normalizeForMatch は部分一致の比較用に、大文字小文字をそろえる。FindPages と Search が共有する。
// 小文字にすると文字数やバイト数が変わる文字（'İ' など）があるため、位置は変換後の文字列から元の文字列へ直して使う。
func normalizeForMatch(s string) string {
	return strings.ToLower(s)
}

// MatchesExactly は a と b が、FindPages・FindViews の完全一致の判定と同じ正規化で等しいかを返す。
func MatchesExactly(a, b string) bool {
	return normalizeForMatch(a) == normalizeForMatch(b)
}

// snippetAround は haystack の最初の一致箇所の前後 snippetContextRunes 文字を、元の文字列から切り出す。
// 小文字化で長さが変わっても一致位置がずれないよう、文字ごとに小文字化して、元の文字の位置と対応づける。
func snippetAround(haystack, needle string) (string, bool) {
	runes := []rune(haystack)
	var normalized strings.Builder
	normalizedStarts := make([]int, len(runes)+1) // 各文字の小文字化後の開始バイト位置。末尾は全長
	for i, r := range runes {
		normalizedStarts[i] = normalized.Len()
		normalized.WriteString(normalizeForMatch(string(r)))
	}
	normalizedStarts[len(runes)] = normalized.Len()

	normalizedNeedle := normalizeForMatch(needle)
	byteIndex := strings.Index(normalized.String(), normalizedNeedle)
	if byteIndex < 0 {
		return "", false
	}
	matchStart := sort.SearchInts(normalizedStarts, byteIndex+1) - 1
	matchEnd := sort.SearchInts(normalizedStarts, byteIndex+len(normalizedNeedle))
	from := max(matchStart-snippetContextRunes, 0)
	to := min(matchEnd+snippetContextRunes, len(runes))
	return string(runes[from:to]), true
}
