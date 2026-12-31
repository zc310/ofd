//go:build !purego

package media

import (
	"bytes"
	"errors"
	"image"
	"io"
	"math/rand/v2"
	"testing"

	wpng "github.com/woozymasta/png"
	"golang.org/x/sys/cpu"
)

// RGB 每像素三字节，连续 32 个宽度覆盖所有向量尾长和四像素打包余数。
func TestOpaqueRGBMatchesDefaultPNGAcrossRowTails(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	rng := rand.New(rand.NewPCG(11, 37))
	for width := 256; width < 288; width++ {
		img := image.NewRGBA(image.Rect(3, 5, width+12, 105))
		img.Rect.Max.X -= 9
		for i := 0; i < len(img.Pix); i += 4 {
			v := rng.Uint32()
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(v), byte(v>>8), byte(v>>16), 255
		}
		// 让首两行的多个滤波分数同时为零。
		for i := 0; i < 2*img.Stride; i += 4 {
			clear(img.Pix[i : i+3])
		}
		// 保留各行不同的填充字节，检查非零重复行及其后首个不同的行。
		for y := 10; y < 68; y++ {
			copy(img.Pix[y*img.Stride:], img.Pix[9*img.Stride:9*img.Stride+4*width])
		}
		var want, got bytes.Buffer
		if err := (&wpng.Encoder{}).Encode(&want, img); err != nil {
			t.Fatal(err)
		}
		if err := EncodePNG(&got, img); err != nil {
			t.Fatalf("宽度 %d 未完成快速编码，错误 %v", width, err)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Fatalf("宽度 %d 的 PNG 与默认编码结果不同", width)
		}
	}
}

func TestOpaqueRGBMatchesPNGWhenSwitchingCompressionLevels(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	img := image.NewRGBA(image.Rect(0, 0, 513, 128))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = byte(i/37), byte(i/513), byte(i/13), 255
	}
	for _, level := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 1, 0} {
		var want, got bytes.Buffer
		enc := wpng.Encoder{CompressionLevel: wpng.CompressionLevel(level)}
		if err := enc.Encode(&want, img); err != nil {
			t.Fatal(err)
		}
		if err := EncodePNGLevel(&got, img, level); err != nil {
			t.Fatalf("级别 %d 未完成快速编码，错误 %v", level, err)
		}
		if !bytes.Equal(got.Bytes(), want.Bytes()) {
			t.Fatalf("级别 %d 的 PNG 与原编码器输出不同", level)
		}
	}
}

// 直接编码灰度图时，逐行滤波应与 wpng 对同一 image.Gray 的输出逐字节一致。
func TestOpaqueGrayMatchesDefaultPNGAcrossRowTails(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	rng := rand.New(rand.NewPCG(23, 41))
	for width := 256; width < 288; width++ {
		parent := image.NewGray(image.Rect(0, 0, width+16, 108))
		for i := range parent.Pix {
			parent.Pix[i] = byte(rng.Uint32())
		}
		// 保留非零的矩形起点和步长，覆盖子图行首、行尾及填充字节。
		img, ok := parent.SubImage(image.Rect(3, 5, 3+width, 100)).(*image.Gray)
		if !ok {
			t.Fatal("子图类型不是 Gray")
		}
		// 让首两行的多个滤波分数同时为零，验证平分时的优先级。
		for y := 2; y < 4; y++ {
			clear(img.Pix[y*img.Stride : y*img.Stride+width])
		}
		// 保留各行不同的填充字节，检查重复行及其后首个不同的行。
		for y := 10; y < 68; y++ {
			copy(img.Pix[y*img.Stride:], img.Pix[9*img.Stride:9*img.Stride+width])
		}
		for _, level := range []int{0, 1, 6, 9} {
			var want, got bytes.Buffer
			encoder := wpng.Encoder{CompressionLevel: wpng.CompressionLevel(level)}
			if err := encoder.Encode(&want, img); err != nil {
				t.Fatal(err)
			}
			if err := EncodePNGLevel(&got, img, level); err != nil {
				t.Fatalf("宽度 %d 级别 %d 未完成快速编码，错误 %v", width, level, err)
			}
			if !bytes.Equal(got.Bytes(), want.Bytes()) {
				t.Fatalf("宽度 %d 级别 %d 的灰度 PNG 与默认编码结果不同", width, level)
			}
		}
	}
}

type failIDATWriter struct{}

func (failIDATWriter) Write(p []byte) (int, error) {
	if len(p) == 8 && string(p[4:]) == "IDAT" {
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

func TestPNGDefaultRecoversAfterIDATWriteFailure(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 501, 98))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	checkIDATRecovery(t, img, extractGray(img))
	// 直接编码灰度图也应复用相同的压缩器错误恢复流程。
	gray := extractGray(img)
	checkIDATRecovery(t, gray, gray)
	// 超过调色板上限，确保继续验证快速 RGB 编码器的错误恢复。
	for x := range 5 {
		img.Pix[x*4] = byte(254 - x)
	}
	checkIDATRecovery(t, img, img)
}

func checkIDATRecovery(t *testing.T, img image.Image, reference image.Image) {
	t.Helper()
	if err := EncodePNGLevel(failIDATWriter{}, img, 0); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("未返回 IDAT 写入错误，得到 %v", err)
	}
	var got, want bytes.Buffer
	if err := EncodePNGLevel(&got, img, 0); err != nil {
		t.Fatal(err)
	}
	if err := (&wpng.Encoder{}).Encode(&want, reference); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatal("写入失败后重新编码结果不同")
	}
}
