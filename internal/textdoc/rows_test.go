package textdoc

import (
	"math"
	"reflect"
	"testing"
)

func TestRowsPreservesCallerEntriesAndStableOrder(t *testing.T) {
	entries := []Entry{
		{Text: "后行", X: 1, Y: 8, Size: 2},
		{Text: "同行右", X: 5, Y: 2, Size: 2},
		{Text: "同行左一", X: 1, Y: 2, Size: 2},
		{Text: "同行左二", X: 1, Y: 2, Size: 2},
		{Text: "", X: 0, Y: 0},
		{Text: "非法坐标", X: math.Inf(1), Y: 0},
	}
	original := append([]Entry(nil), entries...)
	rows := Rows(entries)
	if !reflect.DeepEqual(entries, original) {
		t.Fatal("Rows 修改了调用方的条目切片")
	}
	want := [][]Entry{{entries[2], entries[3], entries[1]}, {entries[0]}}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("聚行或相同坐标的稳定排序错误：%+v", rows)
	}
	if got := RowsInPlace(entries); !reflect.DeepEqual(got, want) {
		t.Fatalf("原地过滤与聚行改变了结果：%+v", got)
	}
}
