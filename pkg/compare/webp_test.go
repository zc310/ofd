package compare

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	webpencoder "github.com/kolesa-team/go-webp/v2/encoder"
	"golang.org/x/image/webp"
)

// encodeLosslessWebP 用 kolesa 编码器生成测试用的无损 WebP。
func encodeLosslessWebP(tb testing.TB, src image.Image) []byte {
	tb.Helper()
	options, err := webpencoder.NewLosslessEncoderOptions(webpencoder.PresetDefault, 0)
	if err != nil {
		tb.Fatal(err)
	}
	enc, err := webpencoder.NewEncoder(src, options)
	if err != nil {
		tb.Fatal(err)
	}
	defer enc.Release()
	var output bytes.Buffer
	if err := enc.Encode(&output); err != nil {
		tb.Fatal(err)
	}
	return output.Bytes()
}

func TestWebPComparesLossyAndLosslessTransparencyWithPNG(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	source := image.NewNRGBA(image.Rect(0, 0, 32, 24))
	for y := range 24 {
		for x := range 32 {
			source.SetNRGBA(x, y, color.NRGBA{R: 180, G: 60, B: 30, A: uint8((x / 8) * 85)})
		}
	}
	for _, lossless := range []bool{false, true} {
		name := "lossy"
		if lossless {
			name = "lossless"
		}
		t.Run(name, func(t *testing.T) {
			path := testImageFile(t, "source.WEBP", source)
			if lossless {
				if err := os.WriteFile(path, encodeLosslessWebP(t, source), 0600); err != nil {
					t.Fatal(err)
				}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := webp.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			// 有损编码可能改变颜色，以实际解码像素生成 PNG，比较透明合成与跨编码相同判定。
			png := testImageFile(t, "decoded.png", decoded)
			for _, pair := range [][2]string{{path, png}, {png, path}, {path, path}} {
				report, err := DocumentPair(t.Context(), pair[0], pair[1], nil)
				if err != nil {
					t.Fatal(err)
				}
				if !report.Comparisons[0].Equal || report.Comparisons[0].Pages[0].Visual.BeforePNG == "" ||
					report.CrossFormat != (pair[0] != pair[1]) {
					t.Fatal("WebP 的透明像素或跨编码相同判定不正确")
				}
				webpSide := 0
				if pair[0] == png {
					webpSide = 1
				}
				input := report.Inputs[webpSide]
				if input.Format != "webp" || input.Pages[0].PixelWidth != 32 || input.Pages[0].PixelHeight != 24 ||
					!strings.Contains(report.Environment.Renderers["Image"], "golang.org/x/image/webp") {
					t.Fatal("WebP 报告缺少实际格式、尺寸或解码器信息")
				}
			}
			changed := image.NewNRGBA(decoded.Bounds())
			// 单个黑点，其余透明像素合成后为白色，确保 WebP 差异没有被忽略。
			changed.SetNRGBA(1, 1, color.NRGBA{A: 255})
			report, err := DocumentPair(t.Context(), path, testImageFile(t, "changed.png", changed), nil)
			if err != nil || report.Comparisons[0].Equal || report.Comparisons[0].Pages[0].Visual.ChangedPixels == 0 {
				t.Fatalf("WebP 的画面差异未报告：%v", err)
			}
			var html bytes.Buffer
			if err := WriteReport(&html, report, "html"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(html.String(), "webp") || !strings.Contains(html.String(), "data:image/png;base64,") {
				t.Fatal("WebP HTML 未保留格式或没有转换为 PNG 预览")
			}
		})
	}
}

func TestWebPRespectsPixelBudgetAndRejectsBrokenInput(t *testing.T) {
	path := testImageFile(t, "a.webp", image.NewRGBA(image.Rect(0, 0, 32, 24)))
	if _, err := imagePair(t.Context(), []string{path, path}, Options{MaxPagePixels: 767}); !errors.Is(err, errImageInput) {
		t.Fatalf("WebP 没有在解码前执行像素预算：%v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data[:len(data)/2], 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := DocumentPair(t.Context(), path, path, nil); !errors.Is(err, errImageInput) {
		t.Fatalf("损坏 WebP 没有返回图片错误：%v", err)
	}
	// 单帧动画也不能被当成普通静态画面；生成完整的 VP8X/ANIM/ANMF 容器。
	white := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	white.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	still := encodeLosslessWebP(t, white)
	var body bytes.Buffer
	body.WriteString("WEBP")
	chunk := func(name string, payload []byte) {
		body.WriteString(name)
		var size [4]byte
		binary.LittleEndian.PutUint32(size[:], uint32(len(payload)))
		body.Write(size[:])
		body.Write(payload)
		if len(payload)%2 != 0 {
			body.WriteByte(0)
		}
	}
	chunk("VP8X", []byte{2, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	chunk("ANIM", make([]byte, 6))
	frame := make([]byte, 16+len(still)-12)
	frame[12] = 100 // 一帧显示 100 ms。
	copy(frame[16:], still[12:])
	chunk("ANMF", frame)
	animation := make([]byte, 8+body.Len())
	copy(animation, "RIFF")
	binary.LittleEndian.PutUint32(animation[4:], uint32(body.Len()))
	copy(animation[8:], body.Bytes())
	path = filepath.Join(t.TempDir(), "animated.webp")
	if err := os.WriteFile(path, animation, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := DocumentPair(t.Context(), path, path, nil); !errors.Is(err, errImageInput) {
		t.Fatalf("无法解码的动画 WebP 被当成静态图片：%v", err)
	}
}

func TestWebPComparesWithJPEGAndOFDInBothDirections(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	// 全透明 WebP 与纯白 JPEG、空白 OFD 的白底画面一致。
	picture := testImageFile(t, "page.webp", image.NewRGBA(image.Rect(0, 0, 72, 72)))
	white := image.NewNRGBA(image.Rect(0, 0, 72, 72))
	for y := range 72 {
		for x := range 72 {
			white.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	for _, other := range []string{testImageFile(t, "white.jpg", white), testImageDocumentOFD(t)} {
		for _, pair := range [][2]string{{picture, other}, {other, picture}} {
			report, err := DocumentPair(t.Context(), pair[0], pair[1], &DocumentPairOptions{DPI: 72})
			if err != nil {
				t.Fatal(err)
			}
			if !report.Comparisons[0].Equal || report.Comparisons[0].Pages[0].Visual.BeforePNG == "" {
				t.Fatal("WebP 没有与 JPEG 或 OFD 的白底画面正确比较")
			}
		}
	}
}
