package compare

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strconv"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
)

type dateLocation struct {
	start int64
	value string
}

// 只定位活动 Info 对象首字段中的直接日期串。其他布局仍报告文件字节不同。
var infoDatePrefix = regexp.MustCompile(`^(\d+)\s+(\d+)\s+obj\s*<<\s*/CreationDate\s*\((D:\d{14}(?:Z|[+-]\d{2}'?\d{2}'?)?)\)`)

func locateCreationDate(file *os.File, doc *model.Context) dateLocation {
	entry, ok := doc.FindTableEntryForIndRef(doc.Info)
	if !ok || entry.Free || entry.Compressed || entry.Offset == nil {
		return dateLocation{}
	}
	var prefix [512]byte
	n, err := file.ReadAt(prefix[:], *entry.Offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return dateLocation{}
	}
	m := infoDatePrefix.FindSubmatchIndex(prefix[:n])
	if m == nil || string(prefix[m[2]:m[3]]) != strconv.Itoa(doc.Info.ObjectNumber.Value()) ||
		string(prefix[m[4]:m[5]]) != strconv.Itoa(doc.Info.GenerationNumber.Value()) {
		return dateLocation{}
	}
	dict, err := doc.DereferenceDict(*doc.Info)
	value := string(prefix[m[6]:m[7]])
	if err != nil || dict["CreationDate"] != types.StringLiteral(value) {
		return dateLocation{}
	}
	return dateLocation{*entry.Offset + int64(m[6]), value}
}

//nolint:nilnil // 无法唯一归因是正常比较结果，报告中省略该字段。
func onlyCreationDate(ctx context.Context, a, b *snapshot) (*ValueChange, error) {
	left, right := a.pdf.creationDate, b.pdf.creationDate
	if left.value == "" || right.value == "" || left.value == right.value || left.start != right.start ||
		len(left.value) != len(right.value) || a.input.Size != b.input.Size {
		return nil, nil
	}
	f, err := os.Open(a.pdf.filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	g, err := os.Open(b.pdf.filename)
	if err != nil {
		return nil, err
	}
	defer g.Close()
	// 比较两个快照在日期前、后的全部字节，避免把别处的变化误归为时间变化。
	var x, y [64 << 10]byte
	for _, span := range [][2]int64{{0, left.start}, {left.start + int64(len(left.value)), a.input.Size}} {
		for pos := span[0]; pos < span[1]; {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			n := min(int64(len(x)), span[1]-pos)
			if _, err := f.ReadAt(x[:n], pos); err != nil {
				return nil, err
			}
			if _, err := g.ReadAt(y[:n], pos); err != nil {
				return nil, err
			}
			if !bytes.Equal(x[:n], y[:n]) {
				return nil, nil
			}
			pos += n
		}
	}
	return &ValueChange{Path: "/Info/CreationDate", Before: &left.value, After: &right.value}, nil
}
