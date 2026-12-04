//nolint:tagliatelle // XML 字段名遵循 Poppler -bbox-layout 的 XHTML 输出协议。
package compare

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/zc310/ofd/internal/textdoc"
)

type pdfBBoxWord struct {
	Text string  `xml:",chardata"`
	XMin float64 `xml:"xMin,attr"`
	YMin float64 `xml:"yMin,attr"`
	XMax float64 `xml:"xMax,attr"`
	YMax float64 `xml:"yMax,attr"`
}

type pdfBBoxPage struct {
	Width  float64        `xml:"width,attr"`
	Height float64        `xml:"height,attr"`
	Blocks []pdfBBoxBlock `xml:"flow>block"`
}

type pdfBBoxBlock struct {
	Lines []pdfBBoxLine `xml:"line"`
}

type pdfBBoxLine struct {
	Words []pdfBBoxWord `xml:"word"`
}

func (s *pdfSnapshot) extractPage(ctx context.Context, number int) (Page, error) {
	if s.pdfium != nil {
		return s.extractPDFiumPage(ctx, number)
	}
	n := strconv.Itoa(number)
	data, log, err := runPDFTool(ctx, s.tools.text, s.options.MaxTextBytes,
		"-f", n, "-l", n, "-cropbox", "-bbox-layout", "-enc", "UTF-8", s.filename, "-")
	if err != nil {
		return Page{}, err
	}
	s.settings.warn(log)
	var document struct {
		Pages []pdfBBoxPage `xml:"body>doc>page"`
	}
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&document); err != nil {
		return Page{}, fmt.Errorf("解析文字坐标: %w", err)
	}
	if len(document.Pages) != 1 {
		return Page{}, fmt.Errorf("%w: 没有返回唯一页面", errPDFText)
	}
	return s.pageFromBBox(ctx, number, document.Pages[0])
}

func (s *pdfSnapshot) pageFromBBox(ctx context.Context, number int, source pdfBBoxPage) (Page, error) {
	if !finitePDFNumber(source.Width) || !finitePDFNumber(source.Height) || source.Width <= 0 || source.Height <= 0 {
		return Page{}, fmt.Errorf("%w: 页面尺寸无效", errPDFText)
	}
	const pointMM = 25.4 / 72
	page := Page{Number: number, Document: 1, PageInDocument: number, Width: source.Width * pointMM, Height: source.Height * pointMM, Selected: true, Rotation: s.rotations[number]}
	// Poppler 的 bbox 页面尺寸未应用旋转，词坐标和光栅输出则已应用旋转。
	if page.Rotation == 90 || page.Rotation == 270 {
		page.Width, page.Height = page.Height, page.Width
	}
	var text strings.Builder
	var positioned []textdoc.Entry
	offset := 0
	for _, block := range source.Blocks {
		blockStarted := false
		for _, line := range block.Lines {
			if err := ctx.Err(); err != nil {
				return Page{}, err
			}
			lineStarted := false
			for _, word := range line.Words {
				bounds := [4]float64{word.XMin * pointMM, word.YMin * pointMM, word.XMax * pointMM, word.YMax * pointMM}
				if !finitePDFNumber(bounds[0]) || !finitePDFNumber(bounds[1]) || !finitePDFNumber(bounds[2]) || !finitePDFNumber(bounds[3]) || bounds[2] < bounds[0] || bounds[3] < bounds[1] {
					return Page{}, fmt.Errorf("%w: 文字坐标无效", errPDFText)
				}
				if word.Text == "" || s.ignoredWord(number, bounds) {
					continue
				}
				if s.options.pagesOnly {
					positioned = append(positioned, textdoc.Entry{
						Text: word.Text, X: bounds[0], Y: bounds[1],
						Width: bounds[2] - bounds[0], Size: bounds[3] - bounds[1],
					})
					continue
				}
				separator := ""
				switch {
				case text.Len() == 0:
				case !blockStarted:
					separator = "\n\n"
				case lineStarted:
					separator = " "
				case s.options.Profile == "regression":
					separator = "\n"
				default:
					separator = pdfWrapSeparator(text.String(), word.Text)
				}
				text.WriteString(separator)
				offset += len(separator)
				start := offset
				text.WriteString(word.Text)
				offset += utf8.RuneCountInString(word.Text)
				s.words[number] = append(s.words[number], pdfWord{start: start, end: offset, bounds: bounds})
				lineStarted, blockStarted = true, true
			}
		}
	}
	page.Text = text.String()
	if s.options.pagesOnly {
		// 跨格式时与 OFD 共用聚行规则，避免 PDF block 边界造成空行误报。
		var err error
		page.Text, err = textdoc.ReadingText(ctx, positioned)
		if err != nil {
			return Page{}, err
		}
	}
	if err := s.options.dataBudget.take(int64(len(s.words[number])) * 64); err != nil {
		return Page{}, err
	}
	return page, nil
}

// 中文等连续书写文字的段内换行直接连接，避免引入原文不存在的空格。
func pdfWrapSeparator(previous, next string) string {
	last, _ := utf8.DecodeLastRuneInString(previous)
	first, _ := utf8.DecodeRuneInString(next)
	for _, r := range []rune{last, first} {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) {
			return ""
		}
	}
	return " "
}

func (s *pdfSnapshot) ignoredWord(number int, bounds [4]float64) bool {
	x, y := (bounds[0]+bounds[2])/2, (bounds[1]+bounds[3])/2
	for _, region := range s.options.IgnoreRegions {
		if (region.Page == 0 || region.Page == number) && x >= region.X && x < region.X+region.Width && y >= region.Y && y < region.Y+region.Height {
			return true
		}
	}
	return false
}

func pdfTextRegions(base, target *snapshot, change PageChange) []TextRegion {
	var regions []TextRegion
	before, after := 0, 0
	seenBefore, seenAfter := map[int]bool{}, map[int]bool{}
	collect := func(s *snapshot, number, start, end int, side string, seen map[int]bool) {
		words := s.pdf.words[number]
		first := sort.Search(len(words), func(i int) bool { return words[i].end > start })
		for i := first; i < len(words) && words[i].start < end; i++ {
			if !seen[i] {
				regions = append(regions, TextRegion{Side: side, Bounds: words[i].bounds})
				seen[i] = true
			}
		}
	}
	for _, span := range change.TextDiff {
		count := utf8.RuneCountInString(span.Text)
		switch span.Kind {
		case "equal":
			before += count
			after += count
		case "delete":
			collect(base, change.Before, before, before+count, "before", seenBefore)
			before += count
		case "insert":
			collect(target, change.After, after, after+count, "after", seenAfter)
			after += count
		}
	}
	return regions
}
