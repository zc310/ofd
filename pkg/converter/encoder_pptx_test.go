package converter

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
)

func TestPPTXProducesValidPackage(t *testing.T) {
	var output bytes.Buffer
	if err := PPTX(context.Background(), "../../testdata/ofd-creator/helloworld.ofd", &output); err != nil {
		t.Fatalf("PPTX() error = %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatalf("输出不是合法 zip: %v", err)
	}
	need := map[string]bool{
		"[Content_Types].xml":               false,
		"_rels/.rels":                       false,
		"ppt/presentation.xml":              false,
		"ppt/_rels/presentation.xml.rels":   false,
		"ppt/slides/slide1.xml":             false,
		"ppt/slides/_rels/slide1.xml.rels":  false,
		"ppt/media/image1.png":              false,
		"ppt/slideMasters/slideMaster1.xml": false,
		"ppt/slideLayouts/slideLayout1.xml": false,
		"ppt/theme/theme1.xml":              false,
	}
	for _, f := range zr.File {
		if _, ok := need[f.Name]; ok {
			need[f.Name] = true
		}
	}
	for name, ok := range need {
		if !ok {
			t.Fatalf("缺少 PPTX 部件: %s", name)
		}
	}
	var slideXML string
	for _, f := range zr.File {
		if f.Name == "ppt/slides/slide1.xml" {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("打开 slide1.xml 失败: %v", err)
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatalf("读取 slide1.xml 失败: %v", err)
			}
			slideXML = string(b)
			break
		}
	}
	if !strings.Contains(slideXML, "<a:t>") {
		t.Fatal("PPTX 应包含可复制的透明文字层")
	}
	if !strings.Contains(slideXML, "<a:alpha val=\"0\"/>") {
		t.Fatal("PPTX 文字层应为透明")
	}
}

func TestPPTXPageSelection(t *testing.T) {
	source := "../../testdata/ofdrw/999.ofd"
	if _, err := os.Stat(source); err != nil {
		if os.IsNotExist(err) {
			t.Skipf("测试样本不存在: %s", source)
		}
		t.Fatalf("读取测试样本失败: %v", err)
	}
	var output bytes.Buffer
	if err := PPTX(context.Background(), source, &output, Page(1)); err != nil {
		t.Fatalf("PPTX() error = %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(output.Bytes()), int64(output.Len()))
	if err != nil {
		t.Fatalf("输出不是合法 zip: %v", err)
	}
	slides := 0
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") && !strings.Contains(f.Name, "_rels/") {
			slides++
		}
	}
	if slides != 1 {
		t.Fatalf("只导出第 1 页时期望 1 张幻灯片，实际 %d", slides)
	}
}

func TestPPTXRejectsMissingDocument(t *testing.T) {
	if err := PPTX(context.Background(), []byte("not an ofd"), io.Discard); err == nil {
		t.Fatal("损坏输入应返回错误")
	}
}
