package scanx

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"strconv"
	"testing"

	"golang.org/x/image/math/fixed"
)

func TestTranslucentSpanMatchesScalarIncludingTail(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2056, 3))
	spanner := NewImgSpanner(img)
	want := make([]byte, len(img.Pix))
	for _, width := range []int{15, 16, 17, 18, 19, 2049} {
		for _, alpha := range []byte{0, 1, 127, 254, 255} {
			fg := color.RGBA{R: alpha, G: alpha / 2, B: alpha / 3, A: alpha}
			spanner.SetColor(fg)
			r, g, b, a := fg.RGBA()
			for _, mask := range []uint32{0, 1, 257, 32767, 65534, 65535} {
				for i := range want {
					want[i] = byte(i*71 + i/7)
				}
				copy(img.Pix, want)
				inv := (m - a*mask/m) * pa
				for i := img.Stride + 12; i < img.Stride+12+4*width; i++ {
					c := [4]uint32{r, g, b, a}[i%4]
					want[i] = byte((uint32(want[i])*inv + c*mask) / mp)
				}
				spanner.SpanFgColor(1, 3, 3+width, mask)
				if !bytes.Equal(img.Pix, want) {
					t.Fatalf("宽度 %d、透明度 %d、覆盖率 %d 时像素不同", width, alpha, mask)
				}
			}
		}
	}
}

func TestOpaqueSpanPreservesPixelsOutsideSpan(t *testing.T) {
	for _, width := range []int{1, 15, 16, 17, 63, 64, 65, 1024} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			img := image.NewRGBA(image.Rect(0, 0, width+6, 2))
			for i := range img.Pix {
				img.Pix[i] = byte(i * 37)
			}
			want := bytes.Clone(img.Pix)
			for i := img.Stride + 3*4; i < img.Stride+(3+width)*4; i += 4 {
				copy(want[i:i+4], []byte{31, 72, 123, 255})
			}
			spanner := NewImgSpanner(img)
			spanner.SetColor(color.RGBA{R: 31, G: 72, B: 123, A: 255})
			spanner.SpanFgColor(1, 3, 3+width, 65535)
			if !bytes.Equal(img.Pix, want) {
				t.Fatal("不透明 span 的像素或相邻区域不符合预期")
			}
		})
	}
}

func BenchmarkOpaqueSpan(b *testing.B) {
	for _, width := range []int{8, 64, 1024, 4096} {
		b.Run(fmt.Sprintf("width%d", width), func(b *testing.B) {
			img := image.NewRGBA(image.Rect(0, 0, width, 1))
			spanner := NewImgSpanner(img)
			spanner.SetColor(color.RGBA{R: 31, G: 72, B: 123, A: 255})
			b.SetBytes(int64(width * 4))
			b.ResetTimer()
			for b.Loop() {
				spanner.SpanFgColor(0, 0, width, 65535)
			}
		})
	}
}

// spanRecorder 记录 Scanner 产生的 span，便于与上游 golden 结果比较。
type spanRecorder struct {
	spans []string
}

type discardSpanner struct{}

func (discardSpanner) SetColor(any) {}
func (discardSpanner) GetSpanFunc() SpanFunc {
	return func(int, int, int, uint32) {}
}

// 只测扫描和回放，排除像素混合与字符串格式化的开销。
func BenchmarkScanner(b *testing.B) {
	for _, step := range []int{8, 2048} {
		b.Run(fmt.Sprintf("step%d", step), func(b *testing.B) {
			s := NewScanner(discardSpanner{}, 2048, 256)
			for b.Loop() {
				s.Clear()
				for x := 0; x < 2048; x += step {
					s.Start(fixed.P(x, 0))
					s.Line(fixed.P(x+1, 255))
					s.Line(fixed.P(x+step-1, 255))
					s.Line(fixed.P(x+step-2, 0))
					s.Line(fixed.P(x, 0))
				}
				s.Draw()
			}
		})
	}
}

func (r *spanRecorder) SetColor(any) {}

func (r *spanRecorder) GetSpanFunc() SpanFunc {
	return func(y, x0, x1 int, alpha uint32) {
		r.spans = append(r.spans, fmt.Sprintf("%d:%d-%d:%d", y, x0, x1, alpha))
	}
}

func pt(x, y int) fixed.Point26_6 {
	return fixed.Point26_6{X: fixed.Int26_6(x), Y: fixed.Int26_6(y)}
}

func drawLines(sc *Scanner, lines [][2]fixed.Point26_6) {
	for _, line := range lines {
		sc.Start(line[0])
		sc.Line(line[1])
	}
}

func equalSpans(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type goldenShape struct {
	width, height int
	evenOdd       bool
	lines         [][2]fixed.Point26_6
	spans         []string
}

// goldenShapes 的 span 由上游 scanx v0.0.0-20190309010443-e94503791388 生成。
// 重写 cell 存储与清理逻辑后必须保持逐 span 一致。
var goldenShapes = map[string]goldenShape{ //nolint:gochecknoglobals // 只读的上游 golden 数据。
	"rect": {
		width: 8, height: 6,
		lines: [][2]fixed.Point26_6{
			{pt(32, 32), pt(320, 32)}, {pt(320, 32), pt(320, 256)},
			{pt(320, 256), pt(32, 256)}, {pt(32, 256), pt(32, 32)},
		},
		spans: []string{
			"0:0-1:16388",
			"0:1-5:32776",
			"1:0-1:32776",
			"1:1-5:65535",
			"2:0-1:32776",
			"2:1-5:65535",
			"3:0-1:32776",
			"3:1-5:65535",
		},
	},
	"triangle": {
		width: 10, height: 10,
		lines: [][2]fixed.Point26_6{
			{pt(32, 32), pt(544, 96)}, {pt(544, 96), pt(160, 544)}, {pt(160, 544), pt(32, 32)},
		},
		spans: []string{
			"0:0-1:13315",
			"0:1-2:24582",
			"0:2-3:16388",
			"0:3-4:8194",
			"0:4-5:1024",
			"1:0-1:16388",
			"1:1-4:65535",
			"1:4-5:64527",
			"1:5-6:57358",
			"1:6-7:49164",
			"1:7-8:40970",
			"1:8-9:10242",
			"2:0-1:2048",
			"2:1-2:63503",
			"2:2-7:65535",
			"2:7-8:41066",
			"2:8-9:128",
			"3:1-2:49164",
			"3:2-6:65535",
			"3:6-7:49083",
			"3:7-8:1552",
			"4:1-2:32776",
			"4:2-5:65535",
			"4:5-6:55821",
			"4:6-7:4577",
			"5:1-2:16388",
			"5:2-4:65535",
			"5:4-5:60574",
			"5:5-6:9474",
			"6:1-2:2048",
			"6:2-3:63503",
			"6:3-4:63647",
			"6:4-5:15411",
			"7:2-3:48923",
			"7:3-4:23205",
			"8:2-3:8962",
		},
	},
	"star_evenodd": {
		width: 12, height: 12, evenOdd: true,
		lines: [][2]fixed.Point26_6{
			{pt(32, 384), pt(672, 384)}, {pt(672, 384), pt(96, 32)}, {pt(96, 32), pt(384, 672)},
			{pt(384, 672), pt(608, 32)}, {pt(608, 32), pt(32, 384)},
		},
		spans: []string{
			"0:1-2:7937",
			"0:2-3:2080",
			"0:8-9:2192",
			"0:9-10:8450",
			"1:1-2:5617",
			"1:2-3:54205",
			"1:3-4:18548",
			"1:7-8:18852",
			"1:8-9:56509",
			"1:9-10:9282",
			"2:2-3:39433",
			"2:3-4:65535",
			"2:4-5:44042",
			"2:5-6:14115",
			"2:6-7:44554",
			"2:7-8:65535",
			"2:8-9:52236",
			"3:2-3:10370",
			"3:3-4:64671",
			"3:4-5:35336",
			"3:5-6:6577",
			"3:6-7:36360",
			"3:7-8:64543",
			"3:8-9:29191",
			"4:2-3:15683",
			"4:3-4:30311",
			"4:7-8:12595",
			"4:8-9:21637",
			"5:0-1:5121",
			"5:1-2:40970",
			"5:2-3:65295",
			"5:3-4:48651",
			"5:7-8:16900",
			"5:8-9:65199",
			"5:9-10:40457",
			"5:10-11:5121",
			"6:3-4:64",
			"6:4-5:52588",
			"6:5-7:65535",
			"6:7-8:25606",
			"7:4-5:23045",
			"7:5-6:65535",
			"7:6-7:64015",
			"7:7-8:4481",
			"8:4-5:1152",
			"8:5-6:58190",
			"8:6-7:45579",
			"9:5-6:30215",
			"9:6-7:22533",
			"10:5-6:3840",
			"10:6-7:2816",
		},
	},
	"overlap_nonzero": {
		width: 10, height: 8,
		lines: [][2]fixed.Point26_6{
			{pt(64, 64), pt(448, 64)}, {pt(448, 64), pt(448, 384)},
			{pt(448, 384), pt(64, 384)}, {pt(64, 384), pt(64, 64)},
			{pt(192, 32), pt(320, 32)}, {pt(320, 32), pt(320, 448)},
			{pt(320, 448), pt(192, 448)}, {pt(192, 448), pt(192, 32)},
		},
		spans: []string{
			"0:3-4:32776",
			"0:4-5:32776",
			"1:1-2:65535",
			"1:2-3:65535",
			"1:3-4:65535",
			"1:4-5:65535",
			"1:5-6:65535",
			"1:6-7:65535",
			"2:1-2:65535",
			"2:2-3:65535",
			"2:3-4:65535",
			"2:4-5:65535",
			"2:5-6:65535",
			"2:6-7:65535",
			"3:1-2:65535",
			"3:2-3:65535",
			"3:3-4:65535",
			"3:4-5:65535",
			"3:5-6:65535",
			"3:6-7:65535",
			"4:1-2:65535",
			"4:2-3:65535",
			"4:3-4:65535",
			"4:4-5:65535",
			"4:5-6:65535",
			"4:6-7:65535",
			"5:1-2:65535",
			"5:2-3:65535",
			"5:3-4:65535",
			"5:4-5:65535",
			"5:5-6:65535",
			"5:6-7:65535",
			"6:3-4:65535",
			"6:4-5:65535",
		},
	},
	"fractional": {
		width: 9, height: 9,
		lines: [][2]fixed.Point26_6{
			{pt(37, 53), pt(517, 83)}, {pt(517, 83), pt(211, 531)}, {pt(211, 531), pt(37, 53)},
		},
		spans: []string{
			"0:0-1:4177",
			"0:1-2:8194",
			"0:2-3:4097",
			"0:3-4:336",
			"1:0-1:11778",
			"1:1-3:65535",
			"1:3-4:64863",
			"1:4-5:61455",
			"1:5-6:57358",
			"1:6-7:53261",
			"1:7-8:41258",
			"1:8-9:320",
			"2:1-2:53773",
			"2:2-6:65535",
			"2:6-7:65119",
			"2:7-8:16724",
			"3:1-2:30215",
			"3:2-6:65535",
			"3:6-7:36873",
			"4:1-2:6913",
			"4:2-3:64783",
			"4:3-5:65535",
			"4:5-6:55341",
			"4:6-7:2240",
			"5:2-3:47627",
			"5:3-4:65535",
			"5:4-5:64543",
			"5:5-6:14003",
			"6:2-3:24069",
			"6:3-4:65535",
			"6:4-5:33800",
			"7:2-3:3072",
			"7:3-4:49804",
			"7:4-5:1408",
			"8:3-4:2880",
		},
	},
}

func TestScannerMatchesUpstreamSpans(t *testing.T) {
	for name, shape := range goldenShapes {
		t.Run(name, func(t *testing.T) {
			rec := &spanRecorder{}
			sc := NewScanner(rec, shape.width, shape.height)
			sc.SetWinding(!shape.evenOdd)
			drawLines(sc, shape.lines)
			sc.Draw()
			if !equalSpans(rec.spans, shape.spans) {
				t.Fatalf("span 与上游不一致:\n got %v\nwant %v", rec.spans, shape.spans)
			}
		})
	}
}

func drawTriangle(sc *Scanner) {
	drawLines(sc, [][2]fixed.Point26_6{
		{pt(32, 32), pt(544, 96)}, {pt(544, 96), pt(160, 544)}, {pt(160, 544), pt(32, 32)},
	})
}

// TestScannerReuseAfterClearAndBoundsChange 守住 Clear 只清理使用过的行、
// SetBounds 缩小后重新放大时行索引仍为 -1 的行为。
func TestScannerReuseAfterClearAndBoundsChange(t *testing.T) {
	fresh := func(width, height int) []string {
		rec := &spanRecorder{}
		sc := NewScanner(rec, width, height)
		drawTriangle(sc)
		sc.Draw()
		return rec.spans
	}
	want10 := fresh(10, 10)

	rec := &spanRecorder{}
	sc := NewScanner(rec, 10, 10)
	for round := range 2 {
		drawTriangle(sc)
		sc.Draw()
		if !equalSpans(rec.spans, want10) {
			t.Fatalf("第%d轮复用结果不一致:\n got %v\nwant %v", round, rec.spans, want10)
		}
		rec.spans = rec.spans[:0]
		sc.Clear()
	}

	sc.SetBounds(5, 5)
	drawTriangle(sc)
	sc.Draw()
	if want := fresh(5, 5); !equalSpans(rec.spans, want) {
		t.Fatalf("缩小后结果不一致:\n got %v\nwant %v", rec.spans, want)
	}
	rec.spans = rec.spans[:0]
	sc.Clear()

	sc.SetBounds(10, 10)
	drawTriangle(sc)
	sc.Draw()
	if !equalSpans(rec.spans, want10) {
		t.Fatalf("恢复尺寸后结果不一致:\n got %v\nwant %v", rec.spans, want10)
	}
	rec.spans = rec.spans[:0]
	sc.Clear()

	sc.SetBounds(20, 20)
	drawTriangle(sc)
	sc.Draw()
	if want := fresh(20, 20); !equalSpans(rec.spans, want) {
		t.Fatalf("扩大尺寸后结果不一致:\n got %v\nwant %v", rec.spans, want)
	}
}
