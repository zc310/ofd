package pdf2ofd

import (
	"bytes"
	"fmt"
	"math"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/pkg/spec"
)

func TestConvertOutlinesToOFD(t *testing.T) {
	// PDF 目录的 /Outlines 必须转换为 OFD 大纲：标题、层级、跳转目标（含 XYZ/
	// FitH/FitR 坐标换算）和 URI 动作都要保留，否则书签会全部丢失。
	content := "q Q"
	// PDF 1.7 的中文文本字符串使用带 BOM 的 UTF-16BE，不能直接写无标记 UTF-8。
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R /Outlines 6 0 R /PageMode /UseOutlines >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << >> /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << >> /Contents 5 0 R >>",
		"<< /Length " + itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		"<< /Type /Outlines /First 7 0 R /Last 9 0 R /Count 4 >>",
		"<< /Title <FEFF7B2C4E007AE0> /Parent 6 0 R /Dest [3 0 R /XYZ 0 100 1] /Next 8 0 R >>",
		"<< /Title <FEFF94FE63A5> /Parent 6 0 R /A << /S /URI /URI (https://example.com) >> /Next 9 0 R >>",
		"<< /Title <FEFF7B2C4E8C7AE0> /Parent 6 0 R /First 10 0 R /Last 10 0 R /Count 1 /Dest [4 0 R /FitH 50] >>",
		"<< /Title <FEFF0032002E003100208282> /Parent 9 0 R /Dest [4 0 R /FitR 10 20 100 80] >>",
	}
	var output bytes.Buffer
	if err := Convert(t.Context(), assemblePDF(objects), &output, ""); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()

	document := ofd.Documents[0]
	if document.Outlines == nil {
		t.Fatal("OFD 大纲缺失")
	}
	items := document.Outlines.OutlineElems
	if len(items) != 3 {
		t.Fatalf("顶层大纲项 = %d, want 3", len(items))
	}
	if items[0].Title != "第一章" || items[1].Title != "链接" || items[2].Title != "第二章" {
		t.Fatalf("大纲标题 = %q/%q/%q", items[0].Title, items[1].Title, items[2].Title)
	}

	// [0 0 200 100] 页面上 /XYZ 0 100 → 左上角，Zoom=1。
	xyz := outlineGoto(t, items[0])
	if xyz.Type != spec.DestTypeXYZ {
		t.Fatalf("第一项目标类型 = %q, want XYZ", xyz.Type)
	}
	if xyz.Left == nil || math.Abs(*xyz.Left) > 0.01 || xyz.Top == nil || math.Abs(*xyz.Top) > 0.01 {
		t.Fatalf("XYZ 目标位置 = (%v,%v), want (0,0)", xyz.Left, xyz.Top)
	}
	if xyz.Zoom == nil || *xyz.Zoom != 1 {
		t.Fatalf("XYZ 目标缩放 = %v, want 1", xyz.Zoom)
	}

	// URI 动作保留为 OFD URI 动作。
	uriAction := items[1].Actions
	if uriAction == nil || len(uriAction.Actions) != 1 || uriAction.Actions[0].URI == nil {
		t.Fatalf("第二项 URI 动作缺失: %+v", uriAction)
	}
	if uriAction.Actions[0].URI.URI != "https://example.com" {
		t.Fatalf("URI = %q", uriAction.Actions[0].URI.URI)
	}

	// 第二章有 1 个子项且展开。
	if items[2].Count == nil || *items[2].Count != 1 || items[2].Expanded == nil || !*items[2].Expanded {
		t.Fatalf("第二章 Count/Expanded = %v/%v", items[2].Count, items[2].Expanded)
	}
	// /FitH 50 → Top = (100-50)pt = 17.64mm。
	fitH := outlineGoto(t, items[2])
	if fitH.Type != spec.DestTypeFitH {
		t.Fatalf("第二章目标类型 = %q, want FitH", fitH.Type)
	}
	if fitH.Top == nil || math.Abs(*fitH.Top-17.6389) > 0.01 {
		t.Fatalf("FitH Top = %v, want ~17.64", fitH.Top)
	}

	if len(items[2].OutlineElem) != 1 {
		t.Fatalf("第二章子项 = %d, want 1", len(items[2].OutlineElem))
	}
	// /FitR 10 20 100 80 → Left/Right 为 x，Top/Bottom 为换算后的 y。
	fitR := outlineGoto(t, items[2].OutlineElem[0])
	if fitR.Type != spec.DestTypeFitR {
		t.Fatalf("子项目标类型 = %q, want FitR", fitR.Type)
	}
	if fitR.Left == nil || fitR.Right == nil || fitR.Top == nil || fitR.Bottom == nil {
		t.Fatalf("FitR 目标缺少边界: %+v", fitR)
	}
	if math.Abs(*fitR.Left-3.5278) > 0.01 || math.Abs(*fitR.Right-35.2778) > 0.01 {
		t.Fatalf("FitR Left/Right = %v/%v", *fitR.Left, *fitR.Right)
	}
	if math.Abs(*fitR.Top-7.0556) > 0.01 || math.Abs(*fitR.Bottom-28.2222) > 0.01 {
		t.Fatalf("FitR Top/Bottom = %v/%v", *fitR.Top, *fitR.Bottom)
	}

	if document.VPreferences == nil || document.VPreferences.PageMode == nil || string(*document.VPreferences.PageMode) != spec.PageModeUseOutlines {
		t.Fatalf("显示偏好未设置 UseOutlines: %+v", document.VPreferences)
	}
}

func TestConvertOutlineNamedDestinationAndRotation(t *testing.T) {
	// 命名目标（目录 /Dests 字典）和 90° 旋转页面也要正确解析：FitH 在旋转后
	// 应落到纵向轴（FitV）。
	content := "q Q"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R /Outlines 4 0 R /Dests 5 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 200] /Rotate 90 /Resources << >> /Contents 6 0 R >>",
		"<< /Type /Outlines /First 7 0 R /Last 7 0 R /Count 1 >>",
		"<< /chapter [3 0 R /FitH 100] >>",
		"<< /Length " + itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		"<< /Title (命名目标) /Parent 4 0 R /Dest (chapter) >>",
	}
	var output bytes.Buffer
	if err := Convert(t.Context(), assemblePDF(objects), &output, ""); err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()

	document := ofd.Documents[0]
	if document.Outlines == nil || len(document.Outlines.OutlineElems) != 1 {
		t.Fatalf("大纲缺失: %+v", document.Outlines)
	}
	dest := outlineGoto(t, document.Outlines.OutlineElems[0])
	// 页面旋转 90°，MediaBox [0 0 100 200]，FitH 100 落在旋转后的纵向轴：
	// Left = 100pt = 35.28mm。
	if dest.Type != spec.DestTypeFitV {
		t.Fatalf("旋转页面目标类型 = %q, want FitV", dest.Type)
	}
	if dest.Left == nil || math.Abs(*dest.Left-35.2778) > 0.01 {
		t.Fatalf("旋转页面 FitV Left = %v, want ~35.28", dest.Left)
	}
}

func TestOutlineAndLinkXYZPreservePartialCoordinatesOnRotatedPages(t *testing.T) {
	// ISO 32000-1 表 151：XYZ 的 null 坐标未指定；旋转后应保留对应轴的缺省状态。
	// GB/T 33190—2016 14.2 表 54：Left/Top 分别为目标左上角的 x/y 坐标。
	for _, geometry := range []struct {
		rotation int
		x, y     float64
	}{
		{0, 40, 320},
		{90, 80, 40},
		{180, 160, 80},
		{270, 320, 160},
	} {
		for _, coordinates := range []struct {
			left, top string
		}{{"30", "60"}, {"30", "null"}, {"null", "60"}, {"null", "null"}} {
			t.Run(fmt.Sprintf("%d/%s/%s", geometry.rotation, coordinates.left, coordinates.top), func(t *testing.T) {
				dest := fmt.Sprintf("[3 0 R /XYZ %s %s 1.5]", coordinates.left, coordinates.top)
				document := convertLinkPDF(t, []string{
					"<< /Type /Catalog /Pages 2 0 R /Outlines 5 0 R >>",
					"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
					fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [10 20 110 220] /UserUnit 2 /Rotate %d /Resources << >> /Contents 4 0 R /Annots [7 0 R] >>", geometry.rotation),
					"<< /Length 3 >>\nstream\nq Q\nendstream",
					"<< /Type /Outlines /First 6 0 R /Last 6 0 R /Count 1 >>",
					"<< /Title (partial) /Parent 5 0 R /Dest " + dest + " >>",
					"<< /Type /Annot /Subtype /Link /Rect [20 30 50 50] /Dest " + dest + " >>",
				})
				if document.Outlines == nil || len(document.Outlines.OutlineElems) != 1 {
					t.Fatal("缺少测试书签")
				}
				outlineDest := outlineGoto(t, document.Outlines.OutlineElems[0])
				links := pageAnnotLinks(t, document, 0)
				if len(links) != 1 {
					t.Fatalf("链接数量 = %d，应为 1", len(links))
				}
				action := annotClickAction(links[0])
				if action.Goto == nil || action.Goto.Dest == nil {
					t.Fatal("链接缺少跳转目标")
				}
				wantX, wantY := coordinates.left != "null", coordinates.top != "null"
				if geometry.rotation == 90 || geometry.rotation == 270 {
					wantX, wantY = wantY, wantX
				}
				for _, got := range []*spec.Dest{outlineDest, action.Goto.Dest} {
					if got.Type != spec.DestTypeXYZ || got.Zoom == nil || *got.Zoom != 1.5 {
						t.Fatalf("XYZ 类型或缩放错误：%+v", got)
					}
					if (got.Left != nil) != wantX || (got.Top != nil) != wantY {
						t.Fatalf("目标坐标缺省状态错误：Left=%v Top=%v，应为 present=%t/%t", got.Left, got.Top, wantX, wantY)
					}
					if wantX && math.Abs(*got.Left-geometry.x*pdfPointToMillimeter) > 0.001 {
						t.Fatalf("Left=%g，应为 %g", *got.Left, geometry.x*pdfPointToMillimeter)
					}
					if wantY && math.Abs(*got.Top-geometry.y*pdfPointToMillimeter) > 0.001 {
						t.Fatalf("Top=%g，应为 %g", *got.Top, geometry.y*pdfPointToMillimeter)
					}
				}
			})
		}
	}
}

func outlineGoto(t *testing.T, item spec.OutlineElem) *spec.Dest {
	t.Helper()
	if item.Actions == nil || len(item.Actions.Actions) == 0 {
		t.Fatalf("大纲项 %q 缺少动作", item.Title)
	}
	action := item.Actions.Actions[0]
	if action.Goto == nil || action.Goto.Dest == nil {
		t.Fatalf("大纲项 %q 缺少跳转目标", item.Title)
	}
	return action.Goto.Dest
}

func TestConvertOutlinesVisitsSharedSubtreeOnce(t *testing.T) {
	table := &model.XRefTable{Table: map[int]*model.XRefTableEntry{}}
	add := func(number int, dict types.Dict) {
		table.Table[number] = model.NewXRefTableEntryGen0(dict)
	}
	add(7, types.Dict{"Title": types.StringLiteral("A"), "First": *types.NewIndirectRef(9, 0), "Next": *types.NewIndirectRef(8, 0)})
	add(8, types.Dict{"Title": types.StringLiteral("B"), "First": *types.NewIndirectRef(9, 0)})
	add(9, types.Dict{"Title": types.StringLiteral("C"), "First": *types.NewIndirectRef(10, 0)})
	add(10, types.Dict{"Title": types.StringLiteral("D")})
	table.Outlines = types.Dict{"First": *types.NewIndirectRef(7, 0)}
	items := convertOutlines(t.Context(), &model.Context{XRefTable: table})
	if len(items) != 2 {
		t.Fatalf("top-level outlines = %d, want 2", len(items))
	}
	if len(items[0].Children) != 1 || items[0].Children[0].Title != "C" {
		t.Fatalf("first branch children = %+v, want C", items[0].Children)
	}
	if len(items[0].Children[0].Children) != 1 || items[0].Children[0].Children[0].Title != "D" {
		t.Fatalf("C children = %+v, want D", items[0].Children[0].Children)
	}
	if len(items[1].Children) != 0 {
		t.Fatalf("shared subtree was duplicated: %+v", items[1].Children)
	}
}
