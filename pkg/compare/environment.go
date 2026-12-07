package compare

import (
	"context"
	"fmt"
	"maps"
	"os/exec"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"

	"github.com/zc310/ofd/internal/version"
)

// 字体环境说明的源文本；HTML 报告按当前语言翻译已知诊断。
const (
	fontNotCollected  = "未获取 Fontconfig 字体清单；复现时请固定系统字体环境。"
	fontCommandFailed = "fc-list 执行失败或清单超过 8 MiB；字体环境不可用。"
	fontInvalidList   = "Fontconfig 返回空清单或无效记录；字体环境不可用。"
	fontCatalogNote   = "清单与 SHA-256 覆盖 Fontconfig 可见的字体家族和样式，不包含字体文件字节、匹配配置或本次实际使用记录。OFD 另有内置字体匹配与回退；内嵌字体由输入快照固定。"
	fontWindowsNote   = "清单与 SHA-256 来自 Windows 字体注册表，只覆盖已安装字体的名称，不包含字体文件字节、匹配配置或本次实际使用记录。OFD 另有内置字体匹配与回退；内嵌字体由输入快照固定。"
	fontWindowsFailed = "读取 Windows 字体注册表失败；字体环境不可用。"
	fontMacNote       = "清单与 SHA-256 来自 macOS 系统字体文件的名称表，只覆盖已安装字体的家族和样式，不包含字体文件字节、匹配配置或本次实际使用记录。OFD 另有内置字体匹配与回退；内嵌字体由输入快照固定。"
	fontMacFailed     = "读取 macOS 系统字体文件失败；字体环境不可用。"
)

// Environment 保存本次比较的工具版本及字体目录信息，供各格式报告复现环境。
// 字体清单描述系统可见的字体，不表示每页实际使用的字体。
type Environment struct {
	Platform      string            `json:"platform"`
	OSVersion     string            `json:"os_version,omitempty"`
	GoVersion     string            `json:"go_version"`
	BuildRevision string            `json:"build_revision,omitempty"`
	BuildModified *bool             `json:"build_modified,omitempty"`
	Renderers     map[string]string `json:"renderers"`
	Tools         map[string]string `json:"tools"`
	Fonts         FontEnvironment   `json:"fonts"`
}

// FontEnvironment 的摘要只覆盖按顺序排列的家族与样式，不包含字体文件字节。
type FontEnvironment struct {
	Source        string     `json:"source"`
	Status        string     `json:"status"`
	CatalogSHA256 string     `json:"catalog_sha256,omitempty"`
	Catalog       []FontFace `json:"catalog,omitempty"`
	Note          string     `json:"note"`
}

// FontFace 描述系统中可用的字体家族与样式，名称保留系统字体目录的原始输出。
type FontFace struct {
	Family string `json:"family"`
	Style  string `json:"style"`
}

func collectEnvironment(ctx context.Context, visual, ofd bool, tools map[string]string) (*Environment, error) {
	env := baseEnvironment()
	maps.Copy(env.Tools, tools)
	if visual {
		if ofd {
			env.Renderers["OFD"] = "OFD 内置 canvas v" + version.Version
		}
		if version := tools["pdfium"]; version != "" {
			env.Renderers["PDF"] = version
		} else if version := tools["pdftoppm"]; version != "" {
			env.Renderers["PDF"] = "Poppler · " + version
		}
	}
	return collectFonts(ctx, env)
}

// 基础环境无需外部工具，原始图片比较也能记录解码器使用的 Go 版本。
func baseEnvironment() *Environment {
	env := &Environment{
		Platform: runtime.GOOS + "/" + runtime.GOARCH, OSVersion: osVersion(),
		GoVersion: runtime.Version(),
		Renderers: map[string]string{}, Tools: map[string]string{},
		Fonts: FontEnvironment{Source: "none", Status: "unavailable", Note: fontNotCollected},
	}
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range build.Settings {
			switch setting.Key {
			case "vcs.revision":
				env.BuildRevision = setting.Value
			case "vcs.modified":
				modified, err := strconv.ParseBool(setting.Value)
				if err == nil {
					env.BuildModified = &modified
				}
			}
		}
	}
	return env
}

// collectFonts 优先使用 Fontconfig；没有时由系统实现列出字体（Windows 使用字体注册表，macOS 读取系统字体文件）。
func collectFonts(ctx context.Context, env *Environment) (*Environment, error) {
	fontList, err := exec.LookPath("fc-list")
	if err != nil {
		return collectNativeFonts(ctx, env)
	}
	if data, log, err := runPDFTool(ctx, fontList, 64<<10, "--version"); err == nil {
		env.Tools["fontconfig"] = firstToolVersion(data, log)
	}
	data, _, err := runPDFTool(ctx, fontList, 8<<20, "--format", "%{family}\t%{style}\n")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		env.Fonts.Note = fontCommandFailed
		return env, nil //nolint:nilerr // 可选字体清单失败已记录，不能阻断文档比较。
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	sort.Strings(lines)
	catalog := make([]FontFace, 0, len(lines))
	for _, line := range lines {
		family, style, ok := strings.Cut(line, "\t")
		if !ok || family == "" {
			env.Fonts.Note = fontInvalidList
			return env, nil
		}
		catalog = append(catalog, FontFace{Family: family, Style: style})
	}
	env.Fonts.Source = "fontconfig"
	env.Fonts.Status = "available"
	env.Fonts.Catalog = catalog
	env.Fonts.CatalogSHA256 = digest([]byte(strings.Join(lines, "\n")))
	env.Fonts.Note = fontCatalogNote
	return env, nil
}

func firstToolVersion(data []byte, log string) string {
	return strings.SplitN(strings.TrimSpace(string(data)+"\n"+log), "\n", 2)[0]
}

// isWindowsFontStyle 判断 Windows 字体注册表显示名末尾的样式词。
func isWindowsFontStyle(word string) bool {
	switch word {
	case "Bold", "Italic", "Oblique", "Light", "Semibold", "SemiBold", "Black",
		"Heavy", "Medium", "Thin", "ExtraLight", "UltraLight", "ExtraBold",
		"DemiBold", "Regular":
		return true
	}
	return false
}

// windowsVersionLabel 把 Windows 内部版本号变成可读的产品名，例如 “Windows 11 · 10.0.22631”。
func windowsVersionLabel(major, minor, build uint32) string {
	name := fmt.Sprintf("Windows %d.%d", major, minor)
	switch {
	case major == 10 && build >= 22000:
		name = "Windows 11"
	case major == 10:
		name = "Windows 10"
	case major > 10:
		name = fmt.Sprintf("Windows %d", major)
	}
	return fmt.Sprintf("%s · %d.%d.%d", name, major, minor, build)
}

// splitWindowsFontName 把注册表显示名拆成家族和样式，去掉 “(TrueType)” 等类型后缀。
func splitWindowsFontName(name string) (string, string) {
	if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
		name = name[:i]
	}
	name = strings.TrimSpace(name)
	words := strings.Fields(name)
	cut := len(words)
	for cut > 0 && isWindowsFontStyle(words[cut-1]) {
		cut--
	}
	if cut == len(words) {
		return name, ""
	}
	return strings.Join(words[:cut], " "), strings.Join(words[cut:], " ")
}

func applyPDFEnvironment(settings *PDFSettings, env *Environment) {
	// 保留既有 pdf 字段语义，统一环境中的清单另外提供可检查的明细。
	settings.Platform = env.Platform
	settings.FontCatalogSHA256 = env.Fonts.CatalogSHA256
	settings.FontNote = env.Fonts.Note
}
