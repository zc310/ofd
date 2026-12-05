package converter

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
)

func TestHTMLPageStreamsBase64AndFlushesTrailingBytes(t *testing.T) {
	for _, data := range []string{"", "a", "ab", "abc", "abcd", "abcdefg"} {
		var output bytes.Buffer
		err := writeHTMLPage(&output, 2, 10, 20, "png", "", func(encoded io.Writer) error {
			for _, value := range []byte(data) {
				if _, err := encoded.Write([]byte{value}); err != nil {
					return err
				}
			}
			if len(data) >= 3 && !strings.Contains(output.String(), base64.StdEncoding.EncodeToString([]byte(data[:3]))) {
				t.Fatal("编码回调结束前没有写出 base64 数据")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		want := `src="data:image/png;base64,` + base64.StdEncoding.EncodeToString([]byte(data)) + `" alt="第2页">`
		if !strings.Contains(output.String(), want) || !strings.HasSuffix(output.String(), "</section>\n") {
			t.Fatalf("数据 %q 的 base64 尾部或页面标签不完整: %q", data, output.String())
		}
	}
}

type failingBase64Tail struct {
	bytes.Buffer

	err error
}

func (w *failingBase64Tail) Write(data []byte) (int, error) {
	if string(data) == "eA==" {
		return 0, w.err
	}
	return w.Buffer.Write(data)
}

func TestHTMLPagePropagatesBase64CloseFailure(t *testing.T) {
	failure := errors.New("base64 尾部写入失败")
	output := &failingBase64Tail{err: failure}
	err := writeHTMLPage(output, 1, 10, 10, "png", "", func(encoded io.Writer) error {
		_, err := encoded.Write([]byte("x"))
		return err
	})
	if !errors.Is(err, failure) || strings.Contains(output.String(), "</section>") {
		t.Fatalf("base64 关闭错误未传播或继续写出标签: %v %q", err, output.String())
	}
}

func TestOpaqueImageReusesOpaqueSourceAndCompositesTransparency(t *testing.T) {
	bounds := image.Rect(2, 3, 5, 7)
	opaque := image.NewRGBA(bounds)
	draw.Draw(opaque, bounds, image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	if got := opaqueImage(opaque, color.White); got != opaque {
		t.Fatal("完全不透明的源图不应复制整页像素")
	}
	source := image.NewNRGBA(bounds)
	source.SetNRGBA(2, 3, color.NRGBA{R: 255, A: 128})
	result := opaqueImage(source, color.White)
	if result == source || result.Bounds() != bounds {
		t.Fatal("透明图像合成结果或边界错误")
	}
	if got, ok := color.NRGBAModel.Convert(result.At(2, 3)).(color.NRGBA); !ok || got != (color.NRGBA{R: 255, G: 127, B: 127, A: 255}) {
		t.Fatalf("半透明像素未正确叠加白底: %v", got)
	}
	if got, ok := color.NRGBAModel.Convert(source.At(2, 3)).(color.NRGBA); !ok || got.A != 128 {
		t.Fatal("合成修改了源图")
	}
}

func TestHTMLRasterBufferReusePreservesPageSizesAndClearsPixels(t *testing.T) {
	var picture bytes.Buffer
	red := image.NewRGBA(image.Rect(0, 0, 2, 2))
	draw.Draw(red, red.Bounds(), image.NewUniform(color.RGBA{R: 255, A: 255}), image.Point{}, draw.Src)
	if err := png.Encode(&picture, red); err != nil {
		t.Fatal(err)
	}
	doc := creator.Document{ID: "html-buffer-reuse", PageSize: creator.PageSize{Width: 20, Height: 20}}
	for i, size := range [][2]float64{{20, 20}, {10, 10}, {30, 15}} {
		page := creator.Page{Area: &creator.PageArea{PhysicalBox: &creator.Box{Width: size[0], Height: size[1]}}}
		if i != 1 {
			page.Items = []creator.Item{creator.Image{Width: size[0], Height: size[1], Data: picture.Bytes(), Format: "PNG"}}
		}
		doc.Pages = append(doc.Pages, page)
	}
	input, err := creator.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := HTML(t.Context(), input, &output, DPI(25.4), WithHTMLTextLayer(false)); err != nil {
		t.Fatal(err)
	}
	pages := strings.Split(output.String(), "data:image/png;base64,")[1:]
	if len(pages) != 3 {
		t.Fatalf("HTML 图片页数=%d", len(pages))
	}
	for i, size := range [][2]int{{20, 20}, {10, 10}, {30, 15}} {
		data, err := base64.StdEncoding.DecodeString(strings.SplitN(pages[i], `"`, 2)[0])
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != size[0] || img.Bounds().Dy() != size[1] {
			t.Fatalf("第%d页图片尺寸错误: %v", i+1, img.Bounds())
		}
		want := color.NRGBA{R: 255, A: 255}
		if i == 1 {
			want = color.NRGBA{}
		}
		if got, ok := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA); !ok || got != want {
			t.Fatalf("第%d页像素=%v，期望 %v", i+1, got, want)
		}
	}
}
