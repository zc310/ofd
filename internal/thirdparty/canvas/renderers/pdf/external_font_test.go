package pdf

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
	ctext "github.com/zc310/ofd/internal/thirdparty/canvas/text"
	"golang.org/x/image/font/gofont/goregular"
)

// 简单字体每份最多 255 个字符码；切换资源后文字和原文映射仍须连续。
func TestExternalFontPreservesTextAcrossCodeBanks(t *testing.T) {
	tool, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("缺少 pdftotext")
	}
	family := canvas.NewFontFamily("external")
	if err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular); err != nil {
		t.Fatal(err)
	}
	font := family.Face(10, canvas.Black).Font
	font.Source = canvas.FontSourceExternal
	gid := font.GlyphIndex('A')
	glyphs := make([]ctext.Glyph, 300)
	var expected strings.Builder
	for i := range glyphs {
		value := fmt.Sprintf("%03d", i)
		expected.WriteString(value)
		glyphs[i] = ctext.Glyph{ID: gid, Text: value, XAdvance: int32(font.GlyphAdvance(gid))}
	}
	var output bytes.Buffer
	writer := newPDFWriter(&output)
	writer.omitExternalFonts = true
	page := writer.NewPage(1000, 40)
	page.StartTextObject()
	page.SetFont(font, 4, ctext.LeftToRight)
	page.SetTextPosition(canvas.Identity.Translate(5, 20))
	page.WriteText(canvas.HorizontalTB, glyphs)
	page.EndTextObject()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), tool, "-raw", "-", "-")
	cmd.Stdin = bytes.NewReader(output.Bytes())
	text, err := cmd.Output()
	if err != nil || !strings.Contains(string(text), expected.String()) {
		t.Fatalf("跨字体资源后文字丢失: %v, %q", err, text)
	}
}

// 本机回退字体没有中文字形时，PDF 仍须让目标机按 Unicode 定位中文字。
func TestExternalFontMapsChineseWithoutLocalGlyphs(t *testing.T) {
	family := canvas.NewFontFamily("latin fallback")
	if err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular); err != nil {
		t.Fatal(err)
	}
	font := family.Face(10, canvas.Black).Font
	font.Source = canvas.FontSourceExternal
	if font.GlyphIndex('中') != 0 {
		t.Fatal("测试回退字体不应包含中文字形")
	}
	var output bytes.Buffer
	writer := newPDFWriter(&output)
	writer.omitExternalFonts = true
	page := writer.NewPage(100, 40)
	page.StartTextObject()
	page.SetFont(font, 4, ctext.LeftToRight)
	page.WriteText(canvas.HorizontalTB, []ctext.Glyph{
		{ID: 0, Text: "中", XAdvance: int32(font.GlyphAdvance(0))},
		{ID: font.GlyphIndex('A'), Text: "A", XAdvance: int32(font.GlyphAdvance(font.GlyphIndex('A')))},
	})
	page.EndTextObject()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(output.Bytes(), []byte("/Ordering(GB1)")) {
		t.Fatal("没有为转换机缺失的中文字形写出标准字符映射")
	}
	if tool, err := exec.LookPath("pdftotext"); err == nil {
		cmd := exec.CommandContext(t.Context(), tool, "-raw", "-", "-")
		cmd.Stdin = bytes.NewReader(output.Bytes())
		text, err := cmd.Output()
		if err != nil || !strings.Contains(string(text), "中A") {
			t.Fatalf("缺字和切换字体后的文字提取失败: %v, %q", err, text)
		}
	}
}
