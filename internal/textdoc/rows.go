package textdoc

import (
	"cmp"
	"math"
	"slices"
	"strings"
)

// Rows 按 Y 坐标把文字条目聚成行，行内按 X 排序。
func Rows(entries []Entry) [][]Entry {
	return RowsInPlace(slices.Clone(entries))
}

// RowsInPlace 消费调用方独占的条目切片，原地过滤和排序，避免再次复制整页文字。
func RowsInPlace(entries []Entry) [][]Entry {
	valid := entries[:0]
	for _, entry := range entries {
		if entry.Text == "" || !Finite(entry.X) || !Finite(entry.Y) {
			continue
		}
		valid = append(valid, entry)
	}
	if len(valid) == 0 {
		return nil
	}
	slices.SortStableFunc(valid, func(a, b Entry) int {
		if order := cmp.Compare(a.Y, b.Y); order != 0 {
			return order
		}
		return cmp.Compare(a.X, b.X)
	})

	rows := make([][]Entry, 0)
	for start := 0; start < len(valid); {
		rowY := valid[start].Y
		rowSize := valid[start].Size
		end := start + 1
		for end < len(valid) {
			if valid[end].Y-rowY > RowTolerance(rowSize, valid[end].Size, 1) {
				break
			}
			if valid[end].Size > rowSize {
				rowSize = valid[end].Size
			}
			end++
		}
		row := valid[start:end]
		slices.SortStableFunc(row, func(a, b Entry) int { return cmp.Compare(a.X, b.X) })
		rows = append(rows, row)
		start = end
	}
	return rows
}

// JoinText 用空格连接一行中的所有文字。
func JoinText(row []Entry) string {
	var builder strings.Builder
	for i, entry := range row {
		if i > 0 {
			builder.WriteByte(' ')
		}
		builder.WriteString(entry.Text)
	}
	return builder.String()
}

// RowTop 返回一行的最小 Y 坐标。
func RowTop(row []Entry) float64 {
	top := math.Inf(1)
	for _, entry := range row {
		if entry.Y < top {
			top = entry.Y
		}
	}
	return top
}

// RowLeft 返回一行的最小 X 坐标。
func RowLeft(row []Entry) float64 {
	left := math.Inf(1)
	for _, entry := range row {
		if entry.X < left {
			left = entry.X
		}
	}
	return left
}

// RowRight 返回一行的最大右边界。
func RowRight(row []Entry) float64 {
	right := math.Inf(-1)
	for _, entry := range row {
		if end := entry.X + entry.Width; end > right {
			right = end
		}
	}
	return right
}

// RowSize 返回一行中的最大字号。
func RowSize(row []Entry) float64 {
	size := 0.0
	for _, entry := range row {
		if entry.Size > size {
			size = entry.Size
		}
	}
	return size
}

// RowTolerance 返回聚行时允许的纵向容差。
func RowTolerance(a, b, unit float64) float64 {
	size := math.Max(a, b)
	if !Finite(size) || size <= 0 {
		return unit
	}
	return size * 0.5
}
