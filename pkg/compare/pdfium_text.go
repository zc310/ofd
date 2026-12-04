package compare

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/zc310/ofd/internal/textdoc"
)

// pdfiumPageBox 保存 PDF 用户坐标中的页面框，原点为 MediaBox 左下角。
type pdfiumPageBox struct {
	left, bottom, right, top float64
}

type pdfiumGlyph struct {
	text                     string
	left, bottom, right, top float64
	size                     float64
}

// pdfiumWord 是在原始页面坐标系中按空白和行列位置切分出的词。
// spaceBefore 记录词前是否有显式空白，供同一行词之间恢复空格。
type pdfiumWord struct {
	text                     string
	left, bottom, right, top float64
	size                     float64
	spaceBefore              bool
}

// extractPDFiumPage 使用 PDFium 的结构化字符坐标构造页面文字和词边界。
// 字符坐标以 MediaBox 左下角为原点，不受 CropBox 和页面旋转影响；
// 输出边界再按可见页面左上角映射为毫米。
func (s *pdfSnapshot) extractPDFiumPage(ctx context.Context, number int) (Page, error) {
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	if s.pdfium == nil || s.pdfium.instance == nil {
		return Page{}, fmt.Errorf("%w: PDFium 文档未打开", errPDFText)
	}
	request := s.pageRequest(number)
	size, err := s.pdfium.instance.GetPageSize(&requests.GetPageSize{Page: request})
	if err != nil {
		return Page{}, pdfiumContextError(ctx, fmt.Errorf("读取第 %d 页尺寸: %w", number, err))
	}
	if !finitePDFNumber(size.Width) || !finitePDFNumber(size.Height) || size.Width <= 0 || size.Height <= 0 {
		return Page{}, fmt.Errorf("%w: 页面尺寸无效", errPDFText)
	}
	box, err := s.pdfiumPageBox(ctx, request, s.rotations[number], size)
	if err != nil {
		return Page{}, err
	}
	text, err := s.pdfium.instance.GetPageTextStructured(&requests.GetPageTextStructured{
		Page: request, Mode: requests.GetPageTextStructuredModeChars,
	})
	if err != nil {
		return Page{}, pdfiumContextError(ctx, fmt.Errorf("提取第 %d 页文字: %w", number, err))
	}
	if text == nil {
		return Page{}, fmt.Errorf("%w: PDFium 没有返回文字结构", errPDFText)
	}
	if int64(len(text.Chars)) > s.options.MaxTextBytes {
		return Page{}, fmt.Errorf("%w: 第 %d 页字符数超过文字限制", errPDFLimit, number)
	}
	words, err := s.pdfiumWords(ctx, text.Chars)
	if err != nil {
		return Page{}, err
	}
	return s.pdfiumPage(ctx, number, size.Width, size.Height, box, words)
}

// pdfiumPageBox 返回裁剪框；没有显式 CropBox 或 MediaBox 时依次退回
// 页面边界和 GetPageSize。继承的 MediaBox 只能通过页面边界获取。
func (s *pdfSnapshot) pdfiumPageBox(ctx context.Context, page requests.Page, rotation int, size *responses.GetPageSize) (pdfiumPageBox, error) {
	if crop, err := s.pdfium.instance.FPDFPage_GetCropBox(&requests.FPDFPage_GetCropBox{Page: page}); err == nil {
		box := pdfiumPageBox{left: float64(crop.Left), bottom: float64(crop.Bottom), right: float64(crop.Right), top: float64(crop.Top)}
		if validPDFiumPageBox(box) {
			return box, nil
		}
	}
	if media, err := s.pdfium.instance.FPDFPage_GetMediaBox(&requests.FPDFPage_GetMediaBox{Page: page}); err == nil {
		box := pdfiumPageBox{left: float64(media.Left), bottom: float64(media.Bottom), right: float64(media.Right), top: float64(media.Top)}
		if validPDFiumPageBox(box) {
			return box, nil
		}
	}
	if bounded, err := s.pdfium.instance.FPDF_GetPageBoundingBox(&requests.FPDF_GetPageBoundingBox{Page: page}); err == nil {
		rect := bounded.Rect
		box := pdfiumPageBox{left: float64(rect.Left), bottom: float64(rect.Bottom), right: float64(rect.Right), top: float64(rect.Top)}
		if validPDFiumPageBox(box) {
			return box, nil
		}
	}
	width, height := size.Width, size.Height
	if rotation == 90 || rotation == 270 {
		width, height = height, width
	}
	box := pdfiumPageBox{right: width, top: height}
	if !validPDFiumPageBox(box) {
		return pdfiumPageBox{}, pdfiumContextError(ctx, fmt.Errorf("%w: 页面边界无效", errPDFText))
	}
	return box, nil
}

func validPDFiumPageBox(box pdfiumPageBox) bool {
	return finitePDFNumber(box.left) && finitePDFNumber(box.bottom) && finitePDFNumber(box.right) && finitePDFNumber(box.top) &&
		box.right > box.left && box.top > box.bottom
}

// pdfiumWords 按字符流顺序切词。PDFium 会在相邻文本对象之间插入 \r\n，
// 因此控制字符只作为潜在分隔，行边界仍由几何位置判断，避免把同一行拆开。
func (s *pdfSnapshot) pdfiumWords(ctx context.Context, chars []*responses.GetPageTextStructuredChar) ([]pdfiumWord, error) {
	words := make([]pdfiumWord, 0, len(chars)/4+1)
	var current *pdfiumWord
	pendingSpace := false
	var textBytes int64
	finish := func() {
		if current != nil && current.text != "" {
			words = append(words, *current)
		}
		current = nil
	}
	for _, char := range chars {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if char == nil || char.Text == "" {
			continue
		}
		textBytes += int64(len(char.Text))
		if textBytes > s.options.MaxTextBytes {
			return nil, fmt.Errorf("%w: 文字超过限制", errPDFLimit)
		}
		value, _ := utf8.DecodeRuneInString(char.Text)
		if value == utf8.RuneError && len(char.Text) == 1 {
			return nil, fmt.Errorf("%w: 字符编码无效", errPDFText)
		}
		if unicode.IsControl(value) || unicode.IsSpace(value) {
			if current != nil {
				pendingSpace = true
			}
			continue
		}
		position := char.PointPosition
		if !finitePDFNumber(position.Left) || !finitePDFNumber(position.Bottom) ||
			!finitePDFNumber(position.Right) || !finitePDFNumber(position.Top) ||
			position.Right < position.Left || position.Top < position.Bottom {
			return nil, fmt.Errorf("%w: 字符坐标无效", errPDFText)
		}
		glyph := pdfiumGlyph{
			text: char.Text, left: position.Left, bottom: position.Bottom,
			right: position.Right, top: position.Top,
		}
		glyph.size = math.Max(glyph.top-glyph.bottom, glyph.right-glyph.left)
		if !finitePDFNumber(glyph.size) {
			return nil, fmt.Errorf("%w: 字符坐标无效", errPDFText)
		}
		if glyph.size == 0 {
			// 组合附加符等无独立包围盒的字符直接附着到当前词。
			if current != nil {
				current.text += glyph.text
			}
			continue
		}
		sameLine := current != nil && pdfiumSameLine(*current, glyph)
		vertical := current != nil && !sameLine && pdfiumVerticallyAligned(*current, glyph)
		if current != nil && !sameLine && !vertical {
			finish()
			pendingSpace = false
		}
		// PDFium 会为词间距插入（可能是零宽的）空格字符。按显式空白切词，
		// 不按字符间的字距切分，避免把 File、world! 等按紧排拆开。
		if current != nil && pendingSpace {
			finish()
		}
		if current == nil {
			current = &pdfiumWord{
				text: glyph.text, left: glyph.left, bottom: glyph.bottom,
				right: glyph.right, top: glyph.top, size: glyph.size, spaceBefore: pendingSpace,
			}
			pendingSpace = false
		} else {
			current.text += glyph.text
			current.left = math.Min(current.left, glyph.left)
			current.bottom = math.Min(current.bottom, glyph.bottom)
			current.right = math.Max(current.right, glyph.right)
			current.top = math.Max(current.top, glyph.top)
			current.size = math.Max(current.size, glyph.size)
		}
	}
	finish()
	if len(words) == 0 {
		return nil, nil
	}
	return pdfiumOrderWords(words), nil
}

func (w pdfiumWord) glyph() pdfiumGlyph {
	return pdfiumGlyph{text: w.text, left: w.left, bottom: w.bottom, right: w.right, top: w.top, size: w.size}
}

// pdfiumVerticallyAligned 判断字符是否沿同一竖排文字列向下或向上延续。
func pdfiumVerticallyAligned(word pdfiumWord, glyph pdfiumGlyph) bool {
	width := math.Min(word.right-word.left, glyph.right-glyph.left)
	if width <= 0 {
		return false
	}
	overlap := math.Min(word.right, glyph.right) - math.Max(word.left, glyph.left)
	if overlap < width*0.5 {
		return false
	}
	size := math.Max(word.size, glyph.size)
	gap := math.Max(word.bottom-glyph.top, glyph.bottom-word.top)
	return gap <= size*0.8
}

// pdfiumOrderWords 将内容流顺序重排为可见阅读顺序。普通横排按行从上到下、
// 行内从左到右；竖排按列从右到左、列内从上到下。希伯来文等从右向左书写的
// 行保留字符流顺序，避免按左边界翻转逻辑顺序。
func pdfiumOrderWords(words []pdfiumWord) []pdfiumWord {
	if len(words) < 2 {
		return words
	}
	type line struct {
		indexes []int
		bounds  pdfiumWord
		rtl     bool
	}
	var lines []line
	for i := range words {
		placed := false
		for j := range lines {
			if pdfiumSameLine(lines[j].bounds, words[i].glyph()) || pdfiumVerticallyAligned(lines[j].bounds, words[i].glyph()) {
				lines[j].indexes = append(lines[j].indexes, i)
				lines[j].bounds.left = math.Min(lines[j].bounds.left, words[i].left)
				lines[j].bounds.bottom = math.Min(lines[j].bounds.bottom, words[i].bottom)
				lines[j].bounds.right = math.Max(lines[j].bounds.right, words[i].right)
				lines[j].bounds.top = math.Max(lines[j].bounds.top, words[i].top)
				lines[j].bounds.size = math.Max(lines[j].bounds.size, words[i].size)
				lines[j].rtl = lines[j].rtl || pdfiumRTL(words[i].text)
				placed = true
				break
			}
		}
		if !placed {
			lines = append(lines, line{indexes: []int{i}, bounds: words[i], rtl: pdfiumRTL(words[i].text)})
		}
	}
	vertical := func(bounds pdfiumWord) bool {
		return bounds.top-bounds.bottom > (bounds.right-bounds.left)*1.5
	}
	sort.SliceStable(lines, func(i, j int) bool {
		a, b := lines[i].bounds, lines[j].bounds
		aVertical, bVertical := vertical(a), vertical(b)
		if aVertical && bVertical && math.Abs(a.top-b.top) <= math.Max(a.size, b.size) {
			// 同一顶部的多个竖排列按传统从右向左排列。
			return a.left > b.left
		}
		if math.Abs(a.top-b.top) > math.Max(a.size, b.size)*0.5 {
			return a.top > b.top
		}
		return a.left < b.left
	})
	ordered := make([]pdfiumWord, 0, len(words))
	for _, current := range lines {
		indexes := current.indexes
		if !current.rtl {
			if vertical(current.bounds) {
				sort.SliceStable(indexes, func(i, j int) bool { return words[indexes[i]].top > words[indexes[j]].top })
			} else {
				sort.SliceStable(indexes, func(i, j int) bool { return words[indexes[i]].left < words[indexes[j]].left })
			}
		}
		for _, index := range indexes {
			ordered = append(ordered, words[index])
		}
	}
	return ordered
}

func pdfiumRTL(text string) bool {
	for _, r := range text {
		if unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac, unicode.Thaana, unicode.Nko) {
			return true
		}
	}
	return false
}

// pdfiumSameLine 通过字符底部和纵向重叠判断是否仍在同一行。
func pdfiumSameLine(word pdfiumWord, glyph pdfiumGlyph) bool {
	size := math.Max(word.size, glyph.size)
	if size <= 0 {
		return true
	}
	if math.Abs(word.bottom-glyph.bottom) <= size*0.5 {
		return true
	}
	height := math.Min(word.top-word.bottom, glyph.top-glyph.bottom)
	if height <= 0 {
		return false
	}
	overlap := math.Min(word.top, glyph.top) - math.Max(word.bottom, glyph.bottom)
	return overlap >= height*0.5
}

func (s *pdfSnapshot) pdfiumPage(ctx context.Context, number int, width, height float64, crop pdfiumPageBox, words []pdfiumWord) (Page, error) {
	const pointMM = 25.4 / 72
	page := Page{
		Number: number, Document: 1, PageInDocument: number,
		Width: width * pointMM, Height: height * pointMM, Selected: true, Rotation: s.rotations[number],
	}
	var text strings.Builder
	var positioned []textdoc.Entry
	var previous *pdfiumWord
	offset := 0
	for i := range words {
		if err := ctx.Err(); err != nil {
			return Page{}, err
		}
		word := &words[i]
		bounds := s.pdfiumVisibleBounds(*word, crop, page.Rotation)
		if !finitePDFNumber(bounds[0]) || !finitePDFNumber(bounds[1]) || !finitePDFNumber(bounds[2]) || !finitePDFNumber(bounds[3]) ||
			bounds[2] < bounds[0] || bounds[3] < bounds[1] {
			return Page{}, fmt.Errorf("%w: 文字坐标无效", errPDFText)
		}
		if bounds[2] <= 0 || bounds[3] <= 0 || bounds[0] >= page.Width || bounds[1] >= page.Height {
			continue
		}
		if s.ignoredWord(number, bounds) {
			continue
		}
		if s.options.pagesOnly {
			positioned = append(positioned, textdoc.Entry{
				Text: word.text, X: bounds[0], Y: bounds[1],
				Width: bounds[2] - bounds[0], Size: word.size * pointMM,
			})
			continue
		}
		separator := ""
		if previous != nil {
			separator = s.pdfiumSeparator(previous, word)
		}
		if separator != "" {
			text.WriteString(separator)
			offset += utf8.RuneCountInString(separator)
		}
		start := offset
		text.WriteString(word.text)
		offset += utf8.RuneCountInString(word.text)
		s.words[number] = append(s.words[number], pdfWord{start: start, end: offset, bounds: bounds})
		previous = word
	}
	page.Text = text.String()
	if s.options.pagesOnly {
		// 跨格式与 OFD 共用聚行规则，忽略 PDFium 文本对象边界。
		var err error
		page.Text, err = textdoc.ReadingText(ctx, positioned)
		if err != nil {
			return Page{}, err
		}
	}
	if int64(len(page.Text)) > s.options.MaxTextBytes {
		return Page{}, fmt.Errorf("%w: 重建文字超过限制", errPDFLimit)
	}
	if err := s.options.dataBudget.take(int64(len(s.words[number])) * 64); err != nil {
		return Page{}, err
	}
	return page, nil
}

// pdfiumSeparator 根据原始页面坐标判定词间空格、换行或段落。
func (s *pdfSnapshot) pdfiumSeparator(previous, next *pdfiumWord) string {
	vertical := previous.top-previous.bottom > (previous.right-previous.left)*1.5 &&
		next.top-next.bottom > (next.right-next.left)*1.5 &&
		pdfiumVerticallyAligned(*previous, next.glyph())
	if pdfiumSameLine(*previous, next.glyph()) || vertical {
		gap := next.left - previous.right
		size := math.Max(0.1, math.Min(previous.size, next.size))
		if next.spaceBefore || gap > size*0.2 {
			return pdfWrapSeparator(previous.text, next.text)
		}
		return ""
	}
	// 段落间距按两行包围盒之间的空白判断，普通行距保持在同一段。
	height := math.Max(previous.top-previous.bottom, next.top-next.bottom)
	gap := math.Max(previous.bottom-next.top, next.bottom-previous.top)
	if height > 0 && gap > height*0.75 {
		return "\n\n"
	}
	if s.options.Profile == "regression" {
		return "\n"
	}
	return pdfWrapSeparator(previous.text, next.text)
}

// pdfiumVisibleBounds 把 MediaBox 用户坐标映射为旋转后可见页面左上角的毫米边界。
func (s *pdfSnapshot) pdfiumVisibleBounds(word pdfiumWord, crop pdfiumPageBox, rotation int) [4]float64 {
	const pointMM = 25.4 / 72
	width, height := crop.right-crop.left, crop.top-crop.bottom
	u0, u1 := word.left-crop.left, word.right-crop.left
	v0, v1 := word.bottom-crop.bottom, word.top-crop.bottom
	mapPoint := func(u, v float64) (float64, float64) {
		switch rotation {
		case 90:
			return v, u
		case 180:
			return width - u, v
		case 270:
			return height - v, width - u
		default:
			return u, height - v
		}
	}
	x0, y0 := mapPoint(u0, v1)
	x1, y1 := mapPoint(u1, v0)
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	return [4]float64{x0 * pointMM, y0 * pointMM, x1 * pointMM, y1 * pointMM}
}
