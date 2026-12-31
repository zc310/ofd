package pdf2ofd

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

var (
	errPDFContextMissingXRef     = errors.New("PDF 上下文缺少交叉引用表")
	errPDFPageTreeMissingRoot    = errors.New("缺少页面树根节点")
	errPDFPageTreeCountMismatch  = errors.New("PDF 页面树页数与声明不一致")
	errPDFPageTreeNodeNotDict    = errors.New("页面树对象不是字典")
	errPDFPageTreeMissingType    = errors.New("页面树对象缺少 Type")
	errPDFPageTreeMissingKids    = errors.New("页面树节点缺少 Kids")
	errPDFPageTreeKidNotIndirect = errors.New("页面树 Kids 含有非间接引用")
	errPDFPageTreeInvalidType    = errors.New("页面树对象 Type 无效")
	errPDFRotateInvalidType      = errors.New("rotate 类型无效")
	errPDFRectangleTooShort      = errors.New("矩形数组不足 4 项")
)

// pdfPageEntry 保存单页在转换过程中会反复使用的解析结果。pdfcpu.PageDict
// 每次调用都要从页面树根重新遍历，页数较多时会形成平方级开销；这里一次
// 遍历同时取得页字典、继承属性和页面几何。
type pdfPageEntry struct {
	dict      types.Dict
	info      pdfPageInfo
	resources types.Dict
	err       error
}

// pdfPages 是按页码排列的页面缓存，并同时提供页内跳转所需几何信息。
type pdfPages struct {
	entries    []pdfPageEntry
	geometries []pdfPageInfo
	pageIndex  map[int]int
}

func (p *pdfPages) entry(pageNumber int) (pdfPageEntry, error) {
	if p == nil || pageNumber <= 0 || pageNumber > len(p.entries) {
		return pdfPageEntry{}, model.ErrPageNotFound
	}
	return p.entries[pageNumber-1], nil
}

// loadPDFPages 单次遍历 PDF 页面树，按页面顺序收集每页字典和继承属性。
// 继承属性在进入子树前按值复制，避免兄弟子树之间互相影响。
func loadPDFPages(gctx context.Context, ctx *model.Context) (*pdfPages, error) {
	if err := gctx.Err(); err != nil {
		return nil, err
	}
	if ctx == nil || ctx.XRefTable == nil {
		return nil, errPDFContextMissingXRef
	}
	if ctx.PageCount <= 0 {
		return &pdfPages{}, nil
	}
	root, err := ctx.Pages()
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errPDFPageTreeMissingRoot
	}
	loader := pdfPageLoader{
		gctx: gctx,
		ctx:  ctx,
		xrt:  ctx.XRefTable,
		pages: &pdfPages{
			entries:    make([]pdfPageEntry, 0, ctx.PageCount),
			geometries: make([]pdfPageInfo, 0, ctx.PageCount),
			pageIndex:  make(map[int]int, ctx.PageCount),
		},
		visit: model.NewPageTreeVisit(),
	}
	if err := loader.walk(*root, model.InheritedPageAttrs{}, nil, 0); err != nil {
		return nil, err
	}
	if err := gctx.Err(); err != nil {
		return nil, err
	}
	if len(loader.pages.entries) != ctx.PageCount {
		return nil, fmt.Errorf("%w: %d != %d", errPDFPageTreeCountMismatch, len(loader.pages.entries), ctx.PageCount)
	}
	return loader.pages, nil
}

type pdfPageLoader struct {
	gctx  context.Context //nolint:containedctx // 遍历器的生命周期仅限当前转换。
	ctx   *model.Context
	xrt   *model.XRefTable
	pages *pdfPages
	visit *model.PageTreeVisit
}

func (l *pdfPageLoader) walk(ref types.IndirectRef, inherited model.InheritedPageAttrs, inheritedErr error, depth int) error {
	if len(l.pages.entries) >= l.xrt.PageCount {
		return nil
	}
	if err := l.gctx.Err(); err != nil {
		return err
	}
	if err := l.xrt.CheckRecursionDepth("page tree", depth); err != nil {
		return err
	}
	dict, err := l.xrt.DereferenceDict(ref)
	if err != nil {
		return err
	}
	if dict == nil {
		return fmt.Errorf("%w: %s", errPDFPageTreeNodeNotDict, ref)
	}
	// pdfcpu 对页面树根节点按 Pages 处理，不读取 Type；保留对缺失 Type 的兼容。
	pageType := "Pages"
	if depth != 0 {
		name, _, err := l.xrt.DereferenceNameEntry(dict, "Type")
		if err != nil {
			return err
		}
		if name == nil {
			return fmt.Errorf("%w: %s", errPDFPageTreeMissingType, ref)
		}
		pageType = name.Value()
	}
	attrs := inherited
	nodeErr := inheritedErr
	switch pageType {
	case "Pages":
		if nodeErr == nil {
			nodeErr = applyPDFInheritedPageAttrs(l.xrt, dict, &attrs)
		}
		objNumber := ref.ObjectNumber.Value()
		if err := l.visit.Enter(objNumber); err != nil {
			return err
		}
		defer l.visit.Leave(objNumber)
		kidsObject, found := dict.Find("Kids")
		if !found || kidsObject == nil {
			return fmt.Errorf("%w: %s", errPDFPageTreeMissingKids, ref)
		}
		kids, err := l.xrt.DereferenceArray(kidsObject)
		if err != nil {
			return err
		}
		for _, object := range kids {
			if err := l.gctx.Err(); err != nil {
				return err
			}
			if object == nil {
				continue
			}
			kid, ok := object.(types.IndirectRef)
			if !ok {
				return fmt.Errorf("%w: %T", errPDFPageTreeKidNotIndirect, object)
			}
			if kid.ObjectNumber.Value() == 0 {
				continue
			}
			if err := l.walk(kid, attrs, nodeErr, depth+1); err != nil {
				return err
			}
			if len(l.pages.entries) >= l.xrt.PageCount {
				return nil
			}
		}
		return nil
	case "Page":
		if nodeErr == nil {
			nodeErr = applyPDFInheritedPageAttrs(l.xrt, dict, &attrs)
		}
		info := pdfPageInfo{userUnit: 1}
		if nodeErr == nil {
			info, nodeErr = pdfPageInfoFor(l.ctx, dict, &attrs)
			if nodeErr != nil {
				info = pdfPageInfo{userUnit: 1}
			}
		}
		number := ref.ObjectNumber.Value()
		if _, exists := l.pages.pageIndex[number]; !exists {
			l.pages.pageIndex[number] = len(l.pages.entries)
		}
		l.pages.entries = append(l.pages.entries, pdfPageEntry{
			dict:      dict,
			info:      info,
			resources: attrs.Resources,
			err:       nodeErr,
		})
		l.pages.geometries = append(l.pages.geometries, info)
		return nil
	default:
		return fmt.Errorf("%w: %s (%q)", errPDFPageTreeInvalidType, ref, pageType)
	}
}

// applyPDFInheritedPageAttrs 按 PDF 页面树继承规则更新 MediaBox、CropBox、
// Rotate 与 Resources；未出现的条目延续父节点值，出现时整体覆盖。
func applyPDFInheritedPageAttrs(xrt *model.XRefTable, node types.Dict, attrs *model.InheritedPageAttrs) error {
	if object, found := node.Find("MediaBox"); found {
		box, err := pdfInheritedPageBox(xrt, object)
		if err != nil {
			return fmt.Errorf("MediaBox: %w", err)
		}
		attrs.MediaBox = box
	}
	if object, found := node.Find("CropBox"); found {
		box, err := pdfInheritedPageBox(xrt, object)
		if err != nil {
			return fmt.Errorf("CropBox: %w", err)
		}
		attrs.CropBox = box
	}
	if object, found := node.Find("Rotate"); found {
		resolved, err := xrt.Dereference(object)
		if err != nil {
			return fmt.Errorf("解析 Rotate: %w", err)
		}
		switch value := resolved.(type) {
		case types.Integer:
			attrs.Rotate = value.Value()
		case types.Float:
			if xrt.ValidationMode == model.ValidationStrict {
				return fmt.Errorf("%w: %T", errPDFRotateInvalidType, resolved)
			}
			attrs.Rotate = int(math.Round(value.Value()))
		default:
			return fmt.Errorf("%w: %T", errPDFRotateInvalidType, resolved)
		}
	}
	if object, found := node.Find("Resources"); found {
		resources, err := xrt.DereferenceDict(object)
		if err != nil {
			return fmt.Errorf("解析 Resources: %w", err)
		}
		attrs.Resources = resources
	}
	return nil
}

func pdfInheritedPageBox(xrt *model.XRefTable, object types.Object) (*types.Rectangle, error) {
	array, err := xrt.DereferenceArray(object)
	if err != nil {
		return nil, err
	}
	if len(array) < 4 {
		return nil, errPDFRectangleTooShort
	}
	var values [4]float64
	for index := range values {
		number, err := xrt.DereferenceNumber(array[index])
		if err != nil {
			return nil, err
		}
		values[index] = number
	}
	return types.NewRectangle(values[0], values[1], values[2], values[3]), nil
}
