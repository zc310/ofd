package report

import (
	"errors"
	"fmt"
	"slices"
)

var (
	errTableWidthMode = errors.New("固定列宽、自动列宽与比例列宽只能选择一种")
	errTableWeight    = errors.New("报告表格列权重必须为有限正数")
)

// tableWidths 只计算固定和比例列宽。自动模式由 flow 在排版时测量。
func tableWidths(n int, available float64, fixed []float64, opts TableOptions) ([]float64, error) {
	weights := opts.ColumnWeights
	if n == 0 {
		return nil, errTableWidths
	}
	if opts.AutoWidth && len(weights) > 0 || len(fixed) > 0 && (opts.AutoWidth || len(weights) > 0) {
		return nil, errTableWidthMode
	}
	var widths []float64
	switch {
	case opts.AutoWidth:
		return nil, nil
	case len(weights) > 0:
		if len(weights) != n {
			return nil, errTableWidths
		}
		// 先按最大值归一化，避免多个大权重直接相加溢出。
		largest := 0.0
		for i, w := range weights {
			if !positiveFinite(w) {
				return nil, fmt.Errorf("%w: 第 %d 列为 %g", errTableWeight, i+1, w)
			}
			largest = max(largest, w)
		}
		widths = make([]float64, n)
		sum := 0.0
		for i, w := range weights {
			widths[i] = w / largest
			sum += widths[i]
		}
		for i := range widths {
			widths[i] = available * (widths[i] / sum)
		}
	default:
		if len(fixed) != n {
			return nil, errTableWidths
		}
		widths = slices.Clone(fixed)
	}
	total := 0.0
	for i, width := range widths {
		if !positiveFinite(width - 3) {
			return nil, fmt.Errorf("%w: 第 %d 列为 %gmm", errTableColumnWidth, i+1, width)
		}
		total += width
	}
	if total > available+0.001 {
		return nil, fmt.Errorf("%w: %gmm > %gmm", errTableTooWide, total, available)
	}
	return widths, nil
}
