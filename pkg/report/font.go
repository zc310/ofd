package report

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/zc310/ofd/internal/fontrepair"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	fontfile "github.com/zc310/ofd/internal/thirdparty/font"
	"golang.org/x/image/font/sfnt"
)

var (
	errNoChineseFont = errors.New("未找到可用于 OFD/PDF 报告的中文字体，请指定 TTF、OTF 或 TTC 字体路径")
	errNoFontFace    = errors.New("字体集合中没有匹配的中文字体面")
	errNoChinese     = errors.New("字体不包含可用的中文字符")
	errFontFamily    = errors.New("字体族不匹配")
	errNotBold       = errors.New("字体不是实际粗体字体面")
)

// Font 是排版度量与嵌入共用的字体快照。
type Font struct {
	// Data 是可独立嵌入的字体数据。
	Data []byte
	// Face 是与 Data 对应、供文字度量使用的字体面。
	Face *sfnt.Font
	path string
}

// Fonts 保存可复用的报告字体。通过 LoadFonts 或 ParseFonts 创建后可供多个报告并发使用。
// 创建报告后不得修改 Builder.Document.Options.Fonts 中共享的字体数据。
type Fonts struct {
	regular Font
	bold    Font
}

// LoadFonts 一次加载常规字体及可用的同族实际粗体，供多次 NewWithFonts 调用复用。
// path 为空时自动查找中文系统字体，粗体选择规则与 New 相同。
func LoadFonts(path string) (*Fonts, error) {
	regular, err := LoadFont(path)
	if err != nil {
		return nil, err
	}
	bold, _ := loadBoldFont(regular)
	return &Fonts{regular: regular, bold: bold}, nil
}

// ParseFonts 从内存中的 TTF、OTF 或 TTC 创建可复用的报告字体，并复制输入数据。
// regular 必须包含中文；bold 为空时标题沿用常规字体，否则须为同族实际粗体。
// TTC 自动选择匹配的中文字体面。本函数不读取文件或查找系统字体。
func ParseFonts(regular, bold []byte) (*Fonts, error) {
	f, err := parseFontFamilyFaceIndex(bytes.Clone(regular), "", false, -1)
	if err != nil {
		return nil, fmt.Errorf("解析报告常规字体: %w", err)
	}
	fonts := &Fonts{regular: f}
	if len(bold) == 0 {
		return fonts, nil
	}
	family := fontFamily(f.Face)
	if family == "" {
		return nil, errFontFamily
	}
	fonts.bold, err = parseFontFamilyFaceIndex(bytes.Clone(bold), family, true, -1)
	if err != nil {
		return nil, fmt.Errorf("解析报告粗体字体: %w", err)
	}
	return fonts, nil
}

// LoadFont 加载显式字体或自动查找中文系统字体。
func LoadFont(explicit string) (Font, error) {
	if explicit != "" {
		f, err := loadFontFile(explicit)
		if err != nil {
			return Font{}, fmt.Errorf("加载报告字体 %q: %w", explicit, err)
		}
		return f, nil
	}
	seen := map[string]bool{}
	for _, name := range []string{"Noto Sans CJK SC", "Noto Sans SC", "Source Han Sans SC", "Microsoft YaHei", "微软雅黑", "等线", "SimSun", "宋体", "WenQuanYi Micro Hei", "仿宋", "楷体", "黑体"} {
		selected, ok := canvas.FindSystemFontFace(name, canvas.FontRegular)
		key := fmt.Sprintf("%s#%d", selected.Filename, selected.Index)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		if f, err := loadFontFamilyFaceIndex(selected.Filename, selected.Family, false, selected.Index); err == nil {
			return f, nil
		}
	}
	return Font{}, errNoChineseFont
}

func loadFontFile(path string) (Font, error) {
	return loadFontFamilyFile(path, "")
}

// loadBoldFont 只接受同族的实际粗体，避免系统匹配器返回常规字体或其他字体族。
func loadBoldFont(regular Font) (Font, bool) {
	family := fontFamily(regular.Face)
	if family == "" {
		return Font{}, false
	}
	if selected, ok := canvas.FindSystemFontFace(family, canvas.FontBold); ok {
		// 系统匹配结果已经选定了具体字重和集合索引，不能只保留路径再取首个粗体面。
		if bold, err := loadFontFamilyFaceIndex(selected.Filename, family, true, selected.Index); err == nil {
			return bold, true
		}
	}
	var paths []string
	if regular.path != "" {
		// 显式字体可能位于系统索引之外；同目录的候选仍须核对字体族和实际字重。
		name := filepath.Base(regular.path)
		for _, replacement := range [][2]string{{"Regular", "Bold"}, {"regular", "bold"}, {"REGULAR", "BOLD"}} {
			if strings.Contains(name, replacement[0]) {
				paths = append(paths, filepath.Join(filepath.Dir(regular.path), strings.ReplaceAll(name, replacement[0], replacement[1])))
			}
		}
		// 同一个 TTC 也可能同时包含常规和粗体字体面。
		paths = append(paths, regular.path)
	}
	seen := map[string]bool{}
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		if bold, err := loadFontFamilyFace(path, family, true); err == nil {
			return bold, true
		}
	}
	return Font{}, false
}

func fontFamily(face *sfnt.Font) string {
	var buffer sfnt.Buffer
	for _, id := range []sfnt.NameID{sfnt.NameIDTypographicFamily, sfnt.NameIDFamily} {
		if name, err := face.Name(&buffer, id); err == nil && strings.TrimSpace(name) != "" {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

func loadFontFamilyFile(path, family string) (Font, error) {
	return loadFontFamilyFace(path, family, false)
}

func fontWeight(data []byte) int {
	parsed, err := fontfile.ParseSFNT(data, 0)
	if err != nil || parsed.OS2 == nil {
		return 0
	}
	return int(parsed.OS2.UsWeightClass)
}

func isBoldFont(data []byte) bool {
	return fontWeight(data) >= 600
}

func loadFontFamilyFace(path, family string, bold bool) (Font, error) {
	return loadFontFamilyFaceIndex(path, family, bold, -1)
}

func loadFontFamilyFaceIndex(path, family string, bold bool, index int) (Font, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Font{}, err
	}
	f, err := parseFontFamilyFaceIndex(data, family, bold, index)
	if err != nil {
		return Font{}, err
	}
	f.path = path
	return f, nil
}

func parseFontFamilyFaceIndex(data []byte, family string, bold bool, index int) (Font, error) {
	if bytes.HasPrefix(data, []byte("ttcf")) {
		collection, err := sfnt.ParseCollection(data)
		if err != nil {
			return Font{}, err
		}
		var selected []byte
		bestDistance := math.MaxInt
		selectedFamily := family
		for i := 0; i < collection.NumFonts(); i++ {
			if index >= 0 && i != index {
				continue
			}
			face, err := collection.Font(i)
			if err != nil {
				return Font{}, err
			}
			if supportsChinese(face) && (selectedFamily == "" || strings.EqualFold(fontFamily(face), selectedFamily)) {
				faceData, err := fontrepair.ExtractCollectionFace(data, i)
				if err != nil {
					return Font{}, err
				}
				if bold && !isBoldFont(faceData) {
					continue
				}
				if bold || index >= 0 {
					selected = faceData
					break
				}
				// 保留首个中文字体族，在同族中选择最接近常规字重的面。
				selectedFamily = fontFamily(face)
				weight := fontWeight(faceData)
				distance := max(weight-400, 400-weight)
				if weight == 0 {
					distance = math.MaxInt - 1
				}
				if distance < bestDistance {
					selected, bestDistance = faceData, distance
				}
				if distance == 0 || selectedFamily == "" {
					break
				}
			}
		}
		if selected == nil {
			return Font{}, errNoFontFace
		}
		data = selected
	}
	face, parseErr := sfnt.Parse(data)
	// 度量和 flow 写出使用同一可解析快照；修复产物不可用时仍尝试原始数据。
	if repaired, err := fontrepair.Repair(data); err == nil {
		if parsed, err := sfnt.Parse(repaired); err == nil {
			data, face, parseErr = repaired, parsed, nil
		}
	}
	if parseErr != nil {
		return Font{}, parseErr
	}
	if !supportsChinese(face) {
		return Font{}, errNoChinese
	}
	if family != "" && !strings.EqualFold(fontFamily(face), family) {
		return Font{}, fmt.Errorf("%w: %q", errFontFamily, family)
	}
	if bold && !isBoldFont(data) {
		return Font{}, errNotBold
	}
	return Font{Data: data, Face: face}, nil
}

func supportsChinese(face *sfnt.Font) bool {
	var buffer sfnt.Buffer
	for _, r := range "中文校验报告" {
		glyph, err := face.GlyphIndex(&buffer, r)
		if err != nil || glyph == 0 {
			return false
		}
	}
	return true
}
