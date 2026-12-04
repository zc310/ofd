package compare

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const (
	maxPlainTextBytes = 8 << 20
	maxPlainTextLines = 100_000
)

var errTextInput = errors.New("文本输入无效")

// TextSettings 记录参与相同判定的文本规则；编码和 BOM 不参与判定。
type TextSettings struct {
	Normalization string    `json:"normalization"`
	Encodings     [2]string `json:"encodings"`
	Mode          string    `json:"mode"`
	DocumentInput int       `json:"document_input,omitempty"`
	DocumentPages string    `json:"document_pages,omitempty"`
	EmptyPages    []int     `json:"empty_pages,omitempty"`
}

// TextSource 保存快照解码并统一换行后的原文和来源行位置，不虚构文档页。
type TextSource struct {
	Encoding string     `json:"encoding"`
	Lines    []TextLine `json:"lines"`
	// ComparedLines 保存内容模式的比较单元，Lines 始终保留未整理的原文。
	ComparedLines []TextLine `json:"compared_lines"`
}

// TextLine 的 Start、End 是规范化全文中从 0 开始的 Unicode 字符半开区间。
// Text 包含原始行末换行（若有），Number 是从 1 开始的原始行号。
type TextLine struct {
	Number  int          `json:"number"`
	Start   int          `json:"start"`
	End     int          `json:"end"`
	Text    string       `json:"text"`
	Page    int          `json:"page,omitempty"`
	Origins []TextOrigin `json:"origins,omitempty"`
}

// TextOrigin 将比较字符区间映射回原文字符区间和来源行、页；均采用半开区间。
type TextOrigin struct {
	Start       int `json:"start"`
	End         int `json:"end"`
	SourceStart int `json:"source_start"`
	SourceEnd   int `json:"source_end"`
	Line        int `json:"line"`
	Page        int `json:"page,omitempty"`
}

// ReviewLines 返回参与差异判定的文字；复制和原文审阅使用 Lines。
func (s *TextSource) ReviewLines() []TextLine {
	if s.ComparedLines != nil {
		return s.ComparedLines
	}
	return s.Lines
}

// TextLocation 描述比较单元所覆盖的原始行号及文档原始页码。
type TextLocation struct {
	FirstLine int
	LastLine  int
	Pages     []int
}

// Location 返回比较单元的原文位置，number 从 1 开始，越界时返回零值。
func (s *TextSource) Location(number int) TextLocation {
	lines := s.ReviewLines()
	if number < 1 || number > len(lines) {
		return TextLocation{}
	}
	line := lines[number-1]
	location := TextLocation{FirstLine: line.Number, LastLine: line.Number}
	if line.Page > 0 {
		location.Pages = []int{line.Page}
	}
	if len(line.Origins) > 0 {
		location.FirstLine = line.Origins[0].Line
		location.LastLine = line.Origins[len(line.Origins)-1].Line
		for _, origin := range line.Origins {
			if origin.Page > 0 && (len(location.Pages) == 0 || location.Pages[len(location.Pages)-1] != origin.Page) {
				location.Pages = append(location.Pages, origin.Page)
			}
		}
	}
	return location
}

// TextResult 按连续相同或变化的行组织全文差异；达到搜索上限时保留完整原文。
type TextResult struct {
	Blocks   []TextBlock `json:"blocks"`
	Changes  int         `json:"changes"`
	Added    int         `json:"added_lines"`
	Removed  int         `json:"removed_lines"`
	Modified int         `json:"modified_lines"`
	Coarse   bool        `json:"coarse"`
}

// TextBlock 的 Folded 只是建议的初始展示状态，不影响比较结论。
type TextBlock struct {
	Equal  bool      `json:"equal"`
	Folded bool      `json:"folded"`
	Rows   []TextRow `json:"rows"`
}

// TextRow 按来源行号关联两侧文字，0 表示该侧缺行；Spans 保留换行字符。
type TextRow struct {
	Before int        `json:"before,omitempty"`
	After  int        `json:"after,omitempty"`
	Spans  []TextSpan `json:"spans,omitempty"`
	Coarse bool       `json:"coarse,omitempty"`
}

func normalizeTextEncoding(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		value = "auto"
	}
	switch value {
	case "auto", "utf-8", "utf-16le", "utf-16be", "gb18030":
		return value, nil
	default:
		return "", fmt.Errorf("%w: 编码须为 auto、utf-8、utf-16le、utf-16be 或 gb18030", errTextInput)
	}
}

func decodePlainText(data []byte, encoding string) (string, string, error) {
	encoding, err := normalizeTextEncoding(encoding)
	if err != nil {
		return "", "", err
	}
	bom := ""
	switch {
	case bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}):
		bom, data = "utf-8", data[3:]
	case bytes.HasPrefix(data, []byte{0xff, 0xfe, 0, 0}), bytes.HasPrefix(data, []byte{0, 0, 0xfe, 0xff}):
		return "", "", fmt.Errorf("%w: 暂不支持 UTF-32", errTextInput)
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		bom, data = "utf-16le", data[2:]
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		bom, data = "utf-16be", data[2:]
	}
	if encoding == "auto" {
		encoding = bom
		if encoding == "" {
			encoding = "utf-8"
		}
	} else if bom != "" && encoding != bom {
		return "", "", fmt.Errorf("%w: 所选编码与 BOM 不一致", errTextInput)
	}
	var text string
	switch encoding {
	case "utf-8":
		if !utf8.Valid(data) {
			return "", "", fmt.Errorf("%w: 不是有效 UTF-8，请选择实际编码（如 GB18030）", errTextInput)
		}
		text = string(data)
	case "utf-16le", "utf-16be":
		if len(data)%2 != 0 {
			return "", "", fmt.Errorf("%w: UTF-16 字节不完整", errTextInput)
		}
		var order binary.ByteOrder = binary.LittleEndian
		if encoding == "utf-16be" {
			order = binary.BigEndian
		}
		var b strings.Builder
		for i := 0; i < len(data); i += 2 {
			r := rune(order.Uint16(data[i:]))
			if utf16.IsSurrogate(r) {
				if r > 0xdbff || i+3 >= len(data) {
					return "", "", fmt.Errorf("%w: UTF-16 代理项无效", errTextInput)
				}
				next := rune(order.Uint16(data[i+2:]))
				if next < 0xdc00 || next > 0xdfff {
					return "", "", fmt.Errorf("%w: UTF-16 代理项无效", errTextInput)
				}
				r = utf16.DecodeRune(r, next)
				i += 2
			}
			b.WriteRune(r)
		}
		text = b.String()
	case "gb18030":
		decoded, decodeErr := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
		if decodeErr != nil {
			return "", "", fmt.Errorf("%w: GB18030 编码无效或含无法解码的字符", errTextInput)
		}
		if bytes.Contains(decoded, []byte("\ufffd")) {
			// 解码器用替代字符表示坏字节；往返检查允许原文自身包含 U+FFFD。
			encoded, encodeErr := simplifiedchinese.GB18030.NewEncoder().Bytes(decoded)
			if encodeErr != nil || !bytes.Equal(encoded, data) {
				return "", "", fmt.Errorf("%w: GB18030 编码无效或含无法解码的字符", errTextInput)
			}
		}
		text = string(decoded)
	}
	if strings.ContainsRune(text, 0) {
		return "", "", fmt.Errorf("%w: 含 NUL 字符，请检查文件类型或选择实际编码", errTextInput)
	}
	if len(text) > maxPlainTextBytes {
		return "", "", fmt.Errorf("%w: 解码文字超过 8 MiB", errTextInput)
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), encoding, nil
}

func openTextSnapshot(ctx context.Context, path, encoding string, options Options) (Input, error) {
	if options.progress != nil {
		options.progress(PDFProgress{Stage: "snapshot", Path: path})
	}
	if err := ctx.Err(); err != nil {
		return Input{}, err
	}
	f, err := os.Open(path)
	if err != nil {
		return Input{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Input{}, err
	}
	if !info.Mode().IsRegular() {
		return Input{}, fmt.Errorf("%w: 输入不是普通文件", errTextInput)
	}
	dir, err := os.MkdirTemp("", "text-compare-")
	if err != nil {
		return Input{}, err
	}
	defer os.RemoveAll(dir)
	snapshotPath := filepath.Join(dir, "input")
	input := Input{Name: path, Format: "txt"}
	input.Size, input.SHA256, err = copySnapshotInput(ctx, f, snapshotPath, maxPlainTextBytes, errTextInput)
	if err != nil {
		return Input{}, err
	}
	data, err := os.ReadFile(snapshotPath)
	if err != nil {
		return Input{}, err
	}
	text, actual, err := decodePlainText(data, encoding)
	if err != nil {
		return Input{}, err
	}
	input.Text = &TextSource{Encoding: actual, Lines: []TextLine{}}
	offset := 0
	for text != "" {
		if err := ctx.Err(); err != nil {
			return Input{}, err
		}
		if len(input.Text.Lines) == maxPlainTextLines {
			return Input{}, fmt.Errorf("%w: 超过 100000 行", errTextInput)
		}
		n := strings.IndexByte(text, '\n') + 1
		if n == 0 {
			n = len(text)
		}
		line := text[:n]
		end := offset + utf8.RuneCountInString(line)
		input.Text.Lines = append(input.Text.Lines, TextLine{Number: len(input.Text.Lines) + 1, Start: offset, End: end, Text: line})
		offset, text = end, text[n:]
	}
	if err := reserveData(options, input); err != nil {
		return Input{}, err
	}
	return input, ctx.Err()
}

func textPair(ctx context.Context, paths []string, options Options, selected DocumentPairOptions) (*Report, error) {
	encodings := selected.TextEncodings
	for i, encoding := range encodings {
		var err error
		encodings[i], err = normalizeTextEncoding(encoding)
		if err != nil {
			return nil, err
		}
	}
	options.Visual, options.previewUnchanged = false, false
	options, err := normalizeOptions(options)
	if err != nil {
		return nil, err
	}
	options.DPI, options.PageMatch = 0, ""
	report := newReport(paths, options)
	mode, err := normalizeTextMode(selected.TextMode)
	if err != nil {
		return nil, err
	}
	if mode == "" {
		mode = "strict"
	}
	report.Text = &TextSettings{Normalization: "bom-and-line-endings", Encodings: encodings, Mode: mode}
	if mode == "content" {
		report.Text.Normalization = "layout-whitespace-and-line-breaks"
	}
	for i, path := range paths {
		report.Inputs[i], err = openTextSnapshot(ctx, path, encodings[i], options)
		if err != nil {
			return nil, fmt.Errorf("读取 %q: %w", path, err)
		}
		if mode == "content" {
			if err := prepareTextContent(ctx, report.Inputs[i].Text); err != nil {
				return nil, err
			}
			if err := reserveData(options, report.Inputs[i].Text.ComparedLines); err != nil {
				return nil, err
			}
		}
	}
	if options.progress != nil {
		options.progress(PDFProgress{Stage: "compare"})
	}
	result, err := compareTextSources(ctx, report.Inputs[0].Text, report.Inputs[1].Text)
	if err != nil {
		return nil, err
	}
	equal := result.Changes == 0
	report.Comparisons = []Comparison{{Target: 2, Equal: equal, PagesEqual: equal, Text: result}}
	if err := reserveData(options, result); err != nil {
		return nil, err
	}
	return report, ctx.Err()
}

func compareTextSources(ctx context.Context, before, after *TextSource) (*TextResult, error) {
	// 比较副本只替换行视图，原始来源文字仍保留在报告中。
	before = &TextSource{Lines: before.ReviewLines()}
	after = &TextSource{Lines: after.ReviewLines()}
	// 行 ID 跳过 Unicode 代理区，避免大量不同行被字符串转换为同一个替代字符。
	ids := map[string]rune{}
	encode := func(source *TextSource) string {
		out := make([]rune, len(source.Lines))
		for i, line := range source.Lines {
			key := strings.TrimSuffix(line.Text, "\n")
			id, ok := ids[key]
			if !ok {
				id = rune(len(ids) + 1)
				if id >= 0xd800 {
					id += 0x800
				}
				ids[key] = id
			}
			out[i] = id
		}
		return string(out)
	}
	a, b := encode(before), encode(after)
	work := maxTextDiffWork
	spans, coarse, err := textDifferencesBudget(ctx, a, b, &work)
	if err != nil {
		return nil, err
	}
	if a == b && a != "" {
		spans = []TextSpan{{Kind: "equal", Text: a}}
	}
	result := &TextResult{Blocks: []TextBlock{}, Coarse: coarse}
	ai, bi := 0, 0
	var pendingA, pendingB []int
	appendRows := func(equal bool, rows []TextRow) {
		if len(rows) == 0 {
			return
		}
		if n := len(result.Blocks); n > 0 && result.Blocks[n-1].Equal == equal {
			result.Blocks[n-1].Rows = append(result.Blocks[n-1].Rows, rows...)
		} else {
			result.Blocks = append(result.Blocks, TextBlock{Equal: equal, Rows: rows})
			if !equal {
				result.Changes++
			}
		}
	}
	flush := func() error {
		if len(pendingA)+len(pendingB) == 0 {
			return nil
		}
		for i := range max(len(pendingA), len(pendingB)) {
			if err := ctx.Err(); err != nil {
				return err
			}
			row := TextRow{}
			var x, y string
			if i < len(pendingA) {
				row.Before = pendingA[i] + 1
				x = before.Lines[pendingA[i]].Text
			}
			if i < len(pendingB) {
				row.After = pendingB[i] + 1
				y = after.Lines[pendingB[i]].Text
			}
			if row.Before > 0 && row.After > 0 && x == y {
				appendRows(true, []TextRow{row})
				continue
			}
			row.Spans, row.Coarse, err = textDifferencesBudget(ctx, x, y, &work)
			if err != nil {
				return err
			}
			result.Coarse = result.Coarse || row.Coarse
			switch {
			case row.Before == 0:
				result.Added++
			case row.After == 0:
				result.Removed++
			default:
				result.Modified++
			}
			appendRows(false, []TextRow{row})
		}
		pendingA, pendingB = nil, nil
		return nil
	}
	for _, span := range spans {
		n := utf8.RuneCountInString(span.Text)
		switch span.Kind {
		case "delete":
			for range n {
				pendingA = append(pendingA, ai)
				ai++
			}
		case "insert":
			for range n {
				pendingB = append(pendingB, bi)
				bi++
			}
		case "equal":
			if err := flush(); err != nil {
				return nil, err
			}
			rows := make([]TextRow, 0, n)
			for range n {
				if before.Lines[ai].Text != after.Lines[bi].Text {
					// 行末换行影响结论，但不应破坏末行文字的对齐。
					appendRows(true, rows)
					rows = nil
					pendingA, pendingB = []int{ai}, []int{bi}
					if err := flush(); err != nil {
						return nil, err
					}
				} else {
					rows = append(rows, TextRow{Before: ai + 1, After: bi + 1})
				}
				ai++
				bi++
			}
			appendRows(true, rows)
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	blocks := make([]TextBlock, 0, len(result.Blocks))
	for _, block := range result.Blocks {
		if n := len(block.Rows); block.Equal && n > 8 {
			blocks = append(blocks, TextBlock{Equal: true, Rows: block.Rows[:3]},
				TextBlock{Equal: true, Folded: true, Rows: block.Rows[3 : n-3]}, TextBlock{Equal: true, Rows: block.Rows[n-3:]})
		} else {
			blocks = append(blocks, block)
		}
	}
	result.Blocks = blocks
	return result, ctx.Err()
}
