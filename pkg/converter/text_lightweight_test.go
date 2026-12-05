package converter

import (
	"bytes"
	"errors"
	"image/color"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/klauspost/compress/zip"
	"github.com/zc310/ofd/internal/container"
	"github.com/zc310/ofd/internal/models"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/pkg/spec"
	"golang.org/x/image/font/gofont/goregular"
)

func TestTextDoesNotReadFontsOrRasterizeCompositeResources(t *testing.T) {
	files := map[string]string{
		"OFD.xml":             `<OFD Version="1.0" DocType="OFD"><DocBody><DocRoot>Doc/Document.xml</DocRoot></DocBody></OFD>`,
		"Doc/Document.xml":    `<Document><CommonData><MaxUnitID>100</MaxUnitID><PageArea><PhysicalBox>0 0 100 100</PhysicalBox></PageArea><DocumentRes>Res.xml</DocumentRes><TemplatePage ID="10" BaseLoc="Template.xml"/></CommonData><Pages><Page ID="1" BaseLoc="Page.xml"/></Pages></Document>`,
		"Doc/Res.xml":         `<Res><Fonts><Font ID="1" FontName="Go"><FontFile>body.ttf</FontFile></Font></Fonts><MultiMedias><MultiMedia ID="20" Type="Image" Format="PNG"><MediaFile>unused.png</MediaFile></MultiMedia></MultiMedias><CompositeGraphicUnits><CompositeGraphicUnit ID="2" Width="20" Height="10"><Content><TextObject ID="3" Font="1" Size="3" Boundary="0 0 20 10"><TextCode X="0" Y="3">composite</TextCode></TextObject><ImageObject ID="21" ResourceID="20" Boundary="0 0 20 10"/></Content></CompositeGraphicUnit></CompositeGraphicUnits></Res>`,
		"Doc/Page.xml":        `<Page><Template TemplateID="10"/><Content><Layer ID="4"><TextObject ID="5" Font="1" Size="3" Boundary="0 20 30 10"><Clips><Clip><Area><Text Font="1" Size="3" Boundary="0 0 30 10"><TextCode X="0" Y="3">body</TextCode></Text></Area></Clip></Clips><TextCode X="0" Y="3">body</TextCode></TextObject><CompositeObject ID="6" ResourceID="2" Boundary="0 40 20 10"/></Layer></Content></Page>`,
		"Doc/Template.xml":    `<Page><PageRes>TemplateRes.xml</PageRes><Content><Layer ID="7"><TextObject ID="8" Font="1" Size="3" Boundary="0 0 30 10"><TextCode X="0" Y="3">template</TextCode></TextObject></Layer></Content></Page>`,
		"Doc/TemplateRes.xml": `<Res><Fonts><Font ID="1" FontName="TemplateGo"><FontFile>template.ttf</FontFile></Font></Fonts></Res>`,
		"Doc/body.ttf":        string(goregular.TTF), "Doc/template.ttf": string(goregular.TTF),
		"Doc/unused.png": "纯文本不应读取或解码这张图片",
	}
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for name, content := range files {
		writer, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(writer, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"package", "parser", "parsers", "render", "renders"} {
		t.Run(mode, func(t *testing.T) {
			source, err := container.OpenBytes(data.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()
			var resourceReads []string
			pkg, err := container.NewVirtual(source.Entries(), func(name string) (io.ReadCloser, error) {
				if strings.HasSuffix(name, ".ttf") || strings.HasSuffix(name, ".png") {
					resourceReads = append(resourceReads, name)
				}
				return source.Open(name)
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer pkg.Close()
			var input any = textTestPackageSource{pkg: pkg}
			if mode != "package" {
				ofd, err := parser.NewOFD(input)
				if err != nil {
					t.Fatal(err)
				}
				defer ofd.Close()
				doc := ofd.Documents[0]
				switch mode {
				case "parser":
					input = doc
				case "parsers":
					input = []*parser.Document{doc}
				case "render", "renders":
					view := render.NewDocument(color.Transparent, doc, 0)
					defer view.Close()
					if mode == "render" {
						input = view
					} else {
						input = []*render.Document{view}
					}
				}
			}
			var output bytes.Buffer
			if err := Text(t.Context(), input, &output); err != nil {
				t.Fatal(err)
			}
			if got, want := output.String(), "template\nbody\ncomposite\n"; got != want {
				t.Fatalf("正文、模板或复合对象文字丢失：%q，期望 %q", got, want)
			}
			if len(resourceReads) != 0 {
				t.Fatalf("纯文本提取读取了字体或图片文件：%v", resourceReads)
			}
			// 借用的解析页面在输出后仍由调用方持有。
			if doc, ok := input.(*parser.Document); ok {
				if _, err := doc.Pages[0].PhysicalBox(); err != nil {
					t.Fatalf("调用方文档已被关闭：%v", err)
				}
			}
		})
	}
}

func TestTextLightweightKeepsTransformedTextCodesAndDeltaYRows(t *testing.T) {
	object := spec.TextObject{
		Boundary: spec.StBox{X: 10, Y: 10, Width: 30, Height: 20},
		CTM:      &spec.CTM{2, 0, 0, 2, 0, 0},
		Size:     2,
		TextCode: []spec.TextCode{
			{Value: "later", X: 0, Y: 12},
			{Value: "甲乙丙丁", X: 0, Y: 2, DeltaX: spec.StArray[float64]{2, -2, 2}, DeltaY: spec.StArray[float64]{0, 4, 0}},
		},
	}
	page := parser.NewPage(models.PageContent{Content: &spec.Content{
		Layer: []*spec.Layer{{
			Items: []spec.PageItem{{Kind: spec.PageItemText, Text: &object}},
		}},
	}})
	var output bytes.Buffer
	if err := Text(t.Context(), &parser.Document{Pages: []*parser.Page{page}}, &output); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "甲乙\n丙丁\nlater\n"; got != want {
		t.Fatalf("CTM、TextCode 顺序或 DeltaY 分行错误：%q，期望 %q", got, want)
	}
}

func BenchmarkText(b *testing.B) {
	for _, sample := range []struct{ name, path string }{
		{"999", "ofdrw/999.ofd"},
		{"ano", "ofdrw/ano.ofd"},
		{"intro", "ofdrw/intro.ofd"},
		{"dense-text-perf", "ofdrw/dense-text-perf.ofd"},
		{"1000-pages", "ofd-creator/1000-pages.ofd"},
	} {
		b.Run(sample.name, func(b *testing.B) {
			path := "../../testdata/" + sample.path
			input, err := os.ReadFile(path)
			if errors.Is(err, os.ErrNotExist) {
				b.Skipf("缺少样本 %s", path)
			}
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				var output bytes.Buffer
				if err := Text(b.Context(), input, &output); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
