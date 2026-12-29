package report

import (
	"bytes"
	"context"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/spec"
	"github.com/zc310/ofd/pkg/validator"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
)

func TestTreeRejectsCyclesButAllowsSharedChildren(t *testing.T) {
	children := []TreeNode{{Text: "leaf"}}
	root := TreeNode{Text: "root", Children: []TreeNode{
		{Text: "a", Children: children}, {Text: "b", Children: children},
	}}
	b := calloutTestBuilder(t.Context(), t)
	b.Tree(root)
	if b.err != nil || len(b.Document.Blocks) != 5 {
		t.Fatalf("共享子树未重复展示：%v", b.err)
	}
	children[0].Children = children
	b.Tree(root)
	if _, err := b.Build(); !errors.Is(err, errTreeCycle) || len(b.Document.Blocks) != 5 {
		t.Fatalf("循环引用未在添加前拒绝：%v", err)
	}
}

func TestTreeDeepChainNeedsNoAncestorLines(t *testing.T) {
	const depth = 10000
	var root TreeNode
	for range depth {
		root = TreeNode{Children: []TreeNode{root}}
	}
	b := calloutTestBuilder(t.Context(), t)
	rows, maxDepth, err := b.treeRows(&root)
	if err != nil || maxDepth != depth || len(rows) != depth+1 || rows[depth].ancestors != nil {
		t.Fatalf("深层单链遍历异常：depth=%d rows=%d err=%v", maxDepth, len(rows), err)
	}
}

// 长名称跨行、跨页时不得丢字，祖先竖线须延续，末节点续行不再绘制树枝。
func TestTreeKeepsBranchesAndNamesAcrossPages(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Height = 65
	first := strings.Repeat("W", 240)
	last := strings.Repeat("last file ", 100)
	b.Tree(TreeNode{Text: "root", Children: []TreeNode{
		{Text: first, Children: []TreeNode{{Text: "leaf.txt"}}},
		{Text: last + "\x00"},
	}})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) < 3 {
		t.Fatalf("目录树未跨页：%d 页", len(doc.Pages))
	}
	tailRows := 0
	for _, item := range doc.Pages[len(doc.Pages)-1].Items {
		if _, ok := item.(creator.PageBlock); ok {
			tailRows++
		}
	}
	if tailRows < 2 {
		t.Fatal("目录树最后一行孤立在续页")
	}
	var text strings.Builder
	firstRows, lastRows := 0, 0
	inLast := false
	f := b.fonts[b.Document.Options.Theme.Body.Font]
	var buffer sfnt.Buffer
	for _, page := range doc.Pages {
		backgrounds := 0
		var panel creator.Path
		for _, item := range page.Items {
			if path, ok := item.(creator.Path); ok && path.Name == "report-tree-background" {
				backgrounds++
				panel = path
				if !path.Fill || path.Stroke || path.FillColor == nil ||
					path.X < 18 || path.X+path.Width > 192.001 || path.Y < 18 || path.Y+path.Height > 47.001 {
					t.Fatalf("目录树背景填充或边界错误：%+v", path)
				}
				if _, err := spec.ParsePathData(path.Data); err != nil {
					t.Fatal(err)
				}
			}
			group, ok := item.(creator.PageBlock)
			if !ok {
				continue
			}
			var value strings.Builder
			paths := 0
			pathData := ""
			for _, child := range group.Items {
				switch child := child.(type) {
				case creator.Text:
					if backgrounds != 1 || child.X < panel.X+2-0.001 || child.X+child.Width > panel.X+panel.Width-2+0.001 ||
						child.Y < panel.Y+0.8-0.001 || child.Y+child.Height > panel.Y+panel.Height-0.8+0.001 {
						t.Fatalf("目录文字未保留面板内边距：%+v", child)
					}
					for _, code := range child.TextCodes {
						value.WriteString(code.Value)
					}
					advance := 0.0
					for _, r := range value.String() {
						glyph, err := f.Face.GlyphIndex(&buffer, r)
						if err != nil {
							t.Fatal(err)
						}
						w, err := f.Face.GlyphAdvance(&buffer, glyph, 64000, font.HintingNone)
						if err != nil {
							t.Fatal(err)
						}
						advance += float64(w) / 64000 * child.Size
					}
					if advance > child.Width+0.001 {
						t.Fatalf("名称折行超出剩余宽度：%g > %g", advance, child.Width)
					}
				case creator.Path:
					paths++
					pathData = child.Data
					if _, err := spec.ParsePathData(child.Data); err != nil {
						t.Fatal(err)
					}
					if !child.Stroke || child.Fill || child.LineWidth <= 0 ||
						len(child.DashPattern) != 2 || child.DashPattern[0] <= 0 || child.DashPattern[1] <= 0 ||
						child.Y < 18 || child.Y+child.Height > 47.001 {
						t.Fatalf("树枝描边或边界错误：%+v", child)
					}
				}
			}
			v := value.String()
			text.WriteString(v)
			switch {
			case strings.HasPrefix(v, "W"):
				firstRows++
				if paths != 1 {
					t.Fatal("非末节点换行后丢失竖线")
				}
			case v == "leaf.txt":
				if strings.Count(pathData, "M ") != 3 {
					t.Fatal("子节点缺少祖先竖线或自身树枝")
				}
			case strings.HasPrefix(v, "last") || inLast:
				if !inLast && paths != 1 || inLast && paths != 0 {
					t.Fatal("末节点树枝未在首行终止")
				}
				inLast = true
				lastRows++
			}
		}
		if backgrounds != 1 {
			t.Fatalf("目录树每页应只有一整块背景：%d", backgrounds)
		}
	}
	if firstRows < 2 || lastRows < 2 || text.String() != "root"+first+"leaf.txt"+last+`\u0000` {
		t.Fatalf("目录文字换行或缺字处理错误：%q", text.String())
	}
	var ofd bytes.Buffer
	if err := WriteOFD(t.Context(), &ofd, doc); err != nil {
		t.Fatal(err)
	}
	v, err := validator.New(validator.WithMode(validator.ModeStrict))
	if err != nil {
		t.Fatal(err)
	}
	checked := v.ValidateReader(t.Context(), bytes.NewReader(ofd.Bytes()), "tree.ofd")
	if checked.HasErrors() || checked.HasWarnings() {
		t.Fatalf("矢量目录树未通过严格校验：%+v", checked.Issues)
	}
}

func TestTreePanelsStaySeparateAndDoNotCoverSurroundingText(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Paragraph("Before", nil)
	b.Tree(TreeNode{Text: "first", Children: []TreeNode{{Text: "first.xml", Detail: "[xml]"}}})
	b.Paragraph("Between", nil)
	b.Tree(TreeNode{Text: "second", Children: []TreeNode{{Text: "second.xml"}}})
	b.Paragraph("After", nil)
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	again, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(doc.Pages, again.Pages) {
		t.Fatal("背景合并修改了 Builder 原始内容，重复 Build 的结果不一致")
	}
	if len(doc.Pages) != 1 {
		t.Fatalf("短目录树意外跨页：%d 页", len(doc.Pages))
	}
	var panels []creator.Path
	var surrounding []creator.Text
	for _, item := range doc.Pages[0].Items {
		switch item := item.(type) {
		case creator.Path:
			if item.Name == "report-tree-background" {
				panels = append(panels, item)
			}
		case creator.Text:
			surrounding = append(surrounding, item)
		}
	}
	if len(panels) != 2 || panels[0].Y+panels[0].Height >= panels[1].Y {
		t.Fatalf("不同树形区域的背景被合并或重叠：%+v", panels)
	}
	for _, text := range surrounding {
		for _, panel := range panels {
			if text.Y < panel.Y+panel.Height && text.Y+text.Height > panel.Y {
				t.Fatalf("背景覆盖了树形区域外的文字：%+v", text)
			}
		}
	}
}

func TestTreePreservesErrorsAndCancellation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		name := "字体未注册"
		if canceled {
			name = "上下文取消"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b := calloutTestBuilder(ctx, t)
			if canceled {
				cancel()
			} else {
				delete(b.fonts, b.Document.Options.Theme.Body.Font)
			}
			b.Tree(TreeNode{Text: "root"})
			first := b.err
			b.Tree(TreeNode{Text: "other"})
			_, err := b.Build()
			if first == nil || !errors.Is(err, first) || canceled && !errors.Is(err, context.Canceled) {
				t.Fatalf("树形列表未保留首次错误或取消：%v", err)
			}
		})
	}
}

func TestTreeKeepsTextAreaForDeepNesting(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	node := TreeNode{Text: "leaf"}
	for range 80 {
		node = TreeNode{Text: "directory", Children: []TreeNode{node}}
	}
	b.Tree(node)
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range doc.Pages {
		for _, item := range page.Items {
			group, ok := item.(creator.PageBlock)
			if !ok {
				continue
			}
			for _, child := range group.Items {
				if text, ok := child.(creator.Text); ok && (math.IsNaN(text.Width) || text.Width < Width/2-0.001) {
					t.Fatalf("深层节点没有保留文字宽度：%g", text.Width)
				}
			}
		}
	}
}

// 名称中的括号保持正文样式；补充文字单独设色、缩小字号，并在剩余空间不足时整段换行。
func TestTreeDetailsUseMutedSmallerTextWithoutOverlappingNames(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Document.Options.PageSize.Height = 65
	style := b.Document.Options.Theme.Body
	f := b.fonts[style.Font]
	w, err := b.treeTextWidth(f, "W", style.Size)
	if err != nil {
		t.Fatal(err)
	}
	nearFullName := strings.Repeat("W", int((Width-2*treePaddingX-5)/w))
	detail := "[xml, 123 B]"
	longDetail := "[" + strings.Repeat("long detail ", 150) + "]"
	b.Tree(TreeNode{Text: "root", Children: []TreeNode{
		{Text: "file[raw].xml", Detail: detail},
		{Text: nearFullName, Detail: detail},
		{Text: "long.xml", Detail: longDetail},
	}})
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Pages) < 2 {
		t.Fatal("长补充文字未跨页")
	}
	var all strings.Builder
	attached, separated := false, false
	for _, page := range doc.Pages {
		for _, item := range page.Items {
			group, ok := item.(creator.PageBlock)
			if !ok {
				continue
			}
			var texts []creator.Text
			var values []string
			for _, child := range group.Items {
				if text, ok := child.(creator.Text); ok {
					var value strings.Builder
					for _, code := range text.TextCodes {
						value.WriteString(code.Value)
					}
					texts = append(texts, text)
					values = append(values, value.String())
					all.WriteString(value.String())
					width, err := b.treeTextWidth(f, value.String(), text.Size*72/25.4)
					if err != nil {
						t.Fatal(err)
					}
					if width > text.Width+0.001 || text.X+width > 192.001 ||
						text.Y < 18 || text.Y+text.Height > 47.001 {
						t.Fatalf("文字超出可用边界：%+v", text)
					}
					if value.String() == "file[raw].xml" && (text.Size != style.Size*25.4/72 || text.FillColor != style.Color) {
						t.Fatal("文件名中的括号被错误地设为补充文字样式")
					}
				}
			}
			if len(texts) == 2 && values[0] == "file[raw].xml" {
				name, meta := texts[0], texts[1]
				if values[1] != " "+detail || meta.Size >= name.Size ||
					!reflect.DeepEqual(meta.FillColor, &Muted) ||
					math.Abs(name.Y+*name.TextCodes[0].Y-meta.Y-*meta.TextCodes[0].Y) > 0.001 {
					t.Fatal("同一行的补充文字字号、颜色或基线错误")
				}
				width, err := b.treeTextWidth(f, values[0], style.Size)
				if err != nil {
					t.Fatal(err)
				}
				if meta.X < name.X+width-0.001 {
					t.Fatal("补充文字覆盖了文件名")
				}
				attached = true
			}
			if len(texts) == 1 && values[0] == detail {
				if !reflect.DeepEqual(texts[0].FillColor, &Muted) ||
					texts[0].Size >= style.Size*25.4/72 {
					t.Fatal("换行后丢失补充文字样式")
				}
				separated = true
			}
		}
	}
	if !attached || !separated || all.String() != "rootfile[raw].xml "+detail+nearFullName+detail+"long.xml"+longDetail {
		t.Fatalf("补充文字未完整输出或换行错误：%q", all.String())
	}
}
