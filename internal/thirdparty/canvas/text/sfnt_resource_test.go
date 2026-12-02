//go:build !harfbuzz || js

package text

import (
	"bytes"
	"testing"
)

func TestSFNTResourceBorrowsOnlyRequestedTable(t *testing.T) {
	data := []byte{1, 2, 3, 4}
	resource := sfntResource{Reader: bytes.NewReader(data), data: data}
	table, err := resource.Slice(1, 3)
	if err != nil || len(table) != 2 || cap(table) != 2 || &table[0] != &data[1] {
		t.Fatalf("字体表应借用原始字节，容量止于表尾: %v, %v", table, err)
	}
	for _, span := range [][2]int64{{-1, 1}, {2, 1}, {1, 5}, {4, 4}} {
		if _, err := resource.Slice(span[0], span[1]); err == nil {
			t.Errorf("接受了越界的字体表 %v", span)
		}
	}
}
