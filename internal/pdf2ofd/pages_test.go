package pdf2ofd

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"math"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/internal/parser"
)

func mustLoadPDFPages(t *testing.T, ctx *model.Context) *pdfPages {
	t.Helper()
	pages, err := loadPDFPages(t.Context(), ctx)
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

// newPDFPageTreeTable 构造一个只含页面树的最小交叉引用表，绕过磁盘 PDF
// 解析，直接测试页面树遍历的继承和错误处理。
func newPDFPageTreeTable(pageCount int, objects map[int]types.Dict) *model.XRefTable {
	table := &model.XRefTable{
		Table:     make(map[int]*model.XRefTableEntry, len(objects)),
		PageCount: pageCount,
		RootDict:  types.Dict{"Pages": *types.NewIndirectRef(2, 0)},
	}
	for number, dict := range objects {
		table.Table[number] = model.NewXRefTableEntryGen0(dict)
	}
	return table
}

func pageTreeDict(typeName string, entries types.Dict) types.Dict {
	dict := types.Dict{"Type": types.Name(typeName)}
	maps.Copy(dict, entries)
	return dict
}

func TestLoadPDFPagesInheritsAttrsAndIsolatesSiblings(t *testing.T) {
	// root 的 MediaBox/CropBox/Rotate/Resources 由两个子树继承，子树之间
	// 的属性覆盖不能互相污染；页面级覆盖只影响当前页。
	rootResources := types.Dict{"Root": types.Integer(1)}
	nodeResources := types.Dict{"Node": types.Integer(2)}
	leafResources := types.Dict{"Leaf": types.Integer(3)}
	objects := map[int]types.Dict{
		2: pageTreeDict("Pages", types.Dict{
			"Kids":      types.Array{*types.NewIndirectRef(3, 0), *types.NewIndirectRef(4, 0)},
			"Count":     types.Integer(3),
			"MediaBox":  types.Array{types.Integer(0), types.Integer(0), types.Integer(300), types.Integer(300)},
			"CropBox":   types.Array{types.Integer(10), types.Integer(20), types.Integer(290), types.Integer(280)},
			"Rotate":    types.Integer(90),
			"Resources": rootResources,
		}),
		3: pageTreeDict("Pages", types.Dict{
			"Kids":      types.Array{*types.NewIndirectRef(5, 0), *types.NewIndirectRef(6, 0)},
			"Count":     types.Integer(2),
			"MediaBox":  types.Array{types.Integer(0), types.Integer(0), types.Integer(200), types.Integer(100)},
			"Rotate":    types.Integer(180),
			"Resources": nodeResources,
		}),
		4: pageTreeDict("Pages", types.Dict{
			"Kids":    types.Array{*types.NewIndirectRef(7, 0)},
			"Count":   types.Integer(1),
			"CropBox": types.Array{types.Integer(30), types.Integer(30), types.Integer(270), types.Integer(270)},
		}),
		5: pageTreeDict("Page", types.Dict{}),
		6: pageTreeDict("Page", types.Dict{
			"CropBox":   types.Array{types.Integer(20), types.Integer(20), types.Integer(180), types.Integer(80)},
			"Rotate":    types.Integer(270),
			"Resources": leafResources,
		}),
		7: pageTreeDict("Page", types.Dict{}),
	}
	ctx := &model.Context{XRefTable: newPDFPageTreeTable(3, objects)}
	pages, err := loadPDFPages(context.Background(), ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages.entries) != 3 || len(pages.geometries) != 3 {
		t.Fatalf("pages = %d/%d, want 3/3", len(pages.entries), len(pages.geometries))
	}

	checks := []struct {
		page                   int
		minX, minY, maxX, maxY float64
		rotate                 int
		resourceKey            string
		resourceValue          types.Integer
	}{
		// 第 1 页继承 node3 的 MediaBox/Rotate/Resources，CropBox 来自 root。
		{page: 1, minX: 10, minY: 20, maxX: 200, maxY: 100, rotate: 180, resourceKey: "Node", resourceValue: 2},
		// 第 2 页覆盖 CropBox/Rotate/Resources，MediaBox 仍来自 node3。
		{page: 2, minX: 20, minY: 20, maxX: 180, maxY: 80, rotate: 270, resourceKey: "Leaf", resourceValue: 3},
		// 第 3 页在兄弟子树中，应继承 root 的 Rotate/Resources 与 node4 的 CropBox。
		{page: 3, minX: 30, minY: 30, maxX: 270, maxY: 270, rotate: 90, resourceKey: "Root", resourceValue: 1},
	}
	for _, check := range checks {
		entry, err := pages.entry(check.page)
		if err != nil {
			t.Fatalf("page %d: %v", check.page, err)
		}
		info := entry.info
		if info.minX != check.minX || info.minY != check.minY || info.maxX != check.maxX || info.maxY != check.maxY || info.rotate != check.rotate {
			t.Fatalf("page %d info = %+v, want box [%g %g %g %g] rotate %d",
				check.page, info, check.minX, check.minY, check.maxX, check.maxY, check.rotate)
		}
		if len(entry.resources) != 1 {
			t.Fatalf("page %d resources = %v, want only %s", check.page, entry.resources, check.resourceKey)
		}
		if value, ok := entry.resources[check.resourceKey].(types.Integer); !ok || value != check.resourceValue {
			t.Fatalf("page %d resources[%s] = %v, want %d", check.page, check.resourceKey, entry.resources[check.resourceKey], check.resourceValue)
		}
		if pages.geometries[check.page-1] != info {
			t.Fatalf("page %d geometry = %+v, want %+v", check.page, pages.geometries[check.page-1], info)
		}
	}
	for index, objectNumber := range []int{5, 6, 7} {
		got, ok := pdfDestPageIndex(pages, *types.NewIndirectRef(objectNumber, 0))
		if !ok || got != index {
			t.Fatalf("对象 %d 的页码索引 = %d, %v，期望 %d", objectNumber, got, ok, index)
		}
	}
	for _, invalid := range []types.Object{types.Integer(1), *types.NewIndirectRef(4, 0), *types.NewIndirectRef(99, 0)} {
		if index, ok := pdfDestPageIndex(pages, invalid); ok {
			t.Fatalf("非页面目标 %v 被解析为页码 %d", invalid, index)
		}
	}
}

func TestLoadPDFPagesRejectsCycleAndDuplicateSubtree(t *testing.T) {
	t.Run("cycle", func(t *testing.T) {
		objects := map[int]types.Dict{
			2: pageTreeDict("Pages", types.Dict{
				"Kids":     types.Array{*types.NewIndirectRef(3, 0)},
				"Count":    types.Integer(1),
				"MediaBox": types.Array{types.Integer(0), types.Integer(0), types.Integer(100), types.Integer(100)},
			}),
			3: pageTreeDict("Pages", types.Dict{
				"Kids":  types.Array{*types.NewIndirectRef(2, 0)},
				"Count": types.Integer(1),
			}),
		}
		ctx := &model.Context{XRefTable: newPDFPageTreeTable(1, objects)}
		if _, err := loadPDFPages(context.Background(), ctx); !errors.Is(err, model.ErrPageTreeCycle) {
			t.Fatalf("err = %v, want ErrPageTreeCycle", err)
		}
	})

	t.Run("duplicate subtree", func(t *testing.T) {
		objects := map[int]types.Dict{
			2: pageTreeDict("Pages", types.Dict{
				"Kids":     types.Array{*types.NewIndirectRef(3, 0), *types.NewIndirectRef(3, 0)},
				"Count":    types.Integer(2),
				"MediaBox": types.Array{types.Integer(0), types.Integer(0), types.Integer(100), types.Integer(100)},
			}),
			3: pageTreeDict("Pages", types.Dict{
				"Kids":  types.Array{*types.NewIndirectRef(4, 0)},
				"Count": types.Integer(1),
			}),
			4: pageTreeDict("Page", types.Dict{}),
		}
		ctx := &model.Context{XRefTable: newPDFPageTreeTable(2, objects)}
		if _, err := loadPDFPages(context.Background(), ctx); !errors.Is(err, model.ErrPageTreeDuplicate) {
			t.Fatalf("err = %v, want ErrPageTreeDuplicate", err)
		}
	})
}

func TestLoadPDFPagesRejectsCorruptPageTree(t *testing.T) {
	base := func(kids types.Array) map[int]types.Dict {
		return map[int]types.Dict{
			2: pageTreeDict("Pages", types.Dict{
				"Kids":     kids,
				"Count":    types.Integer(1),
				"MediaBox": types.Array{types.Integer(0), types.Integer(0), types.Integer(100), types.Integer(100)},
			}),
		}
	}

	t.Run("missing type", func(t *testing.T) {
		objects := map[int]types.Dict{
			2: pageTreeDict("Pages", types.Dict{"Kids": types.Array{*types.NewIndirectRef(3, 0)}, "Count": types.Integer(1)}),
			3: {},
		}
		ctx := &model.Context{XRefTable: newPDFPageTreeTable(1, objects)}
		if _, err := loadPDFPages(context.Background(), ctx); err == nil {
			t.Fatal("页面树节点缺少 Type 应报错")
		}
	})

	t.Run("missing kids", func(t *testing.T) {
		objects := map[int]types.Dict{
			2: pageTreeDict("Pages", types.Dict{"Count": types.Integer(1)}),
		}
		ctx := &model.Context{XRefTable: newPDFPageTreeTable(1, objects)}
		if _, err := loadPDFPages(context.Background(), ctx); err == nil {
			t.Fatal("Pages 节点缺少 Kids 应报错")
		}
	})

	t.Run("non-indirect kid", func(t *testing.T) {
		objects := base(types.Array{types.Dict{}})
		ctx := &model.Context{XRefTable: newPDFPageTreeTable(1, objects)}
		if _, err := loadPDFPages(context.Background(), ctx); err == nil {
			t.Fatal("Kids 含非间接引用应报错")
		}
	})

	t.Run("page count mismatch", func(t *testing.T) {
		objects := map[int]types.Dict{
			2: pageTreeDict("Pages", types.Dict{
				"Kids":     types.Array{*types.NewIndirectRef(3, 0)},
				"Count":    types.Integer(2),
				"MediaBox": types.Array{types.Integer(0), types.Integer(0), types.Integer(100), types.Integer(100)},
			}),
			3: pageTreeDict("Page", types.Dict{}),
		}
		ctx := &model.Context{XRefTable: newPDFPageTreeTable(2, objects)}
		if _, err := loadPDFPages(context.Background(), ctx); err == nil {
			t.Fatal("页面数量与声明不一致应报错")
		}
	})
}

func TestLoadPDFPagesHonorsContextCancellation(t *testing.T) {
	objects := map[int]types.Dict{
		2: pageTreeDict("Pages", types.Dict{
			"Kids":     types.Array{*types.NewIndirectRef(3, 0)},
			"Count":    types.Integer(1),
			"MediaBox": types.Array{types.Integer(0), types.Integer(0), types.Integer(100), types.Integer(100)},
		}),
		3: pageTreeDict("Page", types.Dict{}),
	}
	ctx := &model.Context{XRefTable: newPDFPageTreeTable(1, objects)}
	gctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := loadPDFPages(gctx, ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestConvertInheritsPageAttrsAndResources(t *testing.T) {
	content := "BT /F1 12 Tf 20 20 Td (Hi) Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 " +
			"/MediaBox [0 0 200 100] /CropBox [10 10 190 90] /Rotate 90 " +
			"/Resources << /Font << /F1 6 0 R >> >> >>",
		"<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 50] /CropBox [0 0 100 50] /Rotate 0 /Contents 5 0 R >>",
		"<< /Length " + itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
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
	if len(document.Pages) != 2 {
		t.Fatalf("pages = %d, want 2", len(document.Pages))
	}
	// 第 1 页继承 root 的旋转和裁剪框：180x80pt 旋转后为 80x180pt。
	box, err := document.Pages[0].PhysicalBox()
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(box.Width-80*pdfPointToMillimeter) > 0.01 || math.Abs(box.Height-180*pdfPointToMillimeter) > 0.01 {
		t.Fatalf("page 1 size = %gx%gmm, want %gx%gmm",
			box.Width, box.Height, 80*pdfPointToMillimeter, 180*pdfPointToMillimeter)
	}
	// 第 2 页覆盖旋转与页面框，但继续继承 root 的字体资源。
	box, err = document.Pages[1].PhysicalBox()
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(box.Width-100*pdfPointToMillimeter) > 0.01 || math.Abs(box.Height-50*pdfPointToMillimeter) > 0.01 {
		t.Fatalf("page 2 size = %gx%gmm, want %gx%gmm",
			box.Width, box.Height, 100*pdfPointToMillimeter, 50*pdfPointToMillimeter)
	}
	for index, page := range document.Pages {
		if err := page.EnsureLoaded(); err != nil {
			t.Fatalf("page %d: %v", index+1, err)
		}
		texts := layerTexts(page.Content().Layer[0])
		if len(texts) != 1 {
			t.Fatalf("page %d texts = %d, want 1", index+1, len(texts))
		}
	}
}

func TestConvertPageTreeRootWithoutType(t *testing.T) {
	// 非规范 PDF 缺少根节点的 Type 时，沿用 pdfcpu 的页面树兼容处理。
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Kids [3 0 R] /Count 1 /MediaBox [0 0 200 100] /Resources << >> >>",
		"<< /Type /Page /Parent 2 0 R >>",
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
	if len(ofd.Documents) != 1 || len(ofd.Documents[0].Pages) != 1 {
		t.Fatalf("转换后的文档或页数不正确：%d", len(ofd.Documents))
	}
	box, err := ofd.Documents[0].Pages[0].PhysicalBox()
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(box.Width-200*pdfPointToMillimeter) > 0.01 || math.Abs(box.Height-100*pdfPointToMillimeter) > 0.01 {
		t.Fatalf("页面尺寸 = %gx%g", box.Width, box.Height)
	}
}
