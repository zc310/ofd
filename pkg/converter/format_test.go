package converter

import (
	"bytes"
	"encoding/binary"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hhrutter/tiff"
)

const formatFixture = "../../testdata/ofd-creator/helloworld.ofd"

func TestConvertAutoDetectsOFDPaths(t *testing.T) {
	data, err := os.ReadFile(formatFixture)
	if err != nil {
		t.Fatal(err)
	}
	var expected bytes.Buffer
	if err := Convert(ctxTODO, "ofd", "text", formatFixture, &expected); err != nil {
		t.Fatal(err)
	}
	if expected.Len() == 0 {
		t.Fatal("样例文档的文本输出为空")
	}
	dir := t.TempDir()
	for _, name := range []string{"input.ofd", "input.OFD", "report.v1.OfD"} {
		t.Run(name, func(t *testing.T) {
			input := filepath.Join(dir, name)
			if err := os.WriteFile(input, data, 0o600); err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			if err := Convert(ctxTODO, "", "text", input, &output); err != nil {
				t.Fatalf("自动识别 OFD 文件失败: %v", err)
			}
			if !bytes.Equal(output.Bytes(), expected.Bytes()) {
				t.Fatalf("自动识别后的文本 = %q，期望 %q", output.String(), expected.String())
			}
		})
	}
}

func TestFormatRegistryCoversAllEncoders(t *testing.T) {
	kinds := map[string]Kind{
		"pdf":      KindDocument,
		"ps":       KindDocument,
		"tex":      KindDocument,
		"html":     KindDocument,
		"text":     KindDocument,
		"markdown": KindDocument,
		"png":      KindImage,
		"jpeg":     KindImage,
		"webp":     KindImage,
		"tiff":     KindImage,
		"svg":      KindImage,
	}
	registered := map[string]*Format{}
	for _, format := range Formats() {
		registered[format.Name] = format
		if format.MIME == "" {
			t.Errorf("格式 %s 缺少 MIME", format.Name)
		}
		if len(format.Extensions) == 0 {
			t.Errorf("格式 %s 缺少扩展名", format.Name)
		}
	}
	for name, kind := range kinds {
		format, ok := registered[name]
		if !ok {
			t.Errorf("格式 %s 未注册", name)
			continue
		}
		if format.Kind != kind {
			t.Errorf("格式 %s Kind = %d, want %d", name, format.Kind, kind)
		}
	}
}

func TestEPSFormatIsNotRegistered(t *testing.T) {
	for _, name := range []string{"eps"} {
		if _, ok := FormatByName(name); ok {
			t.Fatalf("已移除的格式%s仍然注册", name)
		}
		var output bytes.Buffer
		if err := Convert(t.Context(), "ofd", name, []byte("not an OFD"), &output); err == nil || output.Len() != 0 {
			t.Fatalf("已移除的格式%s未拒绝或产生输出：%v", name, err)
		}
	}
}

func TestFormatRegistryResolvesAliasesAndExtensions(t *testing.T) {
	for _, name := range []string{"txt", "text"} {
		format, ok := FormatByName(name)
		if !ok || format.Name != "text" {
			t.Fatalf("FormatByName(%q) = %v, %v; want text", name, format, ok)
		}
	}
	for _, name := range []string{"md", "markdown"} {
		format, ok := FormatByName(name)
		if !ok || format.Name != "markdown" {
			t.Fatalf("FormatByName(%q) = %v, %v; want markdown", name, format, ok)
		}
	}
	for _, name := range []string{"jpg", "jpeg"} {
		format, ok := FormatByName(name)
		if !ok || format.Name != "jpeg" {
			t.Fatalf("FormatByName(%q) = %v, %v; want jpeg", name, format, ok)
		}
	}
	for ext, want := range map[string]string{
		".png":      "png",
		".ps":       "ps",
		".tex":      "tex",
		"PNG":       "png",
		".jpg":      "jpeg",
		".jpeg":     "jpeg",
		".webp":     "webp",
		".tif":      "tiff",
		".tiff":     "tiff",
		".md":       "markdown",
		".markdown": "markdown",
		".txt":      "text",
		".html":     "html",
		".htm":      "html",
	} {
		format, ok := FormatByExtension(ext)
		if !ok || format.Name != want {
			t.Fatalf("FormatByExtension(%q) = %v, %v; want %s", ext, format, ok, want)
		}
	}
	if !IsImageFormat("png") || !IsImageFormat("jpg") || !IsImageFormat("webp") || IsImageFormat("pdf") {
		t.Fatal("IsImageFormat 未按 Kind 区分图像与文档格式")
	}
}

func TestEncodeDispatchesByFormatName(t *testing.T) {
	cases := []struct {
		format string
		prefix []byte
	}{
		{"png", []byte{0x89, 'P', 'N', 'G'}},
		{"jpg", []byte{0xFF, 0xD8}},
		{"jpeg", []byte{0xFF, 0xD8}},
		{"webp", []byte("RIFF")},
		{"tiff", []byte{'I', 'I', 42, 0}},
	}
	for _, tc := range cases {
		var output bytes.Buffer
		if err := Encode(ctxTODO, tc.format, formatFixture, &output, Page(1), DPI(72)); err != nil {
			t.Fatalf("Encode(ctxTODO, %q) 失败: %v", tc.format, err)
		}
		if !bytes.HasPrefix(output.Bytes(), tc.prefix) {
			t.Fatalf("Encode(ctxTODO, %q) 输出前缀 %v, want %v", tc.format, output.Bytes()[:min(4, output.Len())], tc.prefix)
		}
	}

	var text bytes.Buffer
	if err := Encode(ctxTODO, "txt", formatFixture, &text, Page(1)); err != nil {
		t.Fatalf("Encode(ctxTODO, txt) 失败: %v", err)
	}
	if text.Len() == 0 {
		t.Fatal("Encode(ctxTODO, txt) 没有输出文本")
	}

	var combined bytes.Buffer
	if err := Encode(ctxTODO, "md", formatFixture, &combined, Page(1)); err != nil {
		t.Fatalf("Encode(ctxTODO, md) 失败: %v", err)
	}
	if !bytes.HasPrefix(combined.Bytes(), []byte("# Hello World")) {
		t.Fatalf("Encode(ctxTODO, md) 输出 = %q", combined.String())
	}
}

func TestEncodeTIFFWritesMultipageDocument(t *testing.T) {
	var output bytes.Buffer
	if err := Encode(ctxTODO, "tiff", "../../testdata/ofd-creator/multi_demo.ofd", &output, DPI(72)); err != nil {
		t.Fatal(err)
	}
	config, err := tiff.DecodeConfig(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatalf("TIFF config: %v", err)
	}
	if config.Width == 0 || config.Height == 0 {
		t.Fatalf("TIFF dimensions = %dx%d", config.Width, config.Height)
	}
	if _, _, err := image.Decode(bytes.NewReader(output.Bytes())); err != nil {
		t.Fatalf("decode first TIFF page: %v", err)
	}

	data := output.Bytes()
	var order binary.ByteOrder = binary.LittleEndian
	if data[0] == 'M' {
		order = binary.BigEndian
	}
	ifdOffset := int(order.Uint32(data[4:8]))
	entryCount := int(order.Uint16(data[ifdOffset : ifdOffset+2]))
	nextOffset := ifdOffset + 2 + entryCount*12
	if nextOffset+4 > len(data) || order.Uint32(data[nextOffset:nextOffset+4]) == 0 {
		t.Fatal("TIFF has no second page IFD")
	}
}

func TestEncodeRejectsUnknownFormatAndMissingImageOutput(t *testing.T) {
	fixture := filepath.Clean(formatFixture)
	if err := Encode(ctxTODO, "unknown", fixture, &bytes.Buffer{}); err == nil {
		t.Fatal("Encode(ctxTODO, unknown) 期望返回错误")
	}
	if err := Encode(ctxTODO, "png", fixture, nil); err == nil {
		t.Fatal("Encode(ctxTODO, png, nil) 期望返回未设置图像输出参数错误")
	}
}

func TestConvertImageWithoutOutputFails(t *testing.T) {
	for _, format := range Formats() {
		if format.Kind != KindImage {
			continue
		}
		t.Run(format.Name, func(t *testing.T) {
			// 输入无效时也应在解析前报告缺少输出，避免静默丢弃转换结果。
			err := Convert(t.Context(), "ofd", format.Name, []byte("invalid OFD"), nil)
			if err == nil || err.Error() != "未设置图像输出参数" {
				t.Fatalf("无图像输出时返回 %v", err)
			}
		})
	}
}

func TestImageRejectsDocumentFormatsBeforeReadingInput(t *testing.T) {
	for _, format := range []string{"pdf", "text", "html", "md"} {
		err := Image(t.Context(), []byte("invalid OFD"), WithFormat(format))
		if err == nil || !strings.Contains(err.Error(), "不是图像格式") {
			t.Fatalf("Image(%q) 未优先校验图像格式: %v", format, err)
		}
	}
}

func TestConvertImageUsesOptionWriters(t *testing.T) {
	for _, mode := range []string{"Writer", "ImageWriter"} {
		t.Run(mode, func(t *testing.T) {
			called := false
			var output bytes.Buffer
			option := Writer(func(int) (io.WriteCloser, error) {
				called = true
				return &nopWriteCloser{&output}, nil
			})
			if mode == "ImageWriter" {
				option = ImageWriter(func(int, image.Image) error {
					called = true
					return nil
				})
			}
			if err := Convert(t.Context(), "ofd", "png", formatFixture, nil, option, DPI(24), Page(1)); err != nil {
				t.Fatal(err)
			}
			if !called || (mode == "Writer" && !bytes.HasPrefix(output.Bytes(), []byte("\x89PNG"))) {
				t.Fatal("图像选项写入器未接收到输出")
			}
		})
	}
}

func TestWithFormatOptionSelectsRegisteredEncoder(t *testing.T) {
	var output bytes.Buffer
	if err := Image(ctxTODO, formatFixture, WithFormat("svg"), Page(1), Writer(func(int) (io.WriteCloser, error) {
		return &nopWriteCloser{&output}, nil
	})); err != nil {
		t.Fatalf("Image(ctxTODO, WithFormat(svg)) 失败: %v", err)
	}
	if !bytes.Contains(output.Bytes(), []byte("<svg")) {
		t.Fatalf("Image(ctxTODO, WithFormat(svg)) 输出不是 SVG: %q", output.String()[:min(64, output.Len())])
	}
}
