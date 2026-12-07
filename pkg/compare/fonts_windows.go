//go:build windows

package compare

import (
	"context"
	"errors"
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// collectNativeFonts 在 Windows 上从字体注册表列出已安装字体，不依赖 Fontconfig。
func collectNativeFonts(ctx context.Context, env *Environment) (*Environment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	env.Fonts.Source = "windows-registry"
	lines, err := windowsFontLines()
	if err != nil {
		env.Fonts.Note = fontWindowsFailed
		return env, nil //nolint:nilerr // 可选字体清单失败已记录，不能阻断文档比较。
	}
	sort.Strings(lines)
	catalog := make([]FontFace, 0, len(lines))
	for _, line := range lines {
		family, style, _ := strings.Cut(line, "\t")
		if family == "" {
			continue
		}
		catalog = append(catalog, FontFace{Family: family, Style: style})
	}
	if len(catalog) == 0 {
		env.Fonts.Note = fontInvalidList
		return env, nil
	}
	env.Fonts.Status = "available"
	env.Fonts.Catalog = catalog
	env.Fonts.CatalogSHA256 = digest([]byte(strings.Join(lines, "\n")))
	env.Fonts.Note = fontWindowsNote
	return env, nil
}

// windowsFontLines 读取机器级和用户级字体注册表，返回排序前的 “家族<TAB>样式” 行。
func windowsFontLines() ([]string, error) {
	seen := map[string]bool{}
	var lines []string
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		key, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows NT\CurrentVersion\Fonts`, registry.QUERY_VALUE)
		if err != nil {
			if errors.Is(err, registry.ErrNotExist) {
				continue
			}
			return nil, err
		}
		names, err := key.ReadValueNames(0)
		_ = key.Close()
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			family, style := splitWindowsFontName(name)
			line := family + "\t" + style
			if family == "" || seen[line] {
				continue
			}
			seen[line] = true
			lines = append(lines, line)
		}
	}
	return lines, nil
}
