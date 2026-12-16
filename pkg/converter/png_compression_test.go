package converter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"strings"
	"testing"

	wpng "github.com/woozymasta/png"
	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/pkg/creator"
)

func TestPNGPageUsesCompactEncodingOnlyForDefaultLevel(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for _, level := range []int{0, 1, 6, 7, 9} {
		var got, want bytes.Buffer
		conv := newConverter(t.Context(), PNGCompressionLevel(level))
		if err := conv.encodePNGPage(&got, img); err != nil {
			t.Fatal(err)
		}
		if level == 0 {
			if err := media.EncodePNGCompact(&want, img); err != nil {
				t.Fatal(err)
			}
		} else if err := media.EncodePNGLevel(&want, img, level); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Fatalf("PNG 压缩级别 %d 未正确传递", level)
		}
	}
}

func TestPNGIndexedFewColorsThroughSerialAndParallelConversion(t *testing.T) {
	document := creator.Document{
		ID:       "png-few-colors",
		PageSize: creator.PageSize{Width: 90, Height: 90},
		Pages:    []creator.Page{{}, {}},
	}
	input, err := creator.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	for _, parallel := range []bool{false, true} {
		var reference []*image.RGBA
		for _, level := range []int{1, 0} {
			var outputs []*bytes.Buffer
			err := Image(t.Context(), input, PNG(), DPI(25.4), BgColor(color.NRGBA{R: 0, G: 140, B: 207, A: 255}),
				ParallelRendering(parallel), PNGCompressionLevel(level), Writer(func(page int) (io.WriteCloser, error) {
					if page != len(outputs)+1 {
						t.Fatalf("输出页码 %d 不连续", page)
					}
					buf := new(bytes.Buffer)
					outputs = append(outputs, buf)
					return &nopWriteCloser{buf}, nil
				}))
			if err != nil || len(outputs) != 2 {
				t.Fatalf("parallel=%t level=%d：输出 %d 页，错误 %v", parallel, level, len(outputs), err)
			}
			for i, output := range outputs {
				if level == 0 && (output.Len() < 26 || output.Bytes()[25] != 3) {
					t.Fatalf("parallel=%t：第 %d 页应使用索引 PNG", parallel, i+1)
				}
				decoded, err := png.Decode(bytes.NewReader(output.Bytes()))
				if err != nil {
					t.Fatal(err)
				}
				got := image.NewRGBA(decoded.Bounds())
				draw.Draw(got, got.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
				if level == 1 {
					reference = append(reference, got)
				} else if !bytes.Equal(got.Pix, reference[i].Pix) {
					t.Fatalf("parallel=%t：第 %d 页的调色板改变了像素", parallel, i+1)
				}
			}
		}
	}
}

func TestPNGParallelPreservesPageOrderAndBytes(t *testing.T) {
	const count = 9
	input := conversionOutputFixture(t, count)
	var want bytes.Buffer
	if err := Image(t.Context(), input, PNG(), Page(1), PNGCompressionLevel(1),
		Writer(func(int) (io.WriteCloser, error) { return &nopWriteCloser{&want}, nil })); err != nil {
		t.Fatal(err)
	}
	// 样本各页内容相同，跨多轮缓冲复用后仍应逐页匹配单页输出。
	var outputs []*bytes.Buffer
	err := Image(t.Context(), input, PNG(), ParallelRendering(true), PNGCompressionLevel(1), Writer(func(page int) (io.WriteCloser, error) {
		if page != len(outputs)+1 {
			t.Fatalf("第 %d 次回调收到页码 %d", len(outputs)+1, page)
		}
		buf := new(bytes.Buffer)
		outputs = append(outputs, buf)
		return &nopWriteCloser{buf}, nil
	}))
	if err != nil || len(outputs) != count {
		t.Fatalf("输出 %d 页，错误 %v", len(outputs), err)
	}
	for i, buf := range outputs {
		if !bytes.Equal(buf.Bytes(), want.Bytes()) {
			t.Fatalf("第 %d 页与单页编码结果不同", i+1)
		}
	}
}

func TestPNGParallelStopsOpeningWritersAfterCancelOrFailure(t *testing.T) {
	input := conversionOutputFixture(t, 6)
	for _, want := range []error{context.Canceled, io.ErrClosedPipe} {
		ctx, cancel := context.WithCancel(t.Context())
		var calls int
		out := &cancelOutput{cancel: cancel, onClose: true}
		err := Image(ctx, input, PNG(), ParallelRendering(true), Writer(func(int) (io.WriteCloser, error) {
			calls++
			if errors.Is(want, io.ErrClosedPipe) {
				return nil, want
			}
			return out, nil
		}))
		cancel()
		if calls != 1 || !errors.Is(err, want) {
			t.Fatalf("回调 %d 次，错误 %v，期望一次并返回 %v", calls, err, want)
		}
		if errors.Is(want, context.Canceled) && err != ctx.Err() { //nolint:errorlint // 转换链约定原样返回取消错误。
			t.Fatalf("取消错误被包装为 %v", err)
		}
	}
}

// 两条渲染路径与各公开入口都应传递压缩级别，默认按页面内容采用紧凑无损编码，解码像素无损。
func TestPNGCompressionLevelsPreservePixelsAcrossEntryPointsAndBackends(t *testing.T) {
	input := conversionOutputFixture(t, 1)
	documents, ofd, err := parseRenderDocuments(input, newConverter(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	defer closeOFD(ofd)
	defer func() {
		for _, doc := range documents {
			doc.Close()
		}
	}()
	for _, backend := range []string{"", "canvas"} {
		for _, entry := range []string{"Convert", "Encode", "Image", "ImageDocuments"} {
			t.Run(entry+"/"+backend, func(t *testing.T) {
				var baseline *image.NRGBA
				outputs := make(map[int][]byte)
				for level := -1; level <= 9; level++ {
					var output bytes.Buffer
					options := []Option{Page(1), RasterBackend(backend), Writer(func(int) (io.WriteCloser, error) {
						return &nopWriteCloser{&output}, nil
					})}
					if level >= 0 {
						options = append(options, PNGCompressionLevel(level))
					}
					var err error
					switch entry {
					case "Convert":
						err = Convert(t.Context(), "ofd", "png", input, &output, options...)
					case "Encode":
						err = Encode(t.Context(), "png", input, &output, options...)
					case "Image":
						err = Image(t.Context(), input, options...)
					case "ImageDocuments":
						err = Image(t.Context(), documents, options...)
					}
					if err != nil {
						t.Fatalf("级别%d: %v", level, err)
					}
					decoded, err := png.Decode(bytes.NewReader(output.Bytes()))
					if err != nil {
						t.Fatal(err)
					}
					pixels := image.NewNRGBA(decoded.Bounds())
					draw.Draw(pixels, pixels.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
					if baseline == nil {
						baseline = pixels
					} else if pixels.Bounds() != baseline.Bounds() || !bytes.Equal(pixels.Pix, baseline.Pix) {
						t.Fatalf("压缩级别%d 改变了解码后的图像像素", level)
					}
					outputs[level] = bytes.Clone(output.Bytes())
				}
				if !bytes.Equal(outputs[-1], outputs[0]) {
					t.Fatal("省略压缩级别应与设置 0 的输出一致")
				}
				decoded, err := png.Decode(bytes.NewReader(outputs[6]))
				if err != nil {
					t.Fatal(err)
				}
				var expected bytes.Buffer
				if err := (&wpng.Encoder{CompressionLevel: 6}).Encode(&expected, decoded); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(outputs[6], expected.Bytes()) {
					t.Fatal("显式级别 6 应使用 PNG 编码器的 6 级压缩")
				}
				if bytes.Equal(outputs[1], outputs[9]) {
					t.Fatal("级别 1 与 9 的输出完全相同，压缩选项可能未传递到编码器")
				}
			})
		}
	}
}

type pngUnreadInput struct{ t *testing.T }

func (input pngUnreadInput) Read([]byte) (int, error) {
	input.t.Fatal("无效 PNG 压缩级别不应读取输入")
	return 0, io.EOF
}

func TestPNGCompressionRejectsInvalidLevelsBeforeReadingOrWriting(t *testing.T) {
	for _, level := range []int{-2, -1, 10, 100} {
		for _, entry := range []string{"Convert", "Encode", "Image"} {
			t.Run(fmt.Sprintf("%s/%d", entry, level), func(t *testing.T) {
				var output bytes.Buffer
				options := []Option{PNGCompressionLevel(level), Writer(func(int) (io.WriteCloser, error) {
					t.Fatal("无效 PNG 压缩级别不应创建输出")
					return nil, io.ErrClosedPipe
				})}
				var err error
				switch entry {
				case "Convert":
					err = Convert(t.Context(), "ofd", "png", pngUnreadInput{t}, &output, options...)
				case "Encode":
					err = Encode(t.Context(), "png", pngUnreadInput{t}, &output, options...)
				case "Image":
					err = Image(t.Context(), pngUnreadInput{t}, options...)
				}
				if err == nil || !strings.Contains(err.Error(), "PNG 压缩级别") || output.Len() != 0 {
					t.Fatalf("无效级别应在输出前报错：err=%v bytes=%d", err, output.Len())
				}
			})
		}
	}
}
