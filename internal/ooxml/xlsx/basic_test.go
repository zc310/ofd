package xlsx

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
)

func readPart(t *testing.T, data []byte, name string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, zf := range zr.File {
		if zf.Name != name {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	t.Fatalf("XLSX 缺少 %s", name)
	return ""
}

// TestDefaultFillIsTransparent 确认默认填充不是无 fgColor 的 solid：
// 否则 Excel 会把未显式设置底色的单元格渲染成黑色。
func TestDefaultFillIsTransparent(t *testing.T) {
	f := NewFile()
	styleID, err := f.NewStyle(&Style{
		Font:      &Font{Family: "Microsoft YaHei", Size: 10, Color: "1F2937"},
		Fill:      Fill{Type: "pattern", Pattern: 1, Color: []string{"DDEBF7"}},
		Alignment: &Alignment{Horizontal: "left"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellValue("Sheet1", "A1", "标题"); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellStyle("Sheet1", "A1", "A1", styleID); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	styles := readPart(t, buf.Bytes(), "xl/styles.xml")
	if !strings.Contains(styles, `<fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>`) {
		t.Fatalf("默认填充应为 none/gray125：%s", styles)
	}
	if strings.Contains(styles, `<patternFill patternType="solid"></patternFill>`) {
		t.Fatalf("存在无 fgColor 的 solid 填充，单元格会显示成黑色：%s", styles)
	}
	// solid 填充不能带 bgColor indexed="64"，否则部分软件按索引色渲染会变黑或变白。
	if strings.Contains(styles, `<bgColor indexed="64"/>`) {
		t.Fatalf("solid 填充包含 indexed bgColor，跨软件颜色不一致：%s", styles)
	}
}

// TestWriteIsReproducible 校验同样的输入产出字节相同的包：
// 部件顺序与 ZIP 时间戳都可能让输出漂移。
func TestWriteIsReproducible(t *testing.T) {
	build := func() []byte {
		f := NewFile()
		if err := f.SetCellValue("Sheet1", "A1", "标题"); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if err := f.Write(&buf); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	if first, second := build(), build(); !bytes.Equal(first, second) {
		t.Error("同样输入产出了不同的 ZIP 字节，输出不可复现")
	}
}

// TestWriteRejectsNilOutput 校验输出为 nil 时返回错误而不是 panic。
func TestWriteRejectsNilOutput(t *testing.T) {
	if err := NewFile().Write(nil); err == nil {
		t.Fatal("输出为 nil 时应报错")
	}
}

// TestContentTypesFirst 校验 [Content_Types].xml 是第一个 ZIP 条目。
func TestContentTypesFirst(t *testing.T) {
	f := NewFile()
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(zr.File))
	for _, file := range zr.File {
		names = append(names, file.Name)
	}
	if len(names) == 0 || names[0] != "[Content_Types].xml" {
		t.Fatalf("第一个条目 = %v，期望 [Content_Types].xml", names)
	}
}

// TestWriteWorkbookRoundTrip 确认自实现 XLSX 的关键元素（工作表、数值格式、合并、
// 冻结窗格与自动筛选）能正确写出并读回。
func TestWriteWorkbookRoundTrip(t *testing.T) {
	f := NewFile()
	if err := f.SetSheetName("Sheet1", "明细"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.NewSheet("汇总"); err != nil {
		t.Fatal(err)
	}
	fmtCode := "#,##0.00;[Red]-#,##0.00"
	styleID, err := f.NewStyle(&Style{CustomNumFmt: &fmtCode})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.MergeCell("明细", "A1", "C1"); err != nil {
		t.Fatal(err)
	}
	values := []any{"发票", 100.0, "正常"}
	if err := f.SetSheetRow("明细", "A4", &values); err != nil {
		t.Fatal(err)
	}
	if err := f.SetCellStyle("明细", "B4", "B4", styleID); err != nil {
		t.Fatal(err)
	}
	if err := f.SetPanes("明细", &Panes{Freeze: true, YSplit: 4, TopLeftCell: "A5"}); err != nil {
		t.Fatal(err)
	}
	if err := f.AutoFilter("明细", "A4:C4", nil); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}

	rf, err := OpenReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rf.Close() }()
	if list := rf.GetSheetList(); len(list) != 2 || list[0] != "明细" || list[1] != "汇总" {
		t.Fatalf("sheets = %v", list)
	}
	if got, err := rf.GetCellValue("明细", "B4"); err != nil || got != "100.00" {
		t.Fatalf("B4 = %q, err = %v", got, err)
	}
	cellStyle, err := rf.GetCellStyle("明细", "B4")
	if err != nil {
		t.Fatal(err)
	}
	style, err := rf.GetStyle(cellStyle)
	if err != nil || style.CustomNumFmt == nil || !strings.Contains(*style.CustomNumFmt, "0.00") {
		t.Fatalf("数字格式 = %+v, err = %v", style, err)
	}
	panes, err := rf.GetPanes("明细")
	if err != nil || !panes.Freeze || panes.YSplit != 4 {
		t.Fatalf("panes = %+v, err = %v", panes, err)
	}
	sheet := readPart(t, buf.Bytes(), "xl/worksheets/sheet1.xml")
	if !strings.Contains(sheet, `<mergeCell ref="A1:C1"/>`) {
		t.Fatalf("缺少合并区域：%s", sheet)
	}
	if !strings.Contains(sheet, `<autoFilter ref="$A$4:$C$4"/>`) {
		t.Fatalf("缺少自动筛选：%s", sheet)
	}
}
