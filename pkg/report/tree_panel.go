package report

import (
	"fmt"
	"math"

	"github.com/zc310/ofd/pkg/creator"
)

func treePanelRow(name string, width, height float64) creator.Path {
	stroke := false
	return creator.Path{Name: name, Width: width, Height: height,
		Data: fmt.Sprintf("M 0 0 L %g 0 L %g %g L 0 %g C", width, width, height, height),
		Fill: true, StrokeSet: &stroke, FillColor: &creator.Color{R: 0xf4, G: 0xf5, B: 0xf7}}
}

// finishTreePanels 只合并本 Builder 生成的连续树形行，按最终页面绘制整块背景。
// 背景先于行内树枝及文字绘制，且复用排版预留的边界，不侵占标题、页脚或后续内容。
func (b *Builder) finishTreePanels(doc *creator.Document) error {
	if len(b.treePanels) == 0 {
		return nil
	}
	for p := range doc.Pages {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		source := doc.Pages[p].Items
		items := make([]creator.Item, 0, len(source))
		for i := 0; i < len(source); {
			_, panel, ok := b.treePanelItem(source[i])
			if !ok {
				items = append(items, source[i])
				i++
				continue
			}
			end := i + 1
			for end < len(source) {
				_, next, ok := b.treePanelItem(source[end])
				if !ok || next.Name != panel.Name {
					break
				}
				panel.Height = next.Y + next.Height - panel.Y
				end++
			}
			panel.Name = "report-tree-background"
			panel.Data = treePanelOutline(panel.Width, panel.Height)
			items = append(items, panel)
			for ; i < end; i++ {
				row, _, _ := b.treePanelItem(source[i])
				row.Items = row.Items[1:]
				items = append(items, row)
			}
		}
		doc.Pages[p].Items = items
	}
	return nil
}

func (b *Builder) treePanelItem(item creator.Item) (creator.PageBlock, creator.Path, bool) {
	row, ok := item.(creator.PageBlock)
	if !ok || len(row.Items) == 0 {
		return creator.PageBlock{}, creator.Path{}, false
	}
	panel, ok := row.Items[0].(creator.Path)
	return row, panel, ok && b.treePanels[panel.Name]
}

// treePanelOutline 使用 GB/T 33190—2016 §9.1 表 36 的 Q 操作绘制圆角。
func treePanelOutline(width, height float64) string {
	r := math.Min(1.2, math.Min(width, height)/2)
	return fmt.Sprintf(
		"M %g 0 L %g 0 Q %g 0 %g %g L %g %g Q %g %g %g %g L %g %g Q 0 %g 0 %g L 0 %g Q 0 0 %g 0 C",
		r, width-r, width, width, r, width, height-r, width, height, width-r, height,
		r, height, height, height-r, r, r)
}
