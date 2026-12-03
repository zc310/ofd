package report

import (
	"fmt"
	"math"
	"strings"

	"github.com/go-text/typesetting/segmenter"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
)

// TreeNode 是报告树中的一个节点，Text 不包含缩进或连接符。
type TreeNode struct {
	Text string
	// Detail 是名称后的小号灰色补充文字；括号等分隔符由调用方提供。
	Detail   string
	Children []TreeNode
}

type treeRow struct {
	text      string
	detail    string
	ancestors []bool
	last      bool
	depth     int
}

type treeLine struct {
	text, detail string
	textWidth    float64
}

// Tree 添加带浅灰圆角背景的矢量树形列表，节点文字仍可搜索。
// 长文字按剩余宽度换行，逐行参与分页；深层树缩小缩进，至少保留半个版心显示文字。
func (b *Builder) Tree(root TreeNode) {
	if b.err != nil {
		return
	}
	style := b.Document.Options.Theme.Body
	f, ok := b.fonts[style.Font]
	if !ok {
		b.err = fmt.Errorf("%w: %q", errFontNotRegistered, style.Font)
		return
	}
	rows := []treeRow{{text: root.Text, detail: root.Detail}}
	maxDepth := 0
	var visit func(TreeNode, []bool, bool)
	visit = func(node TreeNode, ancestors []bool, last bool) {
		if b.err != nil {
			return
		}
		if b.err = b.ctx.Err(); b.err != nil {
			return
		}
		depth := len(ancestors) + 1
		maxDepth = max(maxDepth, depth)
		rows = append(rows, treeRow{text: node.Text, detail: node.Detail, ancestors: append([]bool(nil), ancestors...), last: last, depth: depth})
		next := append(append([]bool(nil), ancestors...), !last)
		for i, child := range node.Children {
			visit(child, next, i == len(node.Children)-1)
		}
	}
	for i, child := range root.Children {
		visit(child, nil, i == len(root.Children)-1)
	}
	step := 4.0
	if maxDepth > 0 {
		step = math.Min(step, (Width/2-2*treePaddingX)/float64(maxDepth))
	}
	var buffer sfnt.Buffer
	size := style.Size * 25.4 / 72
	metrics, err := f.Face.Metrics(&buffer, 64000, font.HintingNone)
	if err != nil {
		b.err = err
		return
	}
	textHeight := math.Max(size*style.LineHeight, float64(metrics.Ascent+metrics.Descent)/64000*size)
	height := textHeight + 2*treePaddingY
	baseline := (textHeight + float64(metrics.Ascent-metrics.Descent)/64000*size) / 2
	start := len(b.Document.Blocks)
	panelName := fmt.Sprintf("__report_tree_panel_%d", start)
	if b.treePanels == nil {
		b.treePanels = make(map[string]bool)
	}
	b.treePanels[panelName] = true
	for _, row := range rows {
		if b.err != nil {
			return
		}
		indent := treePaddingX + float64(row.depth)*step
		width := Width - treePaddingX - indent
		var lines []treeLine
		lines, b.err = b.treeNodeLines(f, row, style.Size, width)
		if b.err != nil {
			return
		}
		for i, line := range lines {
			items := make([]creator.Item, 0, 4)
			// 行背景同时标记最终分页后的区域边界，Build 将同页连续行合并成一个面板。
			items = append(items, treePanelRow(panelName, height))
			if path, ok := treeBranches(row, step, height, i == 0); ok {
				path.X = treePaddingX
				items = append(items, path)
			}
			// 空节点也占一行；Value 简写由 flow 按同一字体度量居中，保留下伸部。
			if line.text == "" && line.detail == "" {
				line.text = " "
			}
			if line.text != "" {
				items = append(items, creator.Text{X: indent, Y: treePaddingY, Width: width, Height: textHeight,
					Size: size, Font: style.Font, Value: line.text, FillColor: style.Color})
			}
			if line.detail != "" {
				zero := 0.0
				items = append(items, creator.Text{X: indent + line.textWidth, Y: treePaddingY, Width: width - line.textWidth, Height: textHeight,
					Size: size * treeDetailScale, Font: style.Font, FillColor: &Muted,
					TextCodes: []creator.TextCode{{Value: line.detail, X: &zero, Y: &baseline}}})
			}
			lineStyle := style
			lineStyle.SpaceBefore, lineStyle.SpaceAfter = 0, 0
			lineStyle.Set |= flow.StyleSpaceBefore | flow.StyleSpaceAfter
			b.Document.Blocks = append(b.Document.Blocks, flow.Block{Kind: "fixed", Style: &lineStyle,
				Fixed: &flow.Fixed{Width: Width, Height: height, Items: items}})
		}
	}
	// 避免根节点单独留在页底，或整棵树只剩最后一行落在续页。
	if len(b.Document.Blocks)-start > 1 {
		b.Document.Blocks[start].KeepWithNext = true
		b.Document.Blocks[len(b.Document.Blocks)-2].KeepWithNext = true
	}
}

const (
	treeDetailScale = 0.85
	treePaddingX    = 2.0
	treePaddingY    = 0.8
)

// 短补充文字尽量整体跟在名称后；空间不足时另起一行，长补充文字继续按实际字号换行。
func (b *Builder) treeNodeLines(f Font, row treeRow, size, width float64) ([]treeLine, error) {
	names, err := b.treeTextLines(f, row.text, size, width)
	if err != nil {
		return nil, err
	}
	lines := make([]treeLine, 0, len(names))
	for _, name := range names {
		lines = append(lines, treeLine{text: name})
	}
	if row.detail == "" {
		return lines, nil
	}
	details, err := b.treeTextLines(f, row.detail, size*treeDetailScale, width)
	if err != nil {
		return nil, err
	}
	last := &lines[len(lines)-1]
	if len(details) == 1 {
		detail := details[0]
		if last.text != "" {
			detail = " " + detail
		}
		nameWidth, err := b.treeTextWidth(f, last.text, size)
		if err != nil {
			return nil, err
		}
		detailWidth, err := b.treeTextWidth(f, detail, size*treeDetailScale)
		if err != nil {
			return nil, err
		}
		if nameWidth+detailWidth <= width {
			last.detail, last.textWidth = detail, nameWidth
			return lines, nil
		}
	}
	for _, detail := range details {
		lines = append(lines, treeLine{detail: detail})
	}
	return lines, nil
}

// treeBranches 使用 GB/T 33190—2016 §9.1 表 36 的 M/L 操作绘制树枝。
// 每行独立延续尚未结束的祖先竖线；末节点的竖线在首行中点结束。
func treeBranches(row treeRow, step, height float64, first bool) (creator.Path, bool) {
	var data strings.Builder
	for i, continuing := range row.ancestors {
		if continuing {
			x := (float64(i) + 0.5) * step
			fmt.Fprintf(&data, "M %g 0 L %g %g ", x, x, height)
		}
	}
	if row.depth > 0 {
		x := (float64(row.depth) - 0.5) * step
		if first {
			bottom := height
			if row.last {
				bottom /= 2
			}
			fmt.Fprintf(&data, "M %g 0 L %g %g M %g %g L %g %g ",
				x, x, bottom, x, height/2, float64(row.depth)*step-step/5, height/2)
		} else if !row.last {
			fmt.Fprintf(&data, "M %g 0 L %g %g ", x, x, height)
		}
	}
	// GB/T 33190—2016 §8.4：每行四个虚线周期，使相邻行的线段和间隔保持连续。
	return creator.Path{Width: math.Max(step, float64(row.depth)*step), Height: height,
		Data: strings.TrimSpace(data.String()), Stroke: true, LineWidth: math.Min(0.18, step/4),
		DashPattern: []float64{height * 0.15, height * 0.1}, StrokeColor: &Muted}, data.Len() > 0
}

// 先复用报告的缺字转义及超长片段处理，再按 UAX #14 断点组合实际文字行。
func (b *Builder) treeTextLines(f Font, text string, size, width float64) ([]string, error) {
	prepared, err := f.PrepareText(b.ctx, text, size, width)
	if err != nil {
		return nil, err
	}
	var result []string
	for hardLine := range strings.SplitSeq(prepared, "\n") {
		var breaker segmenter.Segmenter
		breaker.Init([]rune(hardLine))
		iterator := breaker.LineIterator()
		var line strings.Builder
		used := 0.0
		for iterator.Next() {
			if err := b.ctx.Err(); err != nil {
				return nil, err
			}
			part := iterator.Line().Text
			w, err := b.treeTextWidth(f, string(part), size)
			if err != nil {
				return nil, err
			}
			if used > 0 && used+w > width+0.001 {
				result = append(result, line.String())
				line.Reset()
				used = 0
			}
			line.WriteString(string(part))
			used += w
		}
		result = append(result, line.String())
	}
	return result, nil
}

func (b *Builder) treeTextWidth(f Font, text string, size float64) (float64, error) {
	var buffer sfnt.Buffer
	width := 0.0
	for i, r := range text {
		if i%1024 == 0 {
			if err := b.ctx.Err(); err != nil {
				return 0, err
			}
		}
		glyph, err := f.Face.GlyphIndex(&buffer, r)
		if err != nil {
			return 0, err
		}
		advance, err := f.Face.GlyphAdvance(&buffer, glyph, 64000, font.HintingNone)
		if err != nil {
			return 0, err
		}
		width += float64(advance) / 64000 * size * 25.4 / 72
	}
	return width, nil
}
