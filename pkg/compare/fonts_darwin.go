//go:build darwin

package compare

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/image/font/sfnt"
)

// collectNativeFonts 在 macOS 上直接读取系统字体文件，不依赖 Fontconfig。
func collectNativeFonts(ctx context.Context, env *Environment) (*Environment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	env.Fonts.Source = "system-fonts"
	lines, err := macOSFontLines()
	if err != nil {
		env.Fonts.Note = fontMacFailed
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
	env.Fonts.Note = fontMacNote
	return env, nil
}

// macOSFontDirs 返回系统、机器和用户字体目录。
func macOSFontDirs() []string {
	dirs := []string{
		"/System/Library/Fonts",
		"/System/Library/Fonts/Supplemental",
		"/Library/Fonts",
		"/Network/Library/Fonts",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "Library/Fonts"))
	}
	return dirs
}

// macOSFontLines 遍历系统字体目录，返回去重后的 “家族<TAB>样式” 行。
// 单个字体无法解析时跳过，不影响其余字体。
func macOSFontLines() ([]string, error) {
	seen := map[string]bool{}
	var lines []string
	for _, dir := range macOSFontDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			lower := strings.ToLower(name)
			if !strings.HasSuffix(lower, ".ttf") && !strings.HasSuffix(lower, ".otf") &&
				!strings.HasSuffix(lower, ".ttc") && !strings.HasSuffix(lower, ".otc") {
				continue
			}
			path := filepath.Join(dir, name)
			file, err := os.Open(path)
			if err != nil {
				continue
			}
			faces := sfntReaderFaces(file)
			_ = file.Close()
			for _, face := range faces {
				if seen[face] {
					continue
				}
				seen[face] = true
				lines = append(lines, face)
			}
		}
	}
	return lines, nil
}

// sfntReaderFaces 从 ReaderAt 解析字体，单个字体也会被 sfnt 当作一项集合返回。
func sfntReaderFaces(reader io.ReaderAt) []string {
	var out []string
	collection, err := sfnt.ParseCollectionReaderAt(reader)
	if err == nil {
		for i := range collection.NumFonts() {
			font, err := collection.Font(i)
			if err != nil {
				continue
			}
			if face := sfntFontFace(font); face != "" {
				out = append(out, face)
			}
		}
		return out
	}
	font, err := sfnt.ParseReaderAt(reader)
	if err != nil {
		return nil
	}
	if face := sfntFontFace(font); face != "" {
		out = append(out, face)
	}
	return out
}

// sfntFontFace 返回字体的 “家族<TAB>样式” 行。
func sfntFontFace(font *sfnt.Font) string {
	names := [][2]sfnt.NameID{
		{sfnt.NameIDTypographicFamily, sfnt.NameIDTypographicSubfamily},
		{sfnt.NameIDFamily, sfnt.NameIDSubfamily},
	}
	for _, ids := range names {
		family, familyErr := font.Name(nil, ids[0])
		subfamily, subErr := font.Name(nil, ids[1])
		if familyErr != nil || subErr != nil {
			continue
		}
		family, subfamily = strings.TrimSpace(family), strings.TrimSpace(subfamily)
		if family == "" {
			continue
		}
		return family + "\t" + subfamily
	}
	return ""
}
