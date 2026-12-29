package report

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"golang.org/x/image/font/gofont/goregular"
)

// ReportTestPNG 为包内和公开接口测试提供相同的内存图片。
func ReportTestPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestReportImageCopiesDataAndNumbersCaptions(t *testing.T) {
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewWithFonts(t.Context(), creator.Document{ID: "images"}, fonts)
	if err != nil {
		t.Fatal(err)
	}
	data := ReportTestPNG(t)
	b.Image(flow.Image{Data: data, Width: 70, Height: 20, Numbered: true, Caption: "样例\x00"})
	b.Image(flow.Image{Data: data, Width: 40, Height: 30, Fit: "stretch", Align: "left"})
	b.Image(flow.Image{Data: data, Width: 40, Numbered: true, CaptionPrefix: "附图", Caption: "复核"})
	clear(data)
	doc, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	var images []creator.Image
	var text strings.Builder
	for _, page := range doc.Pages {
		for _, item := range page.Items {
			switch v := item.(type) {
			case creator.Image:
				images = append(images, v)
			case creator.Text:
				for _, code := range v.TextCodes {
					text.WriteString(code.Value)
				}
			}
		}
	}
	if len(images) != 3 || !bytes.Equal(images[0].Data, ReportTestPNG(t)) || math.Abs(images[0].Width-40) > 0.001 || math.Abs(images[0].X-85) > 0.001 ||
		images[1].Height != 30 || images[1].X != 18 {
		t.Fatal("默认等比居中或显式拉伸、左对齐不正确")
	}
	value := strings.ReplaceAll(text.String(), " ", "")
	if !strings.Contains(value, `图1样例\u0000`) || !strings.Contains(value, "附图2复核") {
		t.Fatalf("编号、前缀或转义异常：%q", value)
	}
}

func TestReportImagePreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	b := calloutTestBuilder(ctx, t)
	cancel()
	b.Image(flow.Image{Data: ReportTestPNG(t)})
	if _, err := b.Build(); !errors.Is(err, context.Canceled) || len(b.Document.Blocks) != 0 {
		t.Fatalf("取消后仍添加了图片或丢失错误：%v", err)
	}
}

func TestReportImageRejectsEmptyDataAndPreservesFirstError(t *testing.T) {
	b := calloutTestBuilder(t.Context(), t)
	b.Image(flow.Image{})
	b.Image(flow.Image{Data: ReportTestPNG(t)})
	if _, err := b.Build(); !errors.Is(err, errEmptyImage) || len(b.Document.Blocks) != 0 {
		t.Fatalf("空图片错误被覆盖：%v", err)
	}
}
