package pdf2ofd

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"os/exec"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/internal/testutil"
	"golang.org/x/image/font/gofont/goregular"
)

// OpenJPEG 2.5.0 的固定码流与独立解码黄金值（16 位样本使用大端序）。
// 输入为 8×8，sample=(60+x*15+y*3+c*35)%256，16 位使用 sample*257+x；
// ImageMagick/OpenJPEG 参数为 -quality 25/40 -define jp2:number-resolutions=1/3。
// 回归测试不依赖运行时编码器或外部工具，保护低码率下的细节与原分量语义。
var lowrateJPXFixtures = []struct {
	name             string
	bits, components int
	encoded, samples string
}{
	{"gray8", 8, 1,
		"AAAADGpQICANCocKAAAAFGZ0eXBqcDIgAAAAAGpwMiAAAAAtanAyaAAAABZpaGRyAAAACAAAAAgAAQcHAAAAAAAPY29scgEAAAAAABEAAACLanAyY/9P/1EAKQAAAAAACAAAAAgAAAAAAAAAAAAAAAgAAAAIAAAAAAAAAAAAAQcBAf9SAAwAAAABAAAEBAAB/1wABEBA/2QAJQABQ3JlYXRlZCBieSBPcGVuSlBFRyB2ZXJzaW9uIDIuNS4w/5AACgAAAAAAGQAB/5POkhD/d1saq2+77P/Z",
		"MFBQgICAgLAwUFCAgICAsFBQUICAgICwUFCAgICAgLBQUICAgICwsFBQgICAgLCwUFCAgICAsLBQUICAgICwsA=="},
	{"gray8wavelet", 8, 1,
		"AAAADGpQICANCocKAAAAFGZ0eXBqcDIgAAAAAGpwMiAAAAAtanAyaAAAABZpaGRyAAAACAAAAAgAAQcHAAAAAAAPY29scgEAAAAAABEAAACaanAyY/9P/1EAKQAAAAAACAAAAAgAAAAAAAAAAAAAAAgAAAAIAAAAAAAAAAAAAQcBAf9SAAwAAAABAAIEBAAB/1wACkBASEhQSEhQ/2QAJQABQ3JlYXRlZCBieSBPcGVuSlBFRyB2ZXJzaW9uIDIuNS4w/5AACgAAAAAAIgAB/5PPjCAHjS7hw+MEAA0CwPgDACIYf//Z",
		"PEpZaHeGlaRATlxreomYp0RSYG59jJuqSFVjcYCPnq1MWWd1g5KhsExZZ3WDkqGwTFlndYOSobBMWWd1g5KhsA=="},
	{"rgb8wavelet", 8, 3,
		"AAAADGpQICANCocKAAAAFGZ0eXBqcDIgAAAAAGpwMiAAAAAtanAyaAAAABZpaGRyAAAACAAAAAgAAwcHAAAAAAAPY29scgEAAAAAABAAAACmanAyY/9P/1EALwAAAAAACAAAAAgAAAAAAAAAAAAAAAgAAAAIAAAAAAAAAAAAAwcBAQcBAQcBAf9SAAwAAAABAQIEBAAB/1wACkBASEhQSEhQ/2QAJQABQ3JlYXRlZCBieSBPcGVuSlBFRyB2ZXJzaW9uIDIuNS4w/5AACgAAAAAAKAAB/5PHBgV5OMfGDAHYIMfAGAiQNICAgICSICTOgP/Z",
		"NVl7SW2PXYGjcZW3hanLhanLhanLhanLOV1/TXGTYYWndZm7ia3Pia3Pia3Pia3PPWGDUXWXZYmreZ2/jbHTjbHTjbHTjbHTQWWHVXmbaY2vfaHDkbXXkbXXkbXXkbXXRWmLWX2fbZGzgaXHlbnblbnblbnblbnbRWmLWX2fbZGzgaXHlbnblrrWmLzSjLD2RWmLWX2fbZGzgaXHlbnbmLzSm7/Jg6f/RWmLWX2fbZGzgaXHlbnbjLD2g6f/y+85"},
	{"gray16wavelet", 16, 1,
		"AAAADGpQICANCocKAAAAFGZ0eXBqcDIgAAAAAGpwMiAAAAAtanAyaAAAABZpaGRyAAAACAAAAAgAAQ8HAAAAAAAPY29scgEAAAAAABEAAACJanAyY/9P/1EAKQAAAAAACAAAAAgAAAAAAAAAAAAAAAgAAAAIAAAAAAAAAAAAAQ8BAf9SAAwAAAABAAIEBAAB/1wACkCAiIiQiIiQ/2QAJQABQ3JlYXRlZCBieSBPcGVuSlBFRyB2ZXJzaW9uIDIuNS4w/5AACgAAAAAAEQAB/5OAgID/2Q==",
		"gACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgACAAIAAgAA="},
	{"rgb16wavelet", 16, 3,
		"AAAADGpQICANCocKAAAAFGZ0eXBqcDIgAAAAAGpwMiAAAAAtanAyaAAAABZpaGRyAAAACAAAAAgAAw8HAAAAAAAPY29scgEAAAAAABAAAADFanAyY/9P/1EALwAAAAAACAAAAAgAAAAAAAAAAAAAAAgAAAAIAAAAAAAAAAAAAw8BAQ8BAQ8BAf9SAAwAAAABAQIEBAAB/1wACkCAiIiQiIiQ/2QAJQABQ3JlYXRlZCBieSBPcGVuSlBFRyB2ZXJzaW9uIDIuNS4w/5AACgAAAAAARwAB/5PHxhAFeTjWx8YMAdggx8AYCJA0w+YGAA0DRoCAwI0PsAwiCRkkzgXHxg4+MHPsAyTNrSTNrSTOBYD/2Q==",
		"OoBegICASnBucJBwWmB+YKBgalCOULBQekCeQMBAiUCtQM9AmEC8QN5ApEDIQOpAPoBigISATjByMJQwXeCB4KPgbZCRkLOQfUChQMNAjECwQNJAm0C/QOFAp0DLQO1AQoBmgIiAUfB18JfwYWCFYKdgcNCU0LbQgECkQMZAj0CzQNVAnkDCQORAqkDOQPBARoBqgIyAVbB5sJuwZOCI4KrgdBCYELoQg0CnQMlAkkC2QNhAoUDFQOdArUDRQPNASoBugJCAWXB9cJ9waGCMYK5gd1CbUL1QhkCqQMxAlUC5QNtApEDIQOpAsEDUQPZASoBugJCAWXB9cJ9waGCMYK5gd1CbUL1QhkCqQMxAk+C34N5YoYDFgPBwsADUAP0wSoBugJCAWXB9cJ9waGCMYK5gd1CbUL1QhkCqQMxAkoC2gOFwnsDCwPagr8DTwP//SoBugJCAWXB9cJ9waGCMYK5gd1CbUL1QhkCqQMxAmwC/AOgwr8DTwP//wMDkwA+g"},
}

func lowrateJPXBytes(t *testing.T, encoded string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPDFJPXLowRateMatchesIndependentOpenJPEGEverySample(t *testing.T) {
	for _, fixture := range lowrateJPXFixtures {
		for _, raw := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s_raw%v", fixture.name, raw), func(t *testing.T) {
				data := lowrateJPXBytes(t, fixture.encoded)
				golden := lowrateJPXBytes(t, fixture.samples)
				if raw {
					data = data[bytes.Index(data, []byte("jp2c"))+4:]
				}
				family := "DeviceGray"
				if fixture.components == 3 {
					family = "DeviceRGB"
				}
				stream := jpxMatteStream(family, data)
				options, _ := (Options{Strict: true}).Normalize()
				p := pdfInterpreter{control: &conversionControl{ctx: t.Context(), options: options}}
				img := jpxDecodedImage(t, &p, stream)
				if len(golden) != 64*fixture.components*fixture.bits/8 {
					t.Fatal("invalid golden samples")
				}
				for i := 0; i < 64; i++ {
					pixel := color.NRGBA64Model.Convert(img.At(i%8, i/8)).(color.NRGBA64)
					want := [3]uint16{}
					for c := 0; c < 3; c++ {
						component := c
						if fixture.components == 1 {
							component = 0
						}
						idx := i*fixture.components + component
						want[c] = uint16(golden[idx]) * 257
						if fixture.bits == 16 {
							want[c] = binary.BigEndian.Uint16(golden[idx*2:])
						}
					}
					if pixel != (color.NRGBA64{R: want[0], G: want[1], B: want[2], A: 65535}) {
						t.Fatalf("pixel %d=%#v want %x", i, pixel, want)
					}
				}
			})
		}
	}
}

func TestPDFJPXLowRateColorKeyMatchesReconstructedSamples(t *testing.T) {
	fixture := lowrateJPXFixtures[0]
	golden := lowrateJPXBytes(t, fixture.samples)
	stream := jpxMatteStream("DeviceGray", lowrateJPXBytes(t, fixture.encoded))
	stream.Dict["Mask"] = types.Array{types.Integer(80), types.Integer(80)}
	img := jpxDecodedImage(t, &pdfInterpreter{}, stream)
	for i, v := range golden {
		want := color.NRGBA{R: v, G: v, B: v, A: 255}
		if v == 80 {
			want.A = 0
		}
		if got := color.NRGBAModel.Convert(img.At(i%8, i/8)).(color.NRGBA); got != want {
			t.Fatalf("color key pixel %d=%v want %v", i, got, want)
		}
	}
}

func TestPDFJPXLowRateSoftMaskAndMatteUseReconstructedAlpha(t *testing.T) {
	fixture := lowrateJPXFixtures[0]
	golden := lowrateJPXBytes(t, fixture.samples)
	for _, matte := range []bool{false, true} {
		mask := jpxMatteStream("DeviceGray", lowrateJPXBytes(t, fixture.encoded))
		base := jpegMatteStream("DeviceRGB", bytes.Repeat([]byte{255, 0, 0}, 64), false)
		if matte {
			mask.Dict["Matte"] = types.Array{types.Integer(1), types.Integer(1), types.Integer(1)}
			for i, a := range golden {
				base.Content[3*i+1], base.Content[3*i+2] = 255-a, 255-a
			}
		}
		base.Dict["SMask"] = mask
		options, _ := (Options{Strict: true}).Normalize()
		p := pdfInterpreter{control: &conversionControl{ctx: t.Context(), options: options}}
		img := jpxDecodedImage(t, &p, base)
		for i, a := range golden {
			want := color.NRGBA{R: 255, A: a}
			if got := color.NRGBAModel.Convert(img.At(i%8, i/8)).(color.NRGBA); got != want {
				t.Fatalf("matte=%v pixel %d=%v want %v", matte, i, got, want)
			}
		}
	}
}

func TestPDFJPXLowRateSurvivesOFDRasterPDFExportAndTextExtraction(t *testing.T) {
	fixture := lowrateJPXFixtures[0]
	data := lowrateJPXBytes(t, fixture.encoded)
	golden := lowrateJPXBytes(t, fixture.samples)
	content := "q 160 0 0 80 20 60 cm /Im0 Do Q BT /F1 12 Tf 20 160 Td (JPX sample) Tj ET"
	input := assemblePDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /XObject << /Im0 5 0 R >> /Font << /F1 6 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		fmt.Sprintf("<< /Type /XObject /Subtype /Image /Width 8 /Height 8 /ColorSpace /DeviceGray /Filter /JPXDecode /Length %d >>\nstream\n%s\nendstream", len(data), data),
		"<< /Type /Font /Subtype /TrueType /BaseFont /GoRegular /Encoding /WinAnsiEncoding /FirstChar 0 /LastChar 255 /Widths [" + strings.Repeat("1000 ", 256) + "] /FontDescriptor 7 0 R >>",
		"<< /Type /FontDescriptor /FontName /GoRegular /Flags 32 /Ascent 1000 /Descent -200 /FontBBox [0 -200 1100 1000] /CapHeight 800 /ItalicAngle 0 /StemV 80 /FontFile2 8 0 R >>",
		fmt.Sprintf("<< /Length %d /Length1 %d >>\nstream\n%s\nendstream", len(goregular.TTF), len(goregular.TTF), goregular.TTF),
	})
	doc, page, _ := textFidelityConvert(t, input)
	assertSamples := func(t *testing.T, raster image.Image, flatOnly bool) {
		t.Helper()
		for i, want := range golden {
			// PDF 阅读器可能插值图片；只在相邻四个样本一致的区域核对 PDF 光栅，
			// 原始 PNG、颜色键和掩码的逐像素精度由前面的回归独立保证。
			if flatOnly && (i%8 == 7 || i/8 == 7 || golden[i+1] != want || golden[i+8] != want || golden[i+9] != want) {
				continue
			}
			// 144 DPI 下图像每列 40 px、每行 20 px；采样各原像素中心，避开插值边缘。
			x, y := 60+i%8*40, 130+i/8*20
			got, _ := color.NRGBAModel.Convert(raster.At(x, y)).(color.NRGBA)
			for _, value := range []byte{got.R, got.G, got.B} {
				if difference := int(value) - int(want); difference < -1 || difference > 1 {
					t.Fatalf("像素 %d=%v，需要灰度 %d", i, got, want)
				}
			}
		}
	}
	assertSamples(t, textFidelityRaster(t, doc, page), false)
	roundtrip := textFidelityPDFOutput(t, doc, page)
	t.Run("PDF光栅", func(t *testing.T) {
		tool, err := exec.LookPath("pdftoppm")
		if err != nil {
			t.Skip("缺少 pdftoppm，跳过 PDF 光栅验证")
		}
		rasters, err := testutil.RasterizePDFPages(t.Context(), tool, roundtrip, 144)
		if err != nil {
			t.Fatal(err)
		}
		if len(rasters) != 1 {
			t.Fatalf("导出 PDF 页数=%d，需要 1", len(rasters))
		}
		assertSamples(t, rasters[0], true)
	})
	t.Run("文字提取", func(t *testing.T) {
		if text := strings.Join(strings.Fields(textFidelityExtractPDF(t, roundtrip)), ""); text != "JPXsample" {
			t.Fatalf("导出 PDF 文字=%q", text)
		}
	})
}
