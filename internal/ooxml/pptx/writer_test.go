package pptx

import (
	"archive/zip"
	"bytes"
	"image"
	"io"
	"strings"
	"testing"
	"time"
)

// TestWriteProducesPresentationPackage 校验包内部件顺序、幻灯片尺寸、
// 透明文字层与文档属性。
func TestWriteProducesPresentationPackage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var buf bytes.Buffer
	err := Write(&buf, Options{
		Title:    "演示",
		Created:  time.Date(2026, 12, 24, 8, 30, 0, 0, time.UTC),
		Modified: time.Date(2026, 12, 24, 9, 45, 0, 0, time.UTC),
	}, 210, 297, []Slide{
		{
			WidthMM:  210,
			HeightMM: 297,
			Image:    img,
			Name:     "page-1",
			Texts: []TextRun{{
				Text: "标题 & <测试>", XMM: 10, YMM: 20, WidthMM: 50, HeightMM: 10, FontMM: 7,
			}},
		},
		{
			WidthMM:   105,
			HeightMM:  148.5,
			OffsetXMM: 52.5,
			OffsetYMM: 74.25,
			Image:     img,
			Name:      "page-2",
		},
	})
	if err != nil {
		t.Fatalf("写出失败: %v", err)
	}

	names, parts := readPackage(t, buf.Bytes())
	// [Content_Types].xml 必须是第一个条目，部分阅读器依赖 OPC 惯例。
	want := []string{
		"[Content_Types].xml",
		"_rels/.rels",
		"ppt/presentation.xml",
		"ppt/_rels/presentation.xml.rels",
		"ppt/slideMasters/slideMaster1.xml",
		"ppt/slideMasters/_rels/slideMaster1.xml.rels",
		"ppt/slideLayouts/slideLayout1.xml",
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels",
		"ppt/theme/theme1.xml",
		"ppt/slides/slide1.xml",
		"ppt/slides/_rels/slide1.xml.rels",
		"ppt/media/image1.png",
		"ppt/slides/slide2.xml",
		"ppt/slides/_rels/slide2.xml.rels",
		"ppt/media/image2.png",
		"docProps/core.xml",
	}
	if len(names) != len(want) {
		t.Fatalf("部件数量 = %d（%v），期望 %d", len(names), names, len(want))
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("第 %d 个部件 = %s，期望 %s", i, names[i], want[i])
		}
	}

	// 210mm × 297mm = 7560000 × 10692000 EMU。
	presentation := parts["ppt/presentation.xml"]
	for _, snippet := range []string{
		`<p:sldSz cx="7560000" cy="10692000">`,
		`<p:sldId id="256" r:id="rId2">`,
		`<p:sldId id="257" r:id="rId3">`,
	} {
		if !strings.Contains(presentation, snippet) {
			t.Errorf("presentation.xml 缺少 %s\n%s", snippet, presentation)
		}
	}

	slide := parts["ppt/slides/slide1.xml"]
	for _, snippet := range []string{
		"<p:pic>",
		`r:embed="rId2"`,
		`<a:t>标题 &amp; &lt;测试&gt;</a:t>`,
		// 透明文字层用于复制/检索，不能可见。
		`<a:alpha val="0">`,
	} {
		if !strings.Contains(slide, snippet) {
			t.Errorf("slide1.xml 缺少 %s\n%s", snippet, slide)
		}
	}
	// 第二页按比例居中：52.5mm × 74.25mm = 1890000 × 2673000 EMU。
	slide2 := parts["ppt/slides/slide2.xml"]
	if !strings.Contains(slide2, `<a:off x="1890000" y="2673000">`) {
		t.Errorf("slide2.xml 缺少居中偏移\n%s", slide2)
	}

	contentTypes := parts["[Content_Types].xml"]
	for _, snippet := range []string{
		`Extension="png"`,
		`PartName="/ppt/slides/slide2.xml"`,
		`PartName="/docProps/core.xml"`,
	} {
		if !strings.Contains(contentTypes, snippet) {
			t.Errorf("[Content_Types].xml 缺少 %s\n%s", snippet, contentTypes)
		}
	}
	for _, snippet := range []string{
		"http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument",
		`Target="docProps/core.xml"`,
	} {
		if !strings.Contains(parts["_rels/.rels"], snippet) {
			t.Errorf("_rels/.rels 缺少 %s\n%s", snippet, parts["_rels/.rels"])
		}
	}
	core := parts["docProps/core.xml"]
	for _, snippet := range []string{
		`<dc:title>演示</dc:title>`,
		`<dcterms:created xsi:type="dcterms:W3CDTF">2026-12-24T08:30:00Z</dcterms:created>`,
		`<dcterms:modified xsi:type="dcterms:W3CDTF">2026-12-24T09:45:00Z</dcterms:modified>`,
	} {
		if !strings.Contains(core, snippet) {
			t.Errorf("core.xml 缺少 %s\n%s", snippet, core)
		}
	}
}

// TestWriteRejectsInvalidInput 校验参数在进入写包前被拒绝。
func TestWriteRejectsInvalidInput(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	valid := Slide{WidthMM: 210, HeightMM: 297, Image: img}
	cases := []struct {
		name       string
		output     io.Writer
		width      float64
		height     float64
		slides     []Slide
		wantErrSub string
	}{
		{name: "空输出", output: nil, width: 210, height: 297, slides: []Slide{valid}, wantErrSub: "输出参数"},
		{name: "无页面", output: &bytes.Buffer{}, width: 210, height: 297, wantErrSub: "没有可写入"},
		{name: "幻灯片尺寸无效", output: &bytes.Buffer{}, width: 0, height: 297, slides: []Slide{valid}, wantErrSub: "尺寸无效"},
		{name: "页面尺寸无效", output: &bytes.Buffer{}, width: 210, height: 297, slides: []Slide{{Image: img}}, wantErrSub: "第1页"},
		{name: "缺少图像", output: &bytes.Buffer{}, width: 210, height: 297, slides: []Slide{{WidthMM: 210, HeightMM: 297}}, wantErrSub: "缺少图像"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			err := Write(test.output, Options{}, test.width, test.height, test.slides)
			if err == nil {
				t.Fatal("应返回错误")
			}
			if !strings.Contains(err.Error(), test.wantErrSub) {
				t.Errorf("错误信息 = %v，应包含 %q", err, test.wantErrSub)
			}
		})
	}
}

// TestWriteIsReproducible 校验设置标题但未指定时间戳时，同样输入产出字节相同的包。
func TestWriteIsReproducible(t *testing.T) {
	build := func() []byte {
		var buf bytes.Buffer
		err := Write(&buf, Options{Title: "演示"}, 210, 297, []Slide{{
			WidthMM: 210, HeightMM: 297, Image: image.NewRGBA(image.Rect(0, 0, 1, 1)),
		}})
		if err != nil {
			t.Fatalf("写出失败: %v", err)
		}
		return buf.Bytes()
	}
	if first, second := build(), build(); !bytes.Equal(first, second) {
		t.Error("同样输入产出了不同的 ZIP 字节，输出不可复现")
	}
}

// readPackage 读出 ZIP 的部件顺序与内容。
func readPackage(t *testing.T, data []byte) ([]string, map[string]string) {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("产物不是合法 ZIP: %v", err)
	}
	names := make([]string, 0, len(reader.File))
	parts := make(map[string]string, len(reader.File))
	for _, file := range reader.File {
		names = append(names, file.Name)
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("打开 %s 失败: %v", file.Name, err)
		}
		content, err := io.ReadAll(rc)
		if err != nil {
			_ = rc.Close()
			t.Fatalf("读取 %s 失败: %v", file.Name, err)
		}
		if err := rc.Close(); err != nil {
			t.Fatalf("关闭 %s 失败: %v", file.Name, err)
		}
		parts[file.Name] = string(content)
	}
	return names, parts
}
