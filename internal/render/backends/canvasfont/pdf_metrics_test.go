package canvasfont

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zc310/ofd/internal/fontrepair"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"github.com/zc310/ofd/internal/thirdparty/font"
	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/spec"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

type metricReader struct {
	*bytes.Reader

	read int
}

func (r *metricReader) ReadAt(buf []byte, off int64) (int, error) {
	n, err := r.Reader.ReadAt(buf, off)
	r.read += n
	return n, err
}

func TestPDFMetricTextAcceptsInvoiceAmountsButRejectsComplexRuns(t *testing.T) {
	for _, value := range []string{"050001700111", "金额（元）：¥1,234.50", "税率 13%", "￥-42.00"} {
		if !pdfMetricText(value) {
			t.Errorf("普通票据文字 %q 应允许使用度量视图", value)
		}
	}
	for _, value := range []string{"", "A\u0301", "汉\uFE00", "1\n2", "العربية", "a\u200db"} {
		if pdfMetricText(value) {
			t.Errorf("文字 %q 应回退到完整字体", value)
		}
	}
}

func TestPDFSealKeepsOnlySelectedOutlinesAtOriginalIDs(t *testing.T) {
	sfnt, err := font.ParseSFNT(bytes.Clone(goregular.TTF), 0)
	if err != nil {
		t.Fatal(err)
	}
	delete(sfnt.Tables, "GPOS")
	delete(sfnt.Tables, "GSUB")
	data := sfnt.Write()
	src := &metricReader{Reader: bytes.NewReader(data)}
	family := canvas.NewFontFamily("seal")
	defer family.Destroy()
	if err := loadPDFTables(family, src, int64(len(data)), 0, "ABA"); err != nil {
		t.Fatal(err)
	}
	got := family.Face(12).Font
	for _, r := range "AB" {
		id := sfnt.GlyphIndex(r)
		if got.GlyphIndex(r) != id || len(got.Glyf.Get(id)) == 0 || !bytes.Equal(got.Glyf.Get(id), sfnt.Glyf.Get(id)) {
			t.Fatalf("字形 %c 编号或轮廓改变", r)
		}
	}
	if src.read >= len(data) || len(got.Glyf.Get(sfnt.GlyphIndex('C'))) != 0 {
		t.Fatal("印章不应读取完整轮廓表")
	}
	if err := loadPDFTables(family, src, int64(len(data)), 0, "汉"); err == nil {
		t.Fatal("缺字应回退")
	}
}

func TestPDFSealRejectsCompositeGlyphAndHorizontalSubstitution(t *testing.T) {
	sfnt, err := font.ParseSFNT(bytes.Clone(goregular.TTF), 0)
	if err != nil {
		t.Fatal(err)
	}
	delete(sfnt.Tables, "GPOS")
	delete(sfnt.Tables, "GSUB")
	binary.BigEndian.PutUint16(sfnt.Glyf.Get(sfnt.GlyphIndex('A')), 0xffff)
	data := sfnt.Write()
	family := canvas.NewFontFamily("seal")
	defer family.Destroy()
	if err := loadPDFTables(family, bytes.NewReader(data), int64(len(data)), 0, "A"); err == nil {
		t.Fatal("复合字形不应省略依赖轮廓")
	}
	gsub := []byte{0, 1, 0, 0, 0, 0, 0, 10, 0, 0, 0, 1, 'v', 'e', 'r', 't', 0, 8}
	tables := map[string][]byte{"GSUB": gsub}
	if !sealShapingSupported(tables) {
		t.Fatal("横排不需要竖排替换")
	}
	copy(gsub[12:], "liga")
	if sealShapingSupported(tables) {
		t.Fatal("存在横排替换时应使用完整字体")
	}
}

func TestPDFMetricsSkipOutlinesAndKeepLegacyHeights(t *testing.T) {
	sfnt, err := font.ParseSFNT(goregular.TTF, 0)
	if err != nil {
		t.Fatal(err)
	}
	delete(sfnt.Tables, "GPOS")
	os2 := bytes.Clone(sfnt.Tables["OS/2"][:86])
	binary.BigEndian.PutUint16(os2, 1)
	sfnt.Tables["OS/2"] = os2
	sfnt.Tables["EBDT"] = make([]byte, 2<<20)
	data := sfnt.Write()
	src := &metricReader{Reader: bytes.NewReader(data)}
	light, full := canvas.NewFontFamily("light"), canvas.NewFontFamily("full")
	defer light.Destroy()
	defer full.Destroy()
	if err := loadPDFTables(light, src, int64(len(data)), 0, ""); err != nil {
		t.Fatal(err)
	}
	if err := loadExternalFont(full, data, 0, FontRegular); err != nil {
		t.Fatal(err)
	}
	a, b := light.Face(12), full.Face(12)
	if src.read >= len(data)-(2<<20) || len(a.Font.Tables["glyf"]) != 0 {
		t.Fatalf("不应完整读取点阵和轮廓：%d / %d", src.read, len(data))
	}
	if a.Metrics() != b.Metrics() || b.Font.OS2.SCapHeight == 0 || a.TextWidth("Hx") != b.TextWidth("Hx") {
		t.Fatalf("度量不一致：%+v / %+v", a.Metrics(), b.Metrics())
	}
}

func TestPDFMetricsReadSelectedCollectionFaceOnly(t *testing.T) {
	mono, err := font.ParseSFNT(gomono.TTF, 0)
	if err != nil {
		t.Fatal(err)
	}
	delete(mono.Tables, "GPOS")
	data := renderTestCollection(goregular.TTF, mono.Write())
	size := int64(len(data))
	src := &metricReader{Reader: bytes.NewReader(data)}
	light, full := canvas.NewFontFamily("light"), canvas.NewFontFamily("full")
	defer light.Destroy()
	defer full.Destroy()
	if err := loadPDFTables(light, src, size, 1, ""); err != nil {
		t.Fatal(err)
	}
	if err := loadExternalFont(full, data, 1, FontRegular); err != nil {
		t.Fatal(err)
	}
	a, b := light.Face(12), full.Face(12)
	if a.Metrics() != b.Metrics() || a.TextWidth("Wi") != b.TextWidth("Wi") || a.TextWidth("W") != a.TextWidth("i") {
		t.Fatal("集合度量没有使用指定的等宽字体面")
	}
	if src.read >= len(data)-len(goregular.TTF) {
		t.Fatalf("读取范围超出所选字体面：%d / %d", src.read, size)
	}
	for _, index := range []int{-1, 2} {
		if _, err := metricDirectory(src, size, index); err == nil {
			t.Fatalf("接受了越界字体面 %d", index)
		}
	}
	binary.BigEndian.PutUint32(data[16:], ^uint32(0))
	if _, err := metricDirectory(src, size, 1); err == nil {
		t.Fatal("接受了越界字体面目录")
	}
}

func TestPDFMetricsNeverReplaceFullSystemFont(t *testing.T) {
	if !systemFontLookupUsable() {
		t.Skip("该平台不枚举系统字体")
	}
	data, err := fontrepair.RepairWithGlyphs(goregular.TTF, []fontrepair.GlyphMapping{{Rune: '汉', Glyph: 36}})
	if err != nil {
		t.Fatal(err)
	}
	sfnt, err := font.ParseSFNT(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	delete(sfnt.Tables, "GPOS")
	dir := t.TempDir()
	data = append(sfnt.Write(), make([]byte, 2<<20)...)
	if err := os.WriteFile(filepath.Join(dir, "go.ttf"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := canvas.CacheSystemFonts(filepath.Join(dir, "index.gob"), []string{dir}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := canvas.CacheSystemFonts(filepath.Join(t.TempDir(), "restore.gob"), nil); err != nil {
			t.Error(err)
		}
	})
	model, err := creator.Marshal(creator.Document{
		ID: "pdf-metrics", Fonts: []creator.Font{{Name: "Logical", FontName: "Go"}},
		Pages: []creator.Page{{Items: []creator.Item{
			creator.Text{Font: "Logical", Size: 4, Width: 30, Height: 6, Value: "汉"},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ofd, err := parser.NewOFD(model)
	if err != nil {
		t.Fatal(err)
	}
	defer ofd.Close()
	fonts := NewFonts(ofd.Documents[0])
	defer fonts.Close()
	object := textObjectWith("汉")
	fonts.ForEachFont(func(id spec.StID, _ *spec.Font) bool {
		object.Font = spec.StRefID(id)
		return false
	})
	light := fonts.PDFReferenceFont(object)
	if light == nil || fonts.PDFReferenceFont(object) != light || len(canvasFamily(light).Face(12).Font.Tables["glyf"]) != 0 {
		t.Fatal("应复用独立的 PDF 度量视图")
	}
	object.CharDirection = 90
	if fonts.PDFReferenceFont(object) != nil {
		t.Fatal("旋转文字需要完整字体")
	}
	full, err := fonts.LoadFont(object.Font)
	if err != nil || full == nil || full == light || len(canvasFamily(full).Face(12).Font.Tables["glyf"]) == 0 {
		t.Fatalf("普通字体加载误用了 PDF 度量视图：%v", err)
	}
	t.Run("同路径同大小字体更新后新文档使用实际字宽", func(t *testing.T) {
		path := filepath.Join(dir, "go.ttf")
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		old := canvasFamily(light).Face(12).Font
		id := old.GlyphIndex('汉')
		width := old.GlyphAdvance(id) + 1
		binary.BigEndian.PutUint16(sfnt.Tables["hmtx"][4*int(id):], width)
		copy(data, sfnt.Write())
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		updated := info.ModTime().Add(time.Minute)
		if err := os.Chtimes(path, updated, updated); err != nil {
			t.Fatal(err)
		}
		next := NewFonts(ofd.Documents[0])
		defer next.Close()
		object.CharDirection = 0
		got := next.PDFReferenceFont(object)
		if got == nil || got == light || canvasFamily(got).Face(12).Font.GlyphAdvance(id) != width {
			t.Fatal("同名字体更新后仍使用旧度量")
		}
	})
}
