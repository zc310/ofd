package compare

import (
	"context"
	"maps"
	"os/exec"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"

	"github.com/zc310/ofd/internal/version"
)

// Environment 保存本次比较的工具版本及字体目录信息，供各格式报告复现环境。
// 字体清单描述 Fontconfig 可见的字体，不表示每页实际使用的字体。
type Environment struct {
	Platform      string            `json:"platform"`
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

// FontFace 描述系统中可用的字体家族与样式，名称保留 Fontconfig 的原始输出。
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
		Platform: runtime.GOOS + "/" + runtime.GOARCH, GoVersion: runtime.Version(),
		Renderers: map[string]string{}, Tools: map[string]string{},
		Fonts: FontEnvironment{Source: "fontconfig", Status: "unavailable", Note: "未获取 Fontconfig 字体清单；复现时请固定系统字体环境。"},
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

func collectFonts(ctx context.Context, env *Environment) (*Environment, error) {
	fontList, err := exec.LookPath("fc-list")
	if err != nil {
		return env, ctx.Err()
	}
	if data, log, err := runPDFTool(ctx, fontList, 64<<10, "--version"); err == nil {
		env.Tools["fontconfig"] = firstToolVersion(data, log)
	}
	data, _, err := runPDFTool(ctx, fontList, 8<<20, "--format", "%{family}\t%{style}\n")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		env.Fonts.Note = "fc-list 执行失败或清单超过 8 MiB；字体环境不可用。"
		return env, nil //nolint:nilerr // 可选字体清单失败已记录，不能阻断文档比较。
	}
	lines := strings.Split(strings.TrimRight(string(data), "\r\n"), "\n")
	sort.Strings(lines)
	catalog := make([]FontFace, 0, len(lines))
	for _, line := range lines {
		family, style, ok := strings.Cut(line, "\t")
		if !ok || family == "" {
			env.Fonts.Note = "Fontconfig 返回空清单或无效记录；字体环境不可用。"
			return env, nil
		}
		catalog = append(catalog, FontFace{Family: family, Style: style})
	}
	env.Fonts.Status = "available"
	env.Fonts.Catalog = catalog
	env.Fonts.CatalogSHA256 = digest([]byte(strings.Join(lines, "\n")))
	env.Fonts.Note = "清单与 SHA-256 覆盖 Fontconfig 可见的字体家族和样式，不包含字体文件字节、匹配配置或本次实际使用记录。OFD 另有内置字体匹配与回退；内嵌字体由输入快照固定。"
	return env, nil
}

func firstToolVersion(data []byte, log string) string {
	return strings.SplitN(strings.TrimSpace(string(data)+"\n"+log), "\n", 2)[0]
}

func applyPDFEnvironment(settings *PDFSettings, env *Environment) {
	// 保留既有 pdf 字段语义，统一环境中的清单另外提供可检查的明细。
	settings.Platform = env.Platform
	settings.FontCatalogSHA256 = env.Fonts.CatalogSHA256
	settings.FontNote = env.Fonts.Note
}
