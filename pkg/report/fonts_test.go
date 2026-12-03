package report

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
)

func TestParseFontsSelectsChineseCollectionFacesAndOwnsInput(t *testing.T) {
	regular := reportTestChineseFont(t, goregular.TTF, 400)
	bold := reportTestChineseFont(t, gobold.TTF, 700)
	for _, collection := range []bool{false, true} {
		name := "TTF"
		if collection {
			name = "TTC"
		}
		t.Run(name, func(t *testing.T) {
			regularData, boldData := bytes.Clone(regular), bytes.Clone(bold)
			if collection {
				regularData = reportTestCollection(goregular.TTF, regular, bold)
				boldData = regularData
			}
			originalRegular, originalBold := bytes.Clone(regularData), bytes.Clone(boldData)
			fonts, err := ParseFonts(regularData, boldData)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(regularData, originalRegular) || !bytes.Equal(boldData, originalBold) {
				t.Fatal("解析修改了调用方字体数据")
			}
			clear(regularData)
			clear(boldData)
			for _, f := range []Font{fonts.regular, fonts.bold} {
				if bytes.HasPrefix(f.Data, []byte("ttcf")) || !supportsChinese(f.Face) {
					t.Fatal("字体集合未提取为独立中文字体")
				}
				if _, err := f.PrepareText(t.Context(), "中文报告", 10, Width); err != nil {
					t.Fatalf("修改原始输入破坏了字体快照: %v", err)
				}
			}
			if isBoldFont(fonts.regular.Data) || !isBoldFont(fonts.bold.Data) {
				t.Fatal("常规和粗体字体面选择错误")
			}
			b, err := NewWithFonts(t.Context(), creator.Document{ID: "memory-fonts"}, fonts)
			if err != nil {
				t.Fatal(err)
			}
			b.Heading(1, "报告", nil)
			b.Paragraph("中文报告", nil)
			doc, err := b.Build()
			if err != nil || len(doc.Pages) != 1 {
				t.Fatalf("内存字体报告排版失败: doc=%v err=%v", doc, err)
			}
		})
	}
}

func TestParseFontsRejectsInvalidOrMismatchedFaces(t *testing.T) {
	regular := reportTestChineseFont(t, goregular.TTF, 400)
	otherFamily := reportTestChineseFont(t, gomono.TTF, 700)
	for _, test := range []struct {
		name          string
		regular, bold []byte
	}{
		{name: "空常规字体"},
		{name: "损坏常规字体", regular: []byte("invalid")},
		{name: "常规字体不含中文", regular: goregular.TTF},
		{name: "损坏粗体", regular: regular, bold: []byte("invalid")},
		{name: "粗体不含中文", regular: regular, bold: gobold.TTF},
		{name: "常规字重冒充粗体", regular: regular, bold: regular},
		{name: "不同字体族", regular: regular, bold: otherFamily},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := ParseFonts(test.regular, test.bold); err == nil {
				t.Fatal("无效字体未返回错误")
			}
		})
	}
}

func TestLoadFontsRemainsUsableAfterSourceFilesAreRemoved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Go-Regular.ttf")
	boldPath := filepath.Join(dir, "Go-Bold.ttf")
	for path, data := range map[string][]byte{
		path:     reportTestChineseFont(t, goregular.TTF, 400),
		boldPath: reportTestChineseFont(t, gobold.TTF, 700),
	} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fonts, err := LoadFonts(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{path, boldPath} {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	b, err := NewWithFonts(t.Context(), creator.Document{ID: "loaded-fonts"}, fonts)
	if err != nil {
		t.Fatal(err)
	}
	if b.Document.Options.BoldFont == "" {
		t.Fatal("字体集没有保留已加载的同族粗体")
	}
	b.Heading(1, "报告", nil)
	if _, err := b.Build(); err != nil {
		t.Fatalf("复用字体集仍依赖源文件: %v", err)
	}
}

func TestNewWithFontsReusesRegularFontWithoutSystemBoldLookup(t *testing.T) {
	t.Parallel()
	fonts, err := ParseFonts(reportTestChineseFont(t, goregular.TTF, 400), nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		t.Run(string(rune('A'+i)), func(t *testing.T) {
			t.Parallel()
			b, err := NewWithFonts(t.Context(), creator.Document{ID: t.Name()}, fonts)
			if err != nil {
				t.Fatal(err)
			}
			if b.Document.Options.BoldFont != "" {
				t.Fatal("无粗体时不应补入系统字体")
			}
			expected := flow.Fluent2Theme()
			for i := range expected.Headings {
				expected.Headings[i].Font = "Flow-Regular"
			}
			if !reflect.DeepEqual(b.Document.Options.Theme, expected) {
				t.Fatal("无粗体时应沿用常规字体，并保留 Fluent 2 的字号、间距和配色")
			}
			b.Heading(1, "报告", nil)
			b.Paragraph(t.Name(), nil)
			doc, err := b.Build()
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.Pages) != 1 || len(b.Document.Blocks) != 2 {
				t.Fatal("复用字体的报告之间共享了内容状态")
			}
			if err := WriteOFD(t.Context(), io.Discard, doc); err != nil {
				t.Fatal(err)
			}
			if err := WritePDF(t.Context(), io.Discard, doc); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNewWithFontsRejectsUninitializedFontsAndPreservesCancellation(t *testing.T) {
	for _, fonts := range []*Fonts{nil, {}} {
		if _, err := NewWithFonts(t.Context(), creator.Document{}, fonts); err == nil {
			t.Fatal("未初始化字体集未返回错误")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := NewWithFonts(ctx, creator.Document{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("丢失上下文取消错误: %v", err)
	}
}
