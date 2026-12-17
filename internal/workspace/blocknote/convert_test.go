package blocknote_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"discord-ai-assistant/internal/workspace/blocknote"
)

func fakeTableName(tableID string) string {
	names := map[string]string{"t-1": "売上"}
	return names[tableID]
}

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("testdata を読めない: %v", err)
	}
	return data
}

func mustFromMarkdown(t *testing.T, md string) json.RawMessage {
	t.Helper()
	content, err := blocknote.FromMarkdown(md)
	if err != nil {
		t.Fatalf("FromMarkdown がエラーを返した: %v", err)
	}
	return content
}

// collectIDs は、本文の全ブロックの id を文書順に集め、id を取り除いた JSON を返す。
func collectIDs(t *testing.T, content json.RawMessage) ([]string, string) {
	t.Helper()
	var blocks []any
	if err := json.Unmarshal(content, &blocks); err != nil {
		t.Fatalf("本文を読めない: %v", err)
	}
	var ids []string
	var strip func(blocks []any)
	strip = func(blocks []any) {
		for _, raw := range blocks {
			b := raw.(map[string]any)
			ids = append(ids, b["id"].(string))
			delete(b, "id")
			strip(b["children"].([]any))
		}
	}
	strip(blocks)
	stripped, err := json.Marshal(blocks)
	if err != nil {
		t.Fatalf("JSON にできない: %v", err)
	}
	return ids, string(stripped)
}

func normalizeJSON(t *testing.T, raw string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("期待値の JSON が不正: %v", err)
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("JSON にできない: %v", err)
	}
	return string(out)
}

// 条件: 11 種類の要素、入れ子の箇条書き、太字・斜体・コード・リンクを含む本文。
// t-1 は名前を返し、t-2 は空を返す。
// 期待: golden の Markdown と全文が一致する。
func TestToMarkdown_AllBlockTypes_MatchesGolden(t *testing.T) {
	content := readTestdata(t, "all_blocks.json")
	want := string(readTestdata(t, "all_blocks.md"))

	got, err := blocknote.ToMarkdown(content, fakeTableName)

	if err != nil {
		t.Fatalf("ToMarkdown がエラーを返した: %v", err)
	}
	if got != want {
		t.Errorf("golden と一致しない\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// 条件: 知らない type のブロックが、子に段落を持つ。
// 期待: 失敗せず、自身と子の文字が残る。
func TestToMarkdown_UnknownBlockType_KeepsChildText(t *testing.T) {
	content := json.RawMessage(`[{"id":"x","type":"futureBlock","props":{},"content":[{"type":"text","text":"親の文字","styles":{}}],"children":[
		{"id":"y","type":"paragraph","props":{},"content":[{"type":"text","text":"子の文字","styles":{}}],"children":[]}]}]`)
	want := "親の文字\n\n子の文字\n"

	got, err := blocknote.ToMarkdown(content, fakeTableName)

	if err != nil {
		t.Fatalf("ToMarkdown がエラーを返した: %v", err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// 条件: JSON として壊れた本文。
// 期待: ToMarkdown がエラーを返す。
func TestToMarkdown_BrokenJSON_ReturnsError(t *testing.T) {
	content := json.RawMessage(`[{"type":`)

	_, err := blocknote.ToMarkdown(content, fakeTableName)

	if err == nil {
		t.Error("エラーを期待したが nil だった")
	}
}

// 条件: 対応する構文（見出し、箇条書き、番号、チェック、引用、コード、区切り線、インライン）を含む Markdown。
// 期待: FromMarkdown の結果を ToMarkdown に通すと、元の Markdown と一致する。
func TestFromMarkdown_SupportedSyntax_RoundTripsThroughToMarkdown(t *testing.T) {
	md := `# 見出し 1

## 見出し 2

### 見出し 3

**太字**と*斜体*と` + "`code`" + `と[リンク](https://example.com/a)と\*記号\*

- 親
  - 子
    1. 孫
  - 子 2

1. 一つ目
2. 二つ目

- [x] 完了
- [ ] 未完了

> 引用の 1 行目
> 引用の 2 行目

` + "```go\nfmt.Println(\"hi\")\n\nreturn\n```" + `

---

最後の段落
`

	content := mustFromMarkdown(t, md)

	got, err := blocknote.ToMarkdown(content, fakeTableName)

	if err != nil {
		t.Fatalf("ToMarkdown がエラーを返した: %v", err)
	}
	if got != md {
		t.Errorf("round trip で変わった\n--- got ---\n%s\n--- want ---\n%s", got, md)
	}
}

// 条件: 空の Markdown。
// 期待: 空の配列の本文になり、ToMarkdown は空文字を返す。
func TestFromMarkdown_Empty_ReturnsEmptyDocument(t *testing.T) {
	content := mustFromMarkdown(t, "")

	got, err := blocknote.ToMarkdown(content, fakeTableName)

	if err != nil || got != "" {
		t.Errorf("got (%q, %v), want (\"\", nil)", got, err)
	}
}

// 条件: 同じ表を指す 2 つの tableView と、入れ子の子にある別の表の tableView。
// 期待: 文書順で、重複なしの表 ID を返す。
func TestEmbeddedTableIDs_TwoViewsOfSameTable_ReturnsOnce(t *testing.T) {
	content := json.RawMessage(`[
		{"id":"1","type":"tableView","props":{"tableId":"t-1"},"children":[]},
		{"id":"2","type":"bulletListItem","props":{},"content":[],"children":[
			{"id":"3","type":"tableView","props":{"tableId":"t-2"},"children":[]}]},
		{"id":"4","type":"tableView","props":{"tableId":"t-1"},"children":[]}]`)
	want := []string{"t-1", "t-2"}

	got, err := blocknote.EmbeddedTableIDs(content)

	if err != nil {
		t.Fatalf("EmbeddedTableIDs がエラーを返した: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// 条件: 各構文を 1 つずつ含む Markdown。
// 期待: id を除いた本文の構造（type、props、content、children）が期待どおりになる。
func TestFromMarkdown_EachSyntax_ProducesExpectedBlockStructure(t *testing.T) {
	md := "## 見出し\n\n段落**太字**\n\n- 親\n  - [x] 子\n1. 番号\n\n> 引用\n\n```go\nx\n```\n\n---\n"
	text := func(s string, styles string) string {
		return `{"type":"text","text":"` + s + `","styles":` + styles + `}`
	}
	block := func(typ, props, content, children string) string {
		return `{"type":"` + typ + `","props":` + props + `,"content":[` + content + `],"children":[` + children + `]}`
	}
	want := normalizeJSON(t, "["+
		block("heading", `{"level":2}`, text("見出し", "{}"), "")+","+
		block("paragraph", "{}", text("段落", "{}")+","+text("太字", `{"bold":true}`), "")+","+
		block("bulletListItem", "{}", text("親", "{}"),
			block("checkListItem", `{"checked":true}`, text("子", "{}"), ""))+","+
		block("numberedListItem", "{}", text("番号", "{}"), "")+","+
		block("quote", "{}", text("引用", "{}"), "")+","+
		block("codeBlock", `{"language":"go"}`, text("x", "{}"), "")+","+
		block("divider", "{}", "", "")+
		"]")
	content := mustFromMarkdown(t, md)

	_, got := collectIDs(t, content)

	if got != want {
		t.Errorf("構造が違う\n got: %s\nwant: %s", got, want)
	}
}

// 条件: 入れ子を含む複数のブロックの Markdown。
// 期待: すべてのブロックの id が UUID の形で、互いに異なる。
func TestFromMarkdown_NestedBlocks_AssignsDistinctUUIDs(t *testing.T) {
	content := mustFromMarkdown(t, "段落\n\n- 親\n  - 子\n  - 子 2\n\n---\n")

	ids, _ := collectIDs(t, content)

	seen := map[string]bool{}
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			t.Errorf("id %q が UUID でない", id)
		}
		seen[id] = true
	}
	if len(ids) != 5 || len(seen) != len(ids) {
		t.Errorf("id が 5 個で互いに異なることを期待: %v", ids)
	}
}

// 条件: 強調やリンクの境界になりうる入力（閉じていない記号、文中のリンク、記号のエスケープなど）。
// 期待: FromMarkdown と ToMarkdown を通した結果が、表の期待値になる（字面は保たれる）。
func TestFromMarkdown_InlineEdgeCases_KeepsLiteralTextThroughRoundTrip(t *testing.T) {
	cases := []struct{ name, md, want string }{
		{"前後に括弧のある文中のリンク", "前に [注] 参照 [リンク](http://x) 後ろ\n", "前に \\[注\\] 参照 [リンク](http://x) 後ろ\n"},
		{"閉じていない斜体", "5 * 3 と *x\n", "5 \\* 3 と \\*x\n"},
		{"閉じていない太字", "a ** b と **x\n", "a \\*\\* b と \\*\\*x\n"},
		{"太字と斜体の同じ run", "***x***\n", "***x***\n"},
		{"リンクの中の太字", "**[a](http://u)**\n", "[**a**](http://u)\n"},
		{"記号のエスケープ", "\\_ \\[ \\] \\~ \\\\\n", "\\_ \\[ \\] \\~ \\\\\n"},
		{"記号以外の前のバックスラッシュ", "C:\\path\n", "C:\\\\path\n"},
		{"本文に柵を含むコード", "````\na\n```\nb\n````\n", "````\na\n```\nb\n````\n"},
		{"入れ子のチェックリスト", "- [ ] a\n  - [x] b\n", "- [ ] a\n  - [x] b\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			content := mustFromMarkdown(t, c.md)

			got, err := blocknote.ToMarkdown(content, nil)

			if err != nil || got != c.want {
				t.Errorf("got (%q, %v), want %q", got, err, c.want)
			}
		})
	}
}

// 条件: 前後に空白のある太字の text。
// 期待: 空白は記号の外に出る。
func TestToMarkdown_StyledTextWithEdgeSpaces_MovesSpacesOutsideMarkers(t *testing.T) {
	content := json.RawMessage(`[{"id":"1","type":"paragraph","props":{},"content":[
		{"type":"text","text":"x","styles":{}},
		{"type":"text","text":" a ","styles":{"bold":true}},
		{"type":"text","text":"y","styles":{}}],"children":[]}]`)

	got, err := blocknote.ToMarkdown(content, nil)

	if err != nil || got != "x **a** y\n" {
		t.Errorf("got (%q, %v)", got, err)
	}
}

// 条件: tableName が nil で、tableView の tableId が空のものと、あるものを含む。
// 期待: どちらも名前なしの「（表）」になり、panic しない。
func TestToMarkdown_NilTableName_WritesTableViewWithoutName(t *testing.T) {
	content := json.RawMessage(`[
		{"id":"1","type":"tableView","props":{"tableId":"t-1"},"children":[]},
		{"id":"2","type":"tableView","props":{},"children":[]}]`)

	got, err := blocknote.ToMarkdown(content, nil)

	if err != nil || got != "（表）\n\n（表）\n" {
		t.Errorf("got (%q, %v)", got, err)
	}
}
