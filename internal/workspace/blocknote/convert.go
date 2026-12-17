// Package blocknote は、Web のエディタ BlockNote の本文 JSON と Markdown を相互に変換する。
//
//  11 種類の要素と block type の対応（段階 3 の editorSchema.ts と一致させる）:
//
//	段落           paragraph
//	見出し（3 段階） heading（props.level）
//	箇条書き        bulletListItem
//	番号付きリスト    numberedListItem
//	チェックリスト    checkListItem（props.checked）
//	折りたたみ       toggleListItem（Markdown では箇条書きにする）
//	引用           quote
//	コード          codeBlock（props.language）
//	区切り線        divider
//	リンク          inline の link（href、content）
//	表のビュー       tableView（props.tableId）
//
// 上記以外の type は、自身と子の文字だけを残す。
package blocknote

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const (
	typeParagraph = "paragraph"
	typeHeading   = "heading"
	typeBullet    = "bulletListItem"
	typeNumbered  = "numberedListItem"
	typeCheck     = "checkListItem"
	typeToggle    = "toggleListItem"
	typeQuote     = "quote"
	typeCode      = "codeBlock"
	typeDivider   = "divider"
	typeTableView = "tableView"

	inlineText = "text"
	inlineLink = "link"

	keyType     = "type"
	keyProps    = "props"
	keyContent  = "content"
	keyChildren = "children"
	keyText     = "text"
	keyHref     = "href"
	keyStyles   = "styles"

	propLevel    = "level"
	propChecked  = "checked"
	propLanguage = "language"
	propTableID  = "tableId"

	styleBold   = "bold"
	styleItalic = "italic"
	styleCode   = "code"

	defaultCodeLanguage = "text"
	minHeadingLevel     = 1
	maxHeadingLevel     = 6
	maxImportedHeading  = 3
)

// Markdown の記号。
const (
	mdHeadingMark   = "#"
	mdBulletMarker  = "- "
	mdCheckedMarker = "- [x] "
	mdOpenMarker    = "- [ ] "
	mdQuoteMarker   = "> "
	mdDivider       = "---"
	mdFenceChar     = "`"
	mdMinFenceLen   = 3
	mdBold          = "**"
	mdItalic        = "*"
	mdCodeSpan      = "`"
	mdLinkOpen      = "["
	mdLinkClose     = "]"
	mdHrefOpen      = "("
	mdHrefClose     = ")"
	mdASCIIPunct    = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"
	mdEscape        = `\`
	mdEscapedChars  = "\\*_`[]~"
	mdLineBreak     = "\n"
	mdBlockGap      = ""
	tableViewFormat = "（表: %s）"
	tableViewNoName = "（表）"
)

// ToMarkdown は BlockNote の本文を GFM の Markdown にする。
// ブロックの間は空行で区切る。ただし同じ種類（箇条書き系、番号付き）のリスト項目が続くときは空行を入れない。
// 入れ子の字下げは、親の記号の幅（"- " は 2、"1. " は 3）にする。
// 番号付きリストの番号は、連続する項目ごとに 1 から振り直す。
// 結果は、空でなければ改行で終わる。JSON として壊れているときだけ error を返す。
func ToMarkdown(content json.RawMessage, tableName func(tableID string) string) (string, error) {
	blocks, err := decodeBlocks(content)
	if err != nil {
		return "", err
	}
	lines := markdownWriter{tableName: tableName}.siblings(blocks, "", false)
	if len(lines) == 0 {
		return "", nil
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// EmbeddedTableIDs は、本文に埋め込まれた表の ID を文書順に、重複なしで返す。
// 入れ子の子にある tableView も対象にする。
func EmbeddedTableIDs(content json.RawMessage) ([]string, error) {
	blocks, err := decodeBlocks(content)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	seen := map[string]bool{}
	collectTableIDs(blocks, seen, &ids)
	return ids, nil
}

func collectTableIDs(blocks []any, seen map[string]bool, ids *[]string) {
	for _, raw := range blocks {
		b, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if stringOf(b, keyType) == typeTableView {
			id := stringOf(propsOf(b), propTableID)
			if id != "" && !seen[id] {
				seen[id] = true
				*ids = append(*ids, id)
			}
		}
		collectTableIDs(listOf(b, keyChildren), seen, ids)
	}
}

// decodeBlocks は本文を緩く読む。空は空の本文、配列でない JSON は空の本文として扱う。
func decodeBlocks(content json.RawMessage) ([]any, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(content, &v); err != nil {
		return nil, fmt.Errorf("本文が JSON として読めない: %w", err)
	}
	blocks, _ := v.([]any)
	return blocks, nil
}

func stringOf(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func listOf(m map[string]any, key string) []any {
	l, _ := m[key].([]any)
	return l
}

func propsOf(m map[string]any) map[string]any {
	p, _ := m[keyProps].(map[string]any)
	return p
}

type markdownWriter struct {
	tableName func(tableID string) string
}

// listKind は Markdown のリストとしての種類。同じ種類が続くときだけ、項目の間に空行を入れない。
type listKind int

const (
	notList listKind = iota
	bulletList
	numberedList
	parentList // 直前が親のリスト項目（入れ子の最初）
)

func listKindOf(blockType string) listKind {
	switch blockType {
	case typeBullet, typeCheck, typeToggle:
		return bulletList
	case typeNumbered:
		return numberedList
	}
	return notList
}

// siblings は同じ階層のブロックを行にする。afterList は直前が親のリスト項目であることを表す。
func (w markdownWriter) siblings(blocks []any, indent string, afterList bool) []string {
	var out []string
	prev := notList
	if afterList {
		prev = parentList
	}
	number := 0
	for _, raw := range blocks {
		b, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		blockType := stringOf(b, keyType)
		number = nextNumber(blockType, number)
		kind := listKindOf(blockType)
		isList := kind != notList
		lines, nestIndent := w.block(b, blockType, number)
		if len(lines) > 0 {
			if needsGap(len(out) > 0 || afterList, prev, kind) {
				out = append(out, mdBlockGap)
			}
			out = append(out, indentLines(lines, indent)...)
			prev = kind
		}
		out = append(out, w.children(b, isList, indent, nestIndent, len(out) > 0)...)
		if !isList {
			prev = notList
		}
	}
	return out
}

// needsGap は、直前の要素がある場合に、ブロックの前へ空行を入れるかを返す。
func needsGap(hasPrev bool, prev, kind listKind) bool {
	if !hasPrev {
		return false
	}
	sameList := kind != notList && (prev == parentList || prev == kind)
	return !sameList
}

func nextNumber(blockType string, number int) int {
	if blockType == typeNumbered {
		return number + 1
	}
	return 0
}

// children は子ブロックを行にする。リストの子は入れ子にし、それ以外の子は同じ階層の続きにする。
func (w markdownWriter) children(b map[string]any, isList bool, indent, nestIndent string, hasPrev bool) []string {
	kids := listOf(b, keyChildren)
	if isList {
		return w.siblings(kids, indent+nestIndent, true)
	}
	rest := w.siblings(kids, indent, false)
	if len(rest) > 0 && hasPrev {
		return append([]string{mdBlockGap}, rest...)
	}
	return rest
}

func indentLines(lines []string, indent string) []string {
	if indent == "" {
		return lines
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if l != "" {
			out[i] = indent + l
		}
	}
	return out
}

// block は 1 つのブロックの行と、入れ子の子に付ける字下げを返す。
func (w markdownWriter) block(b map[string]any, blockType string, number int) ([]string, string) {
	text := inlineMarkdown(listOf(b, keyContent))
	props := propsOf(b)
	switch blockType {
	case typeHeading:
		return headingLines(text, props), ""
	case typeBullet, typeToggle:
		return listItemLines(mdBulletMarker, text), strings.Repeat(" ", len(mdBulletMarker))
	case typeNumbered:
		marker := strconv.Itoa(number) + ". "
		return listItemLines(marker, text), strings.Repeat(" ", len(marker))
	case typeCheck:
		marker := mdOpenMarker
		if checked, _ := props[propChecked].(bool); checked {
			marker = mdCheckedMarker
		}
		return listItemLines(marker, text), strings.Repeat(" ", len(mdBulletMarker))
	case typeQuote:
		return prefixLines(mdQuoteMarker, text), ""
	case typeCode:
		return codeLines(plainText(listOf(b, keyContent)), stringOf(props, propLanguage)), ""
	case typeDivider:
		return []string{mdDivider}, ""
	case typeTableView:
		return []string{w.tableViewLine(stringOf(props, propTableID))}, ""
	case typeParagraph:
		return paragraphLines(text), ""
	}
	return paragraphLines(plainText(b)), ""
}

func (w markdownWriter) tableViewLine(tableID string) string {
	if tableID != "" && w.tableName != nil {
		if name := w.tableName(tableID); name != "" {
			return fmt.Sprintf(tableViewFormat, name)
		}
	}
	return tableViewNoName
}

func paragraphLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(text, mdLineBreak)
}

func headingLines(text string, props map[string]any) []string {
	level := minHeadingLevel
	if f, ok := props[propLevel].(float64); ok {
		level = min(max(int(f), minHeadingLevel), maxHeadingLevel)
	}
	return []string{strings.Repeat(mdHeadingMark, level) + " " + text}
}

// listItemLines は、2 行目以降を記号の幅だけ字下げする。
func listItemLines(marker, text string) []string {
	lines := strings.Split(text, mdLineBreak)
	pad := strings.Repeat(" ", len(marker))
	for i := range lines {
		if i == 0 {
			lines[i] = marker + lines[i]
		} else if lines[i] != "" {
			lines[i] = pad + lines[i]
		}
	}
	return lines
}

func prefixLines(prefix, text string) []string {
	lines := strings.Split(text, mdLineBreak)
	for i := range lines {
		lines[i] = strings.TrimRight(prefix+lines[i], " ")
	}
	return lines
}

// codeLines は、本文中の連続したバッククォートより長い柵でコードを囲む。
func codeLines(code, language string) []string {
	fence := strings.Repeat(mdFenceChar, max(mdMinFenceLen, longestRun(code, mdFenceChar)+1))
	info := language
	if language == defaultCodeLanguage {
		info = ""
	}
	lines := []string{fence + info}
	if code != "" {
		lines = append(lines, strings.Split(code, mdLineBreak)...)
	}
	return append(lines, fence)
}

func longestRun(s, char string) int {
	longest, run := 0, 0
	for _, r := range s {
		if string(r) == char {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return longest
}

// inlineMarkdown は inline の content を Markdown にする。
// 対応する style は bold、italic、code とリンクだけで、それ以外は文字だけを残す。
func inlineMarkdown(content []any) string {
	var sb strings.Builder
	for _, raw := range content {
		item, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		switch stringOf(item, keyType) {
		case inlineText:
			sb.WriteString(styledText(stringOf(item, keyText), item[keyStyles]))
		case inlineLink:
			sb.WriteString(mdLinkOpen + inlineMarkdown(listOf(item, keyContent)) + mdLinkClose + mdHrefOpen + stringOf(item, keyHref) + mdHrefClose)
		}
	}
	return sb.String()
}

// styledText は、記号の内側の端に空白があると GFM で強調にならないため、空白を記号の外に出す。
func styledText(text string, rawStyles any) string {
	styles, _ := rawStyles.(map[string]any)
	core := strings.TrimSpace(text)
	if core == "" {
		return text
	}
	lead := text[:strings.Index(text, core)]
	trail := text[len(lead)+len(core):]
	var body string
	if styles[styleCode] == true {
		body = mdCodeSpan + core + mdCodeSpan
	} else {
		body = escapeMarkdown(core)
	}
	if styles[styleItalic] == true {
		body = mdItalic + body + mdItalic
	}
	if styles[styleBold] == true {
		body = mdBold + body + mdBold
	}
	return lead + body + trail
}

func escapeMarkdown(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if strings.ContainsRune(mdEscapedChars, r) {
			sb.WriteString(mdEscape)
		}
		sb.WriteRune(r)
	}
	return sb.String()
}

// plainText は style や構造を捨てて文字だけを取り出す。
func plainText(v any) string {
	switch t := v.(type) {
	case []any:
		var sb strings.Builder
		for _, e := range t {
			sb.WriteString(plainText(e))
		}
		return sb.String()
	case map[string]any:
		if text, ok := t[keyText].(string); ok {
			return text
		}
		return plainText(t[keyContent])
	}
	return ""
}

var (
	headingPattern = regexp.MustCompile(`^(#{1,` + strconv.Itoa(maxImportedHeading) + `}) (.*)$`)
	listPattern    = regexp.MustCompile(`^( *)([-*+]|\d+\.) (.*)$`)
	checkPattern   = regexp.MustCompile(`^\[([ xX])\] (.*)$`)
	dividerPattern = regexp.MustCompile(`^(?:-{3,}|\*{3,}|_{3,})\s*$`)
	fencePattern   = regexp.MustCompile("^(`{3,})\\s*(\\S*)\\s*$")
)

// importedBlock は FromMarkdown が作る BlockNote のブロック。
type importedBlock struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Props    map[string]any   `json:"props"`
	Content  []any            `json:"content"`
	Children []*importedBlock `json:"children"`
}

func newBlock(blockType string, props map[string]any, content []any) *importedBlock {
	if props == nil {
		props = map[string]any{}
	}
	if content == nil {
		content = []any{}
	}
	return &importedBlock{
		ID:       uuid.NewString(),
		Type:     blockType,
		Props:    props,
		Content:  content,
		Children: []*importedBlock{},
	}
}

type importedText struct {
	Type   string          `json:"type"`
	Text   string          `json:"text"`
	Styles map[string]bool `json:"styles"`
}

type importedLink struct {
	Type    string `json:"type"`
	Href    string `json:"href"`
	Content []any  `json:"content"`
}

// listParent は入れ子の親になりうる、直前のリスト項目。
type listParent struct {
	indent int
	block  *importedBlock
}

// FromMarkdown は、AI が書く限られた Markdown を本文にする。
// 対応する構文は、段落、見出し 1〜3、箇条書き、番号付き、チェックリスト、引用、コード、区切り線。
// 字下げしたリスト項目は、直前のより浅い項目の子にする。対応しない構文は段落の文字になる。
func FromMarkdown(md string) (json.RawMessage, error) {
	blocks := []*importedBlock{}
	var parents []listParent
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			i++
			continue
		}
		if m := listPattern.FindStringSubmatch(line); m != nil && !dividerPattern.MatchString(line) {
			parents = addListItem(&blocks, parents, m)
			i++
			continue
		}
		parents = nil
		var b *importedBlock
		b, i = parseBlock(lines, i)
		blocks = append(blocks, b)
	}
	content, err := json.Marshal(blocks)
	if err != nil {
		return nil, fmt.Errorf("本文を JSON にできない: %w", err)
	}
	return content, nil
}

// parseBlock は lines[i] から始まるリスト以外のブロックを 1 つ読み、次の行の位置を返す。
func parseBlock(lines []string, i int) (*importedBlock, int) {
	line := lines[i]
	if m := fencePattern.FindStringSubmatch(line); m != nil {
		return parseCodeBlock(lines, i, m)
	}
	if dividerPattern.MatchString(line) {
		return newBlock(typeDivider, nil, nil), i + 1
	}
	if m := headingPattern.FindStringSubmatch(line); m != nil {
		props := map[string]any{propLevel: len(m[1])}
		return newBlock(typeHeading, props, parseInline(m[2])), i + 1
	}
	if isQuoteLine(line) {
		return parseQuote(lines, i)
	}
	return parseParagraph(lines, i)
}

func parseCodeBlock(lines []string, i int, open []string) (*importedBlock, int) {
	fence, language := open[1], open[2]
	if language == "" {
		language = defaultCodeLanguage
	}
	var body []string
	next := i + 1
	for ; next < len(lines); next++ {
		if isClosingFence(lines[next], fence) {
			next++
			break
		}
		body = append(body, lines[next])
	}
	var content []any
	if code := strings.Join(body, mdLineBreak); code != "" {
		content = []any{importedText{Type: inlineText, Text: code, Styles: map[string]bool{}}}
	}
	return newBlock(typeCode, map[string]any{propLanguage: language}, content), next
}

func isClosingFence(line, openFence string) bool {
	trimmed := strings.TrimSpace(line)
	return len(trimmed) >= len(openFence) && strings.Trim(trimmed, mdFenceChar) == ""
}

func isQuoteLine(line string) bool {
	return strings.HasPrefix(line, strings.TrimRight(mdQuoteMarker, " "))
}

func stripQuote(line string) string {
	return strings.TrimPrefix(strings.TrimPrefix(line, strings.TrimRight(mdQuoteMarker, " ")), " ")
}

func parseQuote(lines []string, i int) (*importedBlock, int) {
	var body []string
	next := i
	for ; next < len(lines) && isQuoteLine(lines[next]); next++ {
		body = append(body, stripQuote(lines[next]))
	}
	return newBlock(typeQuote, nil, parseInline(strings.Join(body, mdLineBreak))), next
}

// parseParagraph は、続く通常の行を改行つきで 1 つの段落にまとめる。
func parseParagraph(lines []string, i int) (*importedBlock, int) {
	body := []string{lines[i]}
	next := i + 1
	for ; next < len(lines) && isParagraphLine(lines[next]); next++ {
		body = append(body, lines[next])
	}
	return newBlock(typeParagraph, nil, parseInline(strings.Join(body, mdLineBreak))), next
}

func isParagraphLine(line string) bool {
	return strings.TrimSpace(line) != "" &&
		!fencePattern.MatchString(line) &&
		!dividerPattern.MatchString(line) &&
		!headingPattern.MatchString(line) &&
		!isQuoteLine(line) &&
		!listPattern.MatchString(line)
}

// addListItem は、字下げの深さで親を決めてリスト項目を加える。
func addListItem(blocks *[]*importedBlock, parents []listParent, m []string) []listParent {
	indent := len(m[1])
	item := newListItem(m[2], m[3])
	for len(parents) > 0 && parents[len(parents)-1].indent >= indent {
		parents = parents[:len(parents)-1]
	}
	if len(parents) == 0 {
		*blocks = append(*blocks, item)
	} else {
		parent := parents[len(parents)-1].block
		parent.Children = append(parent.Children, item)
	}
	return append(parents, listParent{indent: indent, block: item})
}

func newListItem(marker, text string) *importedBlock {
	if strings.HasSuffix(marker, ".") {
		return newBlock(typeNumbered, nil, parseInline(text))
	}
	if c := checkPattern.FindStringSubmatch(text); c != nil {
		props := map[string]any{propChecked: c[1] != " "}
		return newBlock(typeCheck, props, parseInline(c[2]))
	}
	return newBlock(typeBullet, nil, parseInline(text))
}

// parseInline は Markdown の inline を読む。対応するのは、太字、斜体、コード、リンク、ASCII の記号のエスケープ。
// 閉じる記号が無い強調やリンクの記号は、字面として扱う。
func parseInline(s string) []any {
	return parseInlineWithStyles(s, false, false)
}

func parseInlineWithStyles(s string, bold, italic bool) []any {
	p := inlineParser{bold: bold, italic: italic}
	for i := 0; i < len(s); {
		i = p.step(s, i)
	}
	p.flush()
	return p.out
}

type inlineParser struct {
	out          []any
	buf          strings.Builder
	bold, italic bool
}

func (p *inlineParser) styles() map[string]bool {
	styles := map[string]bool{}
	if p.bold {
		styles[styleBold] = true
	}
	if p.italic {
		styles[styleItalic] = true
	}
	return styles
}

func (p *inlineParser) flush() {
	if p.buf.Len() == 0 {
		return
	}
	p.out = append(p.out, importedText{Type: inlineText, Text: p.buf.String(), Styles: p.styles()})
	p.buf.Reset()
}

// step は s[i] から 1 つの要素を読み、次の位置を返す。
func (p *inlineParser) step(s string, i int) int {
	rest := s[i:]
	switch {
	case strings.HasPrefix(rest, mdEscape):
		return p.stepEscape(s, i)
	case strings.HasPrefix(rest, mdCodeSpan):
		if next, ok := p.stepCodeSpan(rest, i); ok {
			return next
		}
	case strings.HasPrefix(rest, mdBold):
		if p.canToggle(rest, mdBold, p.bold) {
			p.flush()
			p.bold = !p.bold
			return i + len(mdBold)
		}
	case strings.HasPrefix(rest, mdItalic):
		if p.canToggle(rest, mdItalic, p.italic) {
			p.flush()
			p.italic = !p.italic
			return i + len(mdItalic)
		}
	case strings.HasPrefix(rest, mdLinkOpen):
		if label, href, size, ok := splitLink(rest); ok {
			p.flush()
			link := importedLink{Type: inlineLink, Href: href, Content: parseInlineWithStyles(label, p.bold, p.italic)}
			p.out = append(p.out, link)
			return i + size
		}
	}
	p.buf.WriteByte(s[i])
	return i + 1
}

// stepEscape は、ASCII の記号の前の `\` だけをエスケープとして読む。
func (p *inlineParser) stepEscape(s string, i int) int {
	if i+1 < len(s) && strings.IndexByte(mdASCIIPunct, s[i+1]) >= 0 {
		p.buf.WriteByte(s[i+1])
		return i + 2
	}
	p.buf.WriteString(mdEscape)
	return i + 1
}

func (p *inlineParser) stepCodeSpan(rest string, i int) (int, bool) {
	end := strings.Index(rest[len(mdCodeSpan):], mdCodeSpan)
	if end < 0 {
		return 0, false
	}
	p.flush()
	styles := p.styles()
	styles[styleCode] = true
	p.out = append(p.out, importedText{Type: inlineText, Text: rest[len(mdCodeSpan) : len(mdCodeSpan)+end], Styles: styles})
	return i + end + 2*len(mdCodeSpan), true
}

// canToggle は、強調の記号を開閉の記号として読めるかを返す。
// 開くのは、直後が空白でなく、閉じる記号が後ろにあるときだけ。
func (p *inlineParser) canToggle(rest, mark string, open bool) bool {
	if open {
		return true
	}
	after := rest[len(mark):]
	if after == "" || strings.TrimSpace(after[:1]) == "" {
		return false
	}
	return strings.Contains(after, mark)
}

// splitLink は "[ラベル](href)" を分け、読んだ長さを返す。
// ラベルは次の `]` までで、その直後が `(` でなければリンクにしない。
func splitLink(s string) (label, href string, size int, ok bool) {
	closeAt := indexUnescaped(s, mdLinkClose)
	if closeAt < 0 || !strings.HasPrefix(s[closeAt+len(mdLinkClose):], mdHrefOpen) {
		return "", "", 0, false
	}
	hrefStart := closeAt + len(mdLinkClose) + len(mdHrefOpen)
	hrefEnd := strings.Index(s[hrefStart:], mdHrefClose)
	if hrefEnd < 0 {
		return "", "", 0, false
	}
	return s[len(mdLinkOpen):closeAt], s[hrefStart : hrefStart+hrefEnd], hrefStart + hrefEnd + len(mdHrefClose), true
}

// indexUnescaped は、バックスラッシュでエスケープされていない sep の位置を返す。
func indexUnescaped(s, sep string) int {
	for i := 0; i < len(s); i++ {
		if strings.HasPrefix(s[i:], mdEscape) {
			i++
			continue
		}
		if strings.HasPrefix(s[i:], sep) {
			return i
		}
	}
	return -1
}
