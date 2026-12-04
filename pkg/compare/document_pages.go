package compare

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/zc310/ofd/internal/parser"
)

// ErrDocumentSelection 表示文档选页模式、范围或页对无效。
var ErrDocumentSelection = errors.New("文档选页参数无效")

// DocumentPageSelection 指定文档之间的局部比较。nil 表示沿用整份文档检查。
// Mode 为 ranges（默认，按两侧选中页的顺序配对）或 pairs（只比较列出的页对）。
// Pages 使用原始全局页码，例如 "1-3,5"；空值选择该侧全部页。
// Pairs 使用 "2:3,4:7" 格式，两侧页码均不可重复；pairs 模式不同时设置 Pages。
type DocumentPageSelection struct {
	Mode  string    `json:"mode"`
	Pages [2]string `json:"pages,omitempty"`
	Pairs string    `json:"pairs,omitempty"`
}

// DocumentPagePlan 保存确定的原始页配对。某侧为 0 表示该侧缺页。
type DocumentPagePlan struct {
	Pairs    []PagePair
	Selected [2]int
}

func normalizeDocumentSelection(selection *DocumentPageSelection) (*DocumentPageSelection, error) {
	if selection == nil {
		return nil, nil //nolint:nilnil // nil 表示调用方未启用局部比较。
	}
	value := *selection
	if value.Mode == "" {
		value.Mode = "ranges"
	}
	switch value.Mode {
	case "ranges":
		if value.Pairs != "" {
			return nil, fmt.Errorf("%w: 页范围模式不能同时指定页对", ErrDocumentSelection)
		}
		for i, spec := range value.Pages {
			ranges, err := ParsePageRanges(spec)
			if err != nil {
				return nil, fmt.Errorf("%w: %w", ErrDocumentSelection, err)
			}
			for _, r := range ranges {
				if r.Last > 10000 {
					return nil, fmt.Errorf("%w: 文档页码不能超过 10000", ErrDocumentSelection)
				}
			}
			value.Pages[i] = formatPageRanges(ranges)
		}
	case "pairs":
		if value.Pages != [2]string{} {
			return nil, fmt.Errorf("%w: 指定页对模式不能同时设置页范围", ErrDocumentSelection)
		}
		pairs, err := ParsePageMap(value.Pairs)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrDocumentSelection, err)
		}
		if len(pairs) == 0 {
			return nil, fmt.Errorf("%w: 请至少指定一对页面", ErrDocumentSelection)
		}
		parts := make([]string, len(pairs))
		for i, pair := range pairs {
			if pair.Before > 10000 || pair.After > 10000 {
				return nil, fmt.Errorf("%w: 文档页码不能超过 10000", ErrDocumentSelection)
			}
			parts[i] = fmt.Sprintf("%d:%d", pair.Before, pair.After)
		}
		value.Pairs = strings.Join(parts, ",")
	default:
		return nil, fmt.Errorf("%w: 文档选页模式必须为 ranges 或 pairs", ErrDocumentSelection)
	}
	return &value, nil
}

func formatPageRanges(ranges []PageRange) string {
	parts := make([]string, len(ranges))
	for i, r := range ranges {
		parts[i] = strconv.Itoa(r.First)
		if r.Last != r.First {
			parts[i] += "-" + strconv.Itoa(r.Last)
		}
	}
	return strings.Join(parts, ",")
}

func documentSelectionRanges(selection *DocumentPageSelection) [2]string {
	if selection.Mode == "ranges" {
		return selection.Pages
	}
	pairs, _ := ParsePageMap(selection.Pairs) // 调用方已完成语法校验。
	var ranges [2][]PageRange
	for _, pair := range pairs {
		ranges[0] = append(ranges[0], PageRange{pair.Before, pair.Before})
		ranges[1] = append(ranges[1], PageRange{pair.After, pair.After})
	}
	var result [2]string
	for i := range result {
		merged, _ := ParsePageRanges(formatPageRanges(ranges[i]))
		result[i] = formatPageRanges(merged)
	}
	return result
}

// PlanDocumentPages 按两侧实际总页数生成配对预览，不读取输入或渲染。
// 实际比较会使用快照的总页数重新校验，不依赖预览时的文件状态。
func PlanDocumentPages(counts [2]int, selection *DocumentPageSelection) (DocumentPagePlan, error) {
	var plan DocumentPagePlan
	selected, err := normalizeDocumentSelection(selection)
	if err != nil {
		return plan, err
	}
	for _, count := range counts {
		if count < 1 || count > 10000 {
			return plan, fmt.Errorf("%w: 文档总页数须为 1–10000", ErrDocumentSelection)
		}
	}
	if selected != nil && selected.Mode == "pairs" {
		plan.Pairs, _ = ParsePageMap(selected.Pairs)
		for _, pair := range plan.Pairs {
			if pair.Before > counts[0] || pair.After > counts[1] {
				return DocumentPagePlan{}, fmt.Errorf("%w: 指定页对 %d:%d 超过文档实际页数 %d:%d", ErrDocumentSelection, pair.Before, pair.After, counts[0], counts[1])
			}
		}
		plan.Selected = [2]int{len(plan.Pairs), len(plan.Pairs)}
		return plan, nil
	}
	var specs [2]string
	if selected != nil {
		specs = selected.Pages
	}
	var numbers [2][]int
	for side, count := range counts {
		ranges, _ := ParsePageRanges(specs[side])
		for _, r := range ranges {
			if r.Last > count {
				return plan, fmt.Errorf("%w: 第 %d 份文档的页范围 %q 超过实际总页数 %d", ErrDocumentSelection, side+1, specs[side], count)
			}
		}
		for number := 1; number <= count; number++ {
			if pageSelected(ranges, number) {
				numbers[side] = append(numbers[side], number)
			}
		}
		plan.Selected[side] = len(numbers[side])
	}
	for i := range max(len(numbers[0]), len(numbers[1])) {
		var pair PagePair
		if i < len(numbers[0]) {
			pair.Before = numbers[0][i]
		}
		if i < len(numbers[1]) {
			pair.After = numbers[1][i]
		}
		plan.Pairs = append(plan.Pairs, pair)
	}
	return plan, nil
}

// DocumentPageCount 只检查文档目录和页数，供选页预览使用，不提取文字或渲染。
// 输入仍受 512 MiB 和 10000 页限制；比较时会重新读取独立快照。
func DocumentPageCount(ctx context.Context, filename string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	info, err := os.Stat(filename)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("%w: 输入不是普通文件", ErrDocumentSelection)
	}
	if info.Size() > maxOFDInputBytes {
		return 0, fmt.Errorf("%w: 文档超过输入大小限制 512 MiB，选页不能绕过文件加载限制", parser.ErrInputTooLarge)
	}
	var count int
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".ofd":
		doc, err := parser.NewOFD(filename, parser.Options{MaxInputBytes: maxOFDInputBytes}) //nolint:contextcheck // 解析器不接收上下文，前后检查取消。
		if err != nil {
			return 0, err
		}
		defer doc.Close()
		for _, body := range doc.Documents {
			count += len(body.Pages)
		}
	case ".pdf":
		file, err := os.Open(filename)
		if err != nil {
			return 0, err
		}
		defer file.Close()
		options, err := NormalizePDFOptions(PDFOptions{})
		if err != nil {
			return 0, err
		}
		conf, err := pdfStructureConfiguration(options)
		if err != nil {
			return 0, err
		}
		document, err := api.ReadContext(ctx, file, conf)
		if err != nil {
			return 0, err
		}
		if document.Encrypt != nil {
			return 0, fmt.Errorf("%w: 不支持加密 PDF，请先解密后比较", errPDFInput)
		}
		if err := document.EnsurePageCount(); err != nil {
			return 0, err
		}
		count = document.PageCount
	default:
		return 0, errDocumentFormat
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if count < 1 || count > 10000 {
		return 0, fmt.Errorf("%w: 文档总页数须为 1–10000", ErrDocumentSelection)
	}
	return count, nil
}
