package compare

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/version"
)

func testFontCatalog(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("字体目录工具替身使用 POSIX shell")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fc-list"), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestReportsKeepBothRenderersAndFontCatalogAcrossFormats(t *testing.T) {
	testFontCatalog(t, `if [ "$1" = --version ]; then printf 'fontconfig test-version\n' >&2; else printf 'Zeta\tBold\n中文宋体\tRegular\nAlpha\t\n'; fi`)
	ofd := testOFD(t, "Hello")
	var reports []*Report
	ofdReport, err := DocumentPair(t.Context(), ofd, ofd, nil)
	if err != nil {
		t.Fatal(err)
	}
	reports = append(reports, ofdReport)
	t.Run("with_poppler", func(t *testing.T) {
		requirePoppler(t)
		pdf := writePDFTest(t, pdfTestPage{content: pdfTextContent("Hello")})
		for _, paths := range [][2]string{{pdf, pdf}, {ofd, pdf}, {pdf, ofd}} {
			report, err := DocumentPair(t.Context(), paths[0], paths[1], nil)
			if err != nil {
				t.Fatal(err)
			}
			reports = append(reports, report)
		}
		report, err := PDFFiles(t.Context(), []string{pdf, pdf}, PDFOptions{})
		if err != nil {
			t.Fatal(err)
		}
		reports = append(reports, report)
	})
	t.Setenv("PATH", t.TempDir())
	for _, report := range reports {
		env := report.Environment
		wantOFD := report.Options.Visual && (report.PDF == nil || report.CrossFormat)
		wantPDF := report.Options.Visual && (report.PDF != nil || report.CrossFormat)
		if env == nil || env.Platform != runtime.GOOS+"/"+runtime.GOARCH || env.GoVersion != runtime.Version() {
			t.Fatal("比较未记录平台和 Go 版本")
		}
		if (env.Renderers["OFD"] != "") != wantOFD || (env.Renderers["PDF"] != "") != wantPDF {
			t.Fatalf("渲染引擎与实际输入不符：%v", env.Renderers)
		}
		if wantOFD && !strings.Contains(env.Renderers["OFD"], version.Version) {
			t.Fatal("OFD 渲染器未使用项目实际版本")
		}
		if env.Tools["fontconfig"] != "fontconfig test-version" || env.Fonts.Status != "available" ||
			env.Fonts.CatalogSHA256 != digest([]byte("Alpha\t\nZeta\tBold\n中文宋体\tRegular")) ||
			!reflect.DeepEqual(env.Fonts.Catalog, []FontFace{{Family: "Alpha"}, {Family: "Zeta", Style: "Bold"}, {Family: "中文宋体", Style: "Regular"}}) {
			t.Fatalf("字体清单未正确排序、记录或计算摘要：%+v", env.Fonts)
		}
		if wantPDF && (env.Tools["pdftotext"] == "" || env.Tools["pdftoppm"] == "" || env.Tools["pdfinfo"] != "") {
			t.Fatal("报告丢失 Poppler 工具版本")
		}
		if !report.Options.Visual && (len(env.Renderers) != 0 || env.Tools["pdftoppm"] != "") {
			t.Fatal("未启用画面却记录了未运行的渲染工具")
		}
		if report.PDF != nil && (report.PDF.FontCatalogSHA256 != env.Fonts.CatalogSHA256 || report.PDF.Tools["pdftoppm"] != env.Tools["pdftoppm"]) {
			t.Fatal("既有 PDF 环境字段与统一环境不一致")
		}
		// 报告输出应使用采集时的环境，而不是重新查询当前的字体目录。
		env.BuildModified = new(false)
		for _, format := range []string{"json", "html", "text", "markdown"} {
			var out bytes.Buffer
			if err := WriteReport(&out, report, format); err != nil {
				t.Fatal(err)
			}
			if format == "json" {
				var decoded Report
				if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(decoded.Environment, env) {
					t.Fatal("JSON 丢失环境信息")
				}
				continue
			}
			for _, text := range []string{"渲染环境", "中文宋体", "fontconfig test-version", env.Fonts.CatalogSHA256, env.Platform, env.GoVersion} {
				if !strings.Contains(out.String(), text) {
					t.Fatalf("%s 报告缺少 %s", format, text)
				}
			}
			if format == "html" && !strings.Contains(out.String(), "程序构建含未提交修改：否") {
				t.Fatal("干净构建被错误标记为包含未提交修改")
			}
		}
	}
}

func TestUnavailableFontCatalogDoesNotPreventComparison(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "missing"},
		{name: "command_failure", body: "exit 1"},
		{name: "empty", body: "exit 0"},
		{name: "malformed", body: "printf 'invalid record\\n'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "missing" && runtime.GOOS == "windows" {
				t.Skip("Windows 从字体注册表获取字体清单，不依赖 fc-list")
			}
			if tc.body == "" {
				t.Setenv("PATH", t.TempDir())
			} else {
				testFontCatalog(t, tc.body)
			}
			source := testOFD(t, "unchanged")
			report, err := Files(t.Context(), []string{source, source}, Options{})
			if err != nil {
				t.Fatal(err)
			}
			env := report.Environment
			if !report.Comparisons[0].Equal || env.Fonts.Status != "unavailable" || env.Fonts.CatalogSHA256 != "" || len(env.Fonts.Catalog) != 0 || len(env.Renderers) != 0 {
				t.Fatal("字体目录不可用改变了相同判定或虚报了渲染环境")
			}
			var out bytes.Buffer
			if err := WriteReport(&out, report, "html"); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "字体环境不可用") {
				t.Fatal("字体目录不可用未在报告中说明")
			}
		})
	}
}

func TestWindowsVersionAndFontNames(t *testing.T) {
	for _, tc := range []struct {
		major, minor, build uint32
		want                string
	}{
		{10, 0, 19045, "Windows 10 · 10.0.19045"},
		{10, 0, 22631, "Windows 11 · 10.0.22631"},
		{6, 1, 7601, "Windows 6.1 · 6.1.7601"},
	} {
		if got := windowsVersionLabel(tc.major, tc.minor, tc.build); got != tc.want {
			t.Errorf("Windows 版本 %d.%d.%d 显示为 %q，预期 %q", tc.major, tc.minor, tc.build, got, tc.want)
		}
	}
	for _, tc := range []struct{ name, family, style string }{
		{"Arial (TrueType)", "Arial", ""},
		{"Arial Bold (TrueType)", "Arial", "Bold"},
		{"Arial Bold Italic (TrueType)", "Arial", "Bold Italic"},
		{"Segoe UI Semibold (TrueType)", "Segoe UI", "Semibold"},
		{"Microsoft YaHei UI (TrueType)", "Microsoft YaHei UI", ""},
		{"Arial Narrow (TrueType)", "Arial Narrow", ""},
		{"Yu Gothic UI Light (OpenType)", "Yu Gothic UI", "Light"},
	} {
		family, style := splitWindowsFontName(tc.name)
		if family != tc.family || style != tc.style {
			t.Errorf("%q 拆分为 %q / %q，预期 %q / %q", tc.name, family, style, tc.family, tc.style)
		}
	}
}

func TestFontCollectionHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := collectEnvironment(ctx, true, true, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("环境采集未保留取消错误：%v", err)
	}
}
