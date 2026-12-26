//go:build !purego

package media

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/adler32"
	"image"
	"image/draw"
	"image/png"
	"io"
	"sync"
	"testing"

	"golang.org/x/sys/cpu"
)

func TestPNGAdlerAVX2MatchesStreamAtBlockBoundaries(t *testing.T) {
	if !cpu.X86.HasAVX2 {
		t.Skip("需要 AVX2")
	}
	for _, row := range [][]byte{bytes.Repeat([]byte{255}, 49153), make([]byte, 49153)} {
		if row[0] == 0 {
			for i := range row {
				row[i] = byte(i*71 + i/13)
			}
		}
		want := adler32.New()
		sum := uint32(1)
		for _, n := range []int{0, 1, 31, 32, 33, 5535, 5536, 5537, 49153} {
			_, _ = want.Write(row[:n])
			sum = appendAdlerAVX2(sum, row[:n])
			if sum != want.Sum32() {
				t.Fatalf("行长 %d，校验和 %x，期望 %x", n, sum, want.Sum32())
			}
		}
	}
}

func TestPNGRepeatedAdlerMatchesStreamAcrossModulus(t *testing.T) {
	prefix := []byte{4, 17, 255, 31}
	for _, tc := range []struct{ size, count int }{
		{257, 0}, {257, 1}, {257, 63}, {257, 65521}, {257, 65522}, {49153, 129},
	} {
		row := make([]byte, tc.size)
		row[0] = 2
		want := adler32.New()
		_, _ = want.Write(prefix)
		before := want.Sum32()
		for range tc.count {
			_, _ = want.Write(row)
		}
		if got := repeatedAdler(before, len(row), tc.count); got != want.Sum32() {
			t.Fatalf("行长 %d、重复 %d 次，校验和 %x，期望 %x", tc.size, tc.count, got, want.Sum32())
		}
	}
}

func repeatedPNGFixture(width, count int, gray bool) *image.RGBA {
	height := 80 + 2*count
	parent := image.NewRGBA(image.Rect(0, 0, width+11, height+12))
	img := &image.RGBA{
		Pix:    parent.Pix[parent.PixOffset(3, 5):],
		Stride: parent.Stride,
		Rect:   image.Rect(3, 5, width+3, height+5),
	}
	for y := range height {
		seed := y
		switch {
		case y <= count:
			seed = 0
		case y >= count+2 && y <= 2*count+2:
			seed = count + 2
		}
		row := img.Pix[y*img.Stride:][:width*4]
		for x := range width {
			v := byte(x*13 + seed*17)
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = v, v, v, 255
			if !gray {
				row[x*4+1] = byte(x*7 + seed*3)
				row[x*4+2] = byte(x*19 + seed*11)
			}
		}
	}
	return img
}

func checkRepeatedPNGImage(encoded []byte, source *image.RGBA) error {
	decoded, err := png.Decode(bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	bounds := image.Rect(0, 0, source.Rect.Dx(), source.Rect.Dy())
	if decoded.Bounds() != bounds {
		return fmt.Errorf("解码尺寸为 %v，期望 %v", decoded.Bounds(), bounds)
	}
	got, want := image.NewRGBA(bounds), image.NewRGBA(bounds)
	draw.Draw(got, bounds, decoded, decoded.Bounds().Min, draw.Src)
	draw.Draw(want, bounds, source, source.Bounds().Min, draw.Src)
	if !bytes.Equal(got.Pix, want.Pix) {
		return errors.New("解码像素与原图不同")
	}
	return nil
}

func TestPNGCompactRepeatedRowsPreservePixelsAcrossBlockBoundaries(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	for _, gray := range []bool{false, true} {
		for _, count := range []int{0, 1, 31, 32, 33, 63, 64, 65, 127, 128, 129} {
			t.Run(fmt.Sprintf("gray=%t/repeats=%d", gray, count), func(t *testing.T) {
				img := repeatedPNGFixture(257+count%7, count, gray)
				var output bytes.Buffer
				// 直接验证块边界，避免短重复段因采样回退到普通编码。
				if err := encodeRepeatedPNG(&output, img, gray); err != nil {
					t.Fatal(err)
				}
				if err := checkRepeatedPNGImage(output.Bytes(), img); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestPNGCompactRepeatedRowsAtEndPreservePixels(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	for _, gray := range []bool{false, true} {
		img := repeatedPNGFixture(259, 64, gray)
		width, height := img.Rect.Dx(), img.Rect.Dy()
		base := img.Pix[(height-130)*img.Stride:][:width*4]
		for y := height - 129; y < height; y++ {
			copy(img.Pix[y*img.Stride:][:width*4], base)
		}
		var output bytes.Buffer
		if err := encodeRepeatedPNG(&output, img, gray); err != nil {
			t.Fatal(err)
		}
		if err := checkRepeatedPNGImage(output.Bytes(), img); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPNGCompactRecoversAfterIDATWriteFailure(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	img := repeatedPNGFixture(257, 129, false)
	if err := encodeRepeatedPNG(failIDATWriter{}, img, false); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("未返回 IDAT 写入错误，得到 %v", err)
	}
	var output bytes.Buffer
	if err := encodeRepeatedPNG(&output, img, false); err != nil {
		t.Fatal(err)
	}
	if err := checkRepeatedPNGImage(output.Bytes(), img); err != nil {
		t.Fatal(err)
	}
}

func TestPNGCompactConcurrentEncodingsPreservePixels(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Go(func() {
			img := repeatedPNGFixture(256+i, 64+i*9, i%2 == 0)
			var output bytes.Buffer
			if err := encodeRepeatedPNG(&output, img, i%2 == 0); err != nil {
				errs <- err
				return
			}
			if err := checkRepeatedPNGImage(output.Bytes(), img); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// inflatePNGScanlines 拼接 IDAT 数据并解压，返回值包含每行开头的滤波字节。
func inflatePNGScanlines(t *testing.T, encoded []byte) []byte {
	t.Helper()
	var compressed []byte
	for offset := 8; offset+12 <= len(encoded); {
		length := int(binary.BigEndian.Uint32(encoded[offset:]))
		end := offset + 12 + length
		if end > len(encoded) {
			t.Fatalf("PNG 块长度 %d 超出数据范围", length)
		}
		if string(encoded[offset+4:offset+8]) == "IDAT" {
			compressed = append(compressed, encoded[offset+8:offset+8+length]...)
		}
		offset = end
	}
	reader, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	raw, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPNGCompactUsesUpOnlyForIdenticalRows(t *testing.T) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		t.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	img := repeatedPNGFixture(257, 129, false)
	var output bytes.Buffer
	if err := encodeRepeatedPNG(&output, img, false); err != nil {
		t.Fatal(err)
	}
	data := output.Bytes()
	rowBytes := 1 + img.Rect.Dx()*3
	raw := inflatePNGScanlines(t, data)
	if len(raw) != rowBytes*img.Rect.Dy() {
		t.Fatalf("扫描线长度为 %d，期望 %d", len(raw), rowBytes*img.Rect.Dy())
	}
	for y := range img.Rect.Dy() {
		want := byte(0)
		width := img.Rect.Dx() * 4
		if y > 0 && bytes.Equal(img.Pix[y*img.Stride:][:width], img.Pix[(y-1)*img.Stride:][:width]) {
			want = 2
		}
		if filter := raw[y*rowBytes]; filter != want {
			t.Fatalf("第 %d 行滤波为 %d，期望 %d", y, filter, want)
		}
	}
	if err := checkRepeatedPNGImage(data, img); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkPNGRepeatedRows(b *testing.B) {
	if !cpu.X86.HasAVX2 || !cpu.X86.HasSSSE3 {
		b.Skip("当前 CPU 不支持 AVX2 和 SSSE3")
	}
	img := repeatedPNGFixture(1240, 837, false) // 1240×1754，接近 A4 150 DPI。
	var out bytes.Buffer
	b.ReportAllocs()
	for b.Loop() {
		out.Reset()
		if err := encodeRepeatedPNG(&out, img, false); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(out.Len()), "bytes/png")
}
