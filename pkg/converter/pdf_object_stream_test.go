package converter

import (
	"bytes"
	"testing"
)

// 多批页面对象流必须保留页序和每页链接，并能被独立 PDF 解析器读取。
func TestPDFCompressedPageObjectsPreserveThousandPagesAndLinks(t *testing.T) {
	const input = "../../testdata/ofd-creator/1000-pages.ofd"
	requireRenderFixture(t, input)
	var output bytes.Buffer
	if err := PDF(t.Context(), input, &output); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(output.Bytes(), []byte("/Type/ObjStm")) {
		t.Fatal("多页 PDF 缺少压缩对象流")
	}
	links := readPDFLinkAnnotations(t, output.Bytes())
	if len(links) != 1000 {
		t.Fatalf("链接数量 = %d，期望 1000", len(links))
	}
	for i, link := range links {
		if link.page != i+1 || link.uri != "https://github.com/zc310/ofd" {
			t.Fatalf("第 %d 页链接错误: %+v", i+1, link)
		}
	}
	if output.Len() >= 400000 {
		t.Fatalf("页面对象压缩后 PDF 过大: %d 字节", output.Len())
	}
}
