package compare

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func testTextFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPlainTextAlignsInsertionsAndHighlightsChineseWithoutInventingPages(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	before := "共同开头\n合同金额100元\n保留一\n保留二\n删除行\n结尾\n"
	after := "共同开头\n合同金额200元\n新增行\n保留一\n保留二\n结尾"
	report, err := DocumentPair(t.Context(), testTextFile(t, "a.TXT", []byte(before)),
		testTextFile(t, "b.txt", []byte(after)), &DocumentPairOptions{PDFBackend: "不存在的后端"})
	if err != nil {
		t.Fatal(err)
	}
	result := report.Comparisons[0]
	if report.Text == nil || result.Text == nil || !report.HasTextComparison() || report.HasPackageComparison() ||
		report.PDF != nil || report.Image != nil || report.Options.Visual || report.Options.DPI != 0 ||
		len(result.Pages) != 0 || result.Equal || result.Text.Changes != 2 ||
		result.Text.Added != 1 || result.Text.Removed != 1 || result.Text.Modified != 2 {
		t.Fatalf("全文比较的能力、变化统计或结果不正确：%+v", result)
	}
	checkTextResultReconstruction(t, report)
	for _, block := range result.Text.Blocks {
		for _, row := range block.Rows {
			if row.Before == 2 && row.After == 2 {
				if len(row.Spans) < 3 || row.Coarse {
					t.Fatal("中文行内金额变化没有字符级高亮")
				}
			}
		}
	}
	for _, input := range report.Inputs {
		if input.Format != "txt" || len(input.Pages) != 0 {
			t.Fatal("TXT 被表示为文档页")
		}
		offset := 0
		for i, line := range input.Text.Lines {
			if line.Number != i+1 || line.Start != offset || line.End-line.Start != utf8.RuneCountInString(line.Text) {
				t.Fatal("来源行号或 Unicode 偏移不正确")
			}
			offset = line.End
		}
	}
}

func checkTextResultReconstruction(t *testing.T, report *Report) {
	t.Helper()
	var before, after strings.Builder
	lastA, lastB := 0, 0
	for _, block := range report.Comparisons[0].Text.Blocks {
		for _, row := range block.Rows {
			a, b := "", ""
			if row.Before > 0 {
				if row.Before != lastA+1 {
					t.Fatal("基准行丢失、重复或乱序")
				}
				lastA = row.Before
				a = report.Inputs[0].Text.Lines[row.Before-1].Text
				before.WriteString(a)
			}
			if row.After > 0 {
				if row.After != lastB+1 {
					t.Fatal("对比行丢失、重复或乱序")
				}
				lastB = row.After
				b = report.Inputs[1].Text.Lines[row.After-1].Text
				after.WriteString(b)
			}
			if len(row.Spans) > 0 {
				x, y := reconstructText(row.Spans)
				if x != a || y != b {
					t.Fatal("行内差异未保留原文与换行")
				}
			} else if a != b {
				t.Fatal("不同行没有差异明细")
			}
		}
	}
	if before.String() != textSourceContent(report.Inputs[0].Text) || after.String() != textSourceContent(report.Inputs[1].Text) {
		t.Fatal("差异未覆盖全文")
	}
}

func TestPlainTextNormalizesBOMAndLineEndingsButKeepsWhitespaceAndFinalNewlines(t *testing.T) {
	for _, pair := range [][2]string{
		{"\ufeff甲\r\n乙\r", "甲\n乙\n"}, {"", ""}, {" \t\n", " \t\r\n"},
	} {
		report, err := DocumentPair(t.Context(), testTextFile(t, "a.txt", []byte(pair[0])), testTextFile(t, "b.txt", []byte(pair[1])), nil)
		if err != nil || !report.Comparisons[0].Equal {
			t.Fatalf("仅编码或换行风格变化被判不同：%v", err)
		}
		checkTextResultReconstruction(t, report)
	}
	for _, pair := range [][2]string{
		{"甲\n", "甲"}, {"甲 乙", "甲乙"}, {"A", "a"}, {"甲，", "甲,"}, {"\n", ""}, {"甲\n\n", "甲\n"}, {"\t", " "},
	} {
		report, err := DocumentPair(t.Context(), testTextFile(t, "a.txt", []byte(pair[0])), testTextFile(t, "b.txt", []byte(pair[1])), nil)
		if err != nil || report.Comparisons[0].Equal {
			t.Fatalf("有效字符差异被忽略：%q → %q，%v", pair[0], pair[1], err)
		}
		checkTextResultReconstruction(t, report)
	}
}

func TestPlainTextDecodesUTF16AndExplicitGB18030AndRejectsBrokenEncodings(t *testing.T) {
	text := "中文😀\r\n第二行"
	for _, bigEndian := range []bool{false, true} {
		var order binary.ByteOrder = binary.LittleEndian
		bom := []byte{0xff, 0xfe}
		if bigEndian {
			order, bom = binary.BigEndian, []byte{0xfe, 0xff}
		}
		data := bytes.NewBuffer(bom)
		for _, unit := range utf16.Encode([]rune(text)) {
			var encoded [2]byte
			order.PutUint16(encoded[:], unit)
			data.Write(encoded[:])
		}
		report, err := DocumentPair(t.Context(), testTextFile(t, "utf16.txt", data.Bytes()),
			testTextFile(t, "utf8.txt", []byte(strings.ReplaceAll(text, "\r\n", "\n"))), nil)
		if err != nil || !report.Comparisons[0].Equal {
			t.Fatalf("UTF-16 未正确解码：%v", err)
		}
	}
	gb, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	path := testTextFile(t, "gb.txt", gb)
	other := testTextFile(t, "utf8.txt", []byte(text))
	if _, err := DocumentPair(t.Context(), path, other, nil); err == nil {
		t.Fatal("无 BOM 的非 UTF-8 编码被静默猜测")
	}
	report, err := DocumentPair(t.Context(), path, other, &DocumentPairOptions{TextEncodings: [2]string{"gb18030", "auto"}})
	if err != nil || !report.Comparisons[0].Equal || report.Inputs[0].Text.Encoding != "gb18030" {
		t.Fatalf("显式 GB18030 未正确解码：%v", err)
	}
	for _, entry := range []struct {
		data     []byte
		encoding string
	}{
		{[]byte{0xff}, "auto"}, {[]byte{0xff, 0xfe, 1}, "auto"},
		{[]byte{0xff, 0xfe, 0, 0xd8}, "auto"}, {[]byte{0xff, 0xfe, 0, 0xdc}, "auto"},
		{[]byte{0xff, 0xfe, 0, 0xd8, 1, 0}, "auto"},
		{[]byte{0xef, 0xbb, 0xbf, 'a'}, "utf-16le"}, {[]byte{0xff, 0xfe, 0, 0}, "auto"},
		{[]byte{0x81}, "gb18030"}, {[]byte{'a', 0}, "utf-8"}, {[]byte("a"), "unknown"},
	} {
		if _, _, err := decodePlainText(entry.data, entry.encoding); err == nil {
			t.Fatalf("无效编码未报错：%x / %s", entry.data, entry.encoding)
		}
	}
}

func TestPlainTextPreservesSnapshotAfterSourceChangesAndCancellation(t *testing.T) {
	path := testTextFile(t, "a.txt", []byte("原始文字\n"))
	other := testTextFile(t, "b.txt", []byte("修改文字\n"))
	report, err := DocumentPair(t.Context(), path, other, &DocumentPairOptions{OnProgress: func(p PDFProgress) {
		if p.Stage == "compare" {
			if err := os.WriteFile(path, []byte("新的文件内容"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte("原始文字\n"))
	if textSourceContent(report.Inputs[0].Text) != "原始文字\n" || report.Inputs[0].SHA256 != hex.EncodeToString(hash[:]) {
		t.Fatal("比较重读了更新后的原件或摘要不对应实际原文")
	}
	ctx, cancel := context.WithCancel(t.Context())
	_, err = DocumentPair(ctx, path, other, &DocumentPairOptions{OnProgress: func(p PDFProgress) {
		if p.Stage == "compare" {
			cancel()
		}
	}})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("取消未保留上下文错误：%v", err)
	}
}

func TestPlainTextBoundsInputAndKeepsLargeReplacementComplete(t *testing.T) {
	path := testTextFile(t, "too-big.txt", nil)
	if err := os.Truncate(path, maxPlainTextBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := DocumentPair(t.Context(), path, path, nil); err == nil {
		t.Fatal("超大文件未拒绝")
	}
	path = testTextFile(t, "many-lines.txt", []byte(strings.Repeat("\n", maxPlainTextLines+1)))
	if _, err := DocumentPair(t.Context(), path, path, nil); err == nil {
		t.Fatal("超出行数上限未拒绝")
	}
	var a, b strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&a, "旧行%d\n", i)
		fmt.Fprintf(&b, "新行%d\n", i)
	}
	before, after := a.String(), b.String()
	report, err := DocumentPair(t.Context(), testTextFile(t, "a.txt", []byte(before)), testTextFile(t, "b.txt", []byte(after)), nil)
	if err != nil || !report.Comparisons[0].Text.Coarse || report.Comparisons[0].Equal {
		t.Fatalf("大替换未明确回退：%v", err)
	}
	checkTextResultReconstruction(t, report)
	for _, ext := range []string{".png"} {
		if _, err := DocumentPair(t.Context(), "a.txt", "b"+ext, nil); err == nil {
			t.Fatal("未支持的文本混比没有明确拒绝")
		}
	}
}

func TestPlainTextReportEscapesInputAndExportsEveryFormat(t *testing.T) {
	report, err := DocumentPair(t.Context(), testTextFile(t, "<a>.txt", []byte("\n<script>alert(1)</script>\n甲\n")),
		testTextFile(t, "b.txt", []byte("\n<img src=x onerror=alert(1)>\n乙\n")), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"zh-Hans", "zh-Hant", "en"} {
		report.Options.Language = language
		for _, format := range []string{"html", "text", "markdown", "json"} {
			var output bytes.Buffer
			if err := WriteReport(&output, report, format); err != nil {
				t.Fatal(format, err)
			}
			if output.Len() == 0 {
				t.Fatal("报告为空")
			}
			if format == "html" || format == "markdown" {
				if strings.Contains(output.String(), "<script>alert(1)</script>") ||
					!strings.Contains(output.String(), "&lt;script&gt;") {
					t.Fatal("用户文本没有正确转义")
				}
			}
		}
	}
	report.Options.MaxReportBytes = 10
	if err := WriteReport(&bytes.Buffer{}, report, "html"); err == nil {
		t.Fatal("文本报告没有执行输出预算")
	}
}

func TestPlainTextReconstructsRandomLineChangesAndLargeLineIdentifiers(t *testing.T) {
	random := rand.New(rand.NewPCG(123, 456))
	for range 80 {
		var before, after strings.Builder
		for range 50 {
			line := fmt.Sprintf("第%d行😀\n", random.IntN(10))
			if random.IntN(3) != 0 {
				before.WriteString(line)
			}
			if random.IntN(3) != 0 {
				after.WriteString(line)
			}
		}
		report, err := DocumentPair(t.Context(), testTextFile(t, "a.txt", []byte(before.String())),
			testTextFile(t, "b.txt", []byte(after.String())), nil)
		if err != nil {
			t.Fatal(err)
		}
		checkTextResultReconstruction(t, report)
		if report.Comparisons[0].Equal != (before.String() == after.String()) {
			t.Fatal("随机行差异的全文结论不正确")
		}
	}
	var before strings.Builder
	for i := range 60_000 {
		fmt.Fprintf(&before, "唯一行%d\n", i)
	}
	after := strings.Replace(before.String(), "唯一行55999\n", "修改行55999\n", 1)
	report, err := DocumentPair(t.Context(), testTextFile(t, "a.txt", []byte(before.String())),
		testTextFile(t, "b.txt", []byte(after)), nil)
	if err != nil {
		t.Fatal(err)
	}
	if report.Comparisons[0].Equal || report.Comparisons[0].Text.Modified != 1 {
		t.Fatal("大量行的 ID 进入代理区后误判为相同")
	}
	checkTextResultReconstruction(t, report)
}
