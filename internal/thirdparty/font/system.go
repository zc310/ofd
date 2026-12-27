package font

import (
	"encoding/gob"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

func DefaultFontDirs() []string {
	var dirs []string
	switch runtime.GOOS {
	case "aix", "dragonfly", "freebsd", "illumos", "js", "linux", "nacl", "netbsd", "openbsd", "solaris":
		dirs = []string{
			"/usr/share/fonts",
			"/usr/local/share/fonts",
		}
		if home := os.Getenv("HOME"); home != "" {
			dirs = append(dirs, filepath.Join(home, ".fonts"))
			dirs = append(dirs, filepath.Join(home, ".local/share/fonts"))
		}
		if xdgDataHome := os.Getenv("XDG_DATA_HOME"); xdgDataHome != "" {
			dirs = append(dirs, filepath.Join(xdgDataHome, "fonts"))
		}
		if xdgDataDirs := os.Getenv("XDG_DATA_DIRS"); xdgDataDirs != "" {
			dirs = append(dirs, filepath.Join(xdgDataDirs, "fonts"))
		}
	case "android":
		dirs = []string{
			"/system/fonts",
			"/system/font",
			"/data/fonts",
		}
	case "darwin":
		dirs = []string{
			"/Library/Fonts",
			"/System/Library/Fonts",
			"/Network/Library/Fonts",
			"/System/Library/Assets/com_apple_MobileAsset_Font3",
			"/System/Library/Assets/com_apple_MobileAsset_Font4",
			"/System/Library/Assets/com_apple_MobileAsset_Font5",
		}
		if home := os.Getenv("HOME"); home != "" {
			dirs = append(dirs, filepath.Join(home, "Library", "Fonts"))
		}
	case "ios":
		dirs = []string{
			"/System/Library/Fonts",
			"/System/Library/Fonts/Cache",
		}
	case "plan9":
		dirs = []string{
			"/lib/font",
		}
		if home := os.Getenv("HOME"); home != "" {
			dirs = append(dirs, filepath.Join(home, "lib", "font"))
		}
	case "windows":
		sysRoot := filepath.VolumeName(os.Getenv("SYSTEMROOT"))
		if sysRoot == "" {
			sysRoot = os.Getenv("SYSTEMDRIVE")
		}
		if sysRoot == "" { // try with the common C:
			sysRoot = "C:"
		}
		dirs = []string{
			filepath.Join(sysRoot, "\\", "Windows", "Fonts"),
		}
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			dirs = append(dirs, filepath.Join(localAppData, "Microsoft", "Windows", "Fonts"))
		}
	}
	return dirs
}

func DefaultGenericFonts() map[string][]string {
	// TODO: use OS and OS version or maybe even parse fontconfig files for Unix
	fonts := map[string][]string{}
	//switch runtime.GOOS {
	//case "darwin", "ios":
	//	if font == "-apple-system" {
	//	}
	//}

	// these defaults are from ArchLinux
	fonts["serif"] = []string{
		"Noto Serif",
		"DejaVu Serif",
		"Times New Roman",
		"Thorndale AMT",
		"Luxi Serif",
		"Nimbus Roman No9 L",
		"Nimbus Roman",
		"Times",
	}
	fonts["sans-serif"] = []string{
		"Noto Sans",
		"DejaVu Sans",
		"Verdana",
		"Arial",
		"Albany AMT",
		"Luxi Sans",
		"Nimbus Sans L",
		"Nimbus Sans",
		"Helvetica",
		"Lucida Sans Unicode",
		"BPG Glaho International",
		"Tahoma",
	}
	fonts["cursive"] = []string{
		"ITC Zapf Chancery Std",
		"Zapfino",
		"Comic Sans MS",
	}
	fonts["fantasy"] = []string{
		"Impact",
		"Copperplate Gothic Std",
		"Cooper Std",
		"Bauhaus Std",
	}
	fonts["monospace"] = []string{
		"Noto Sans Mono",
		"DejaVu Sans Mono",
		"Inconsolata",
		"Andale Mono",
		"Courier New",
		"Cumberland AMT",
		"Luxi Mono",
		"Nimbus Mono L",
		"Nimbus Mono",
		"Nimbus Mono PS",
		"Courier",
	}
	return fonts
}

// Style defines the font style to be used for the font. It specifies a boldness with optionally italic, e.g. Black | Italic will specify a black boldness (a font-weight of 800 in CSS) and italic.
type Style int

// see Style
const (
	UnknownStyle Style = -1
	Thin         Style = iota
	ExtraLight
	Light
	Regular
	Medium
	SemiBold
	Bold
	ExtraBold
	Black
	Italic Style = 1 << 8
)

func ParseStyleCSS(weight int, italic bool) Style {
	weight = int(float64(weight)/100.0+0.5) * 100
	if weight < 100 {
		weight = 100
	} else if 900 < weight {
		weight = 900
	}

	var style Style
	if italic {
		style = Italic
	}
	switch weight {
	case 100:
		return style | Thin
	case 200:
		return style | ExtraLight
	case 300:
		return style | Light
	case 500:
		return style | Medium
	case 600:
		return style | SemiBold
	case 700:
		return style | Bold
	case 800:
		return style | ExtraBold
	case 900:
		return style | Black
	}
	return style | Regular
}

func ParseStyle(s string) Style {
	var style Style
	s = strings.TrimSpace(s)
	italics := []string{"Italic", "Oblique", "Slanted", "Italique", "Cursiva", "Slant", "Ita", "Obl"}
	for _, italic := range italics {
		if strings.HasSuffix(s, italic) {
			s = s[:len(s)-len(italic)]
			if 0 < len(s) && (s[len(s)-1] == ' ' || s[len(s)-1] == '-') {
				s = s[:len(s)-1]
			}
			style = Italic
			break
		}
	}

	switch s {
	case "", "Regular", "Normal", "Normál", "Reg", "Roman", "Text", "Book":
		style |= Regular
	case "Thin", "Hairline":
		style |= Thin
	case "ExtraLight", "UltraLight", "Extra Light", "ExtraLt":
		style |= ExtraLight
	case "Light", "Lt", "SemiLight":
		style |= Light
	case "Medium", "Med":
		style |= Medium
	case "SemiBold", "Semibold", "Demi", "Semi Bold", "Semibd":
		style |= SemiBold
	case "Bold", "Negrita", "Gras", "Bol":
		style |= Bold
	case "ExtraBold", "Extra Bold":
		style |= ExtraBold
	case "Black", "Heavy":
		style |= Black
	default:
		style = UnknownStyle
	}
	return style
}

// Weight returns the font weight (Regular, Bold, ...)
func (style Style) Weight() Style {
	return style & 0xFF
}

// Italic returns true if italic.
func (style Style) Italic() bool {
	return style&Italic != 0
}

func (style Style) String() string {
	var s string
	switch style.Weight() {
	case Thin:
		s = "Thin"
	case ExtraLight:
		s = "ExtraLight"
	case Light:
		s = "Light"
	case Regular:
		s = "Regular"
	case Medium:
		s = "Medium"
	case SemiBold:
		s = "SemiBold"
	case Bold:
		s = "Bold"
	case ExtraBold:
		s = "ExtraBold"
	case Black:
		s = "Black"
	default:
		return "UnknownStyle"
	}
	if style.Italic() {
		s += " Italic"
	}
	return s
}

type FontMetadata struct {
	Filename string
	Index    int
	Family   string
	Aliases  []string
	Style
	// FaceNames are full and PostScript names that identify a specific face,
	// rather than a family whose requested style still needs matching.
	FaceNames []string
}

func (metadata FontMetadata) String() string {
	return fmt.Sprintf("%s (%v): %s", metadata.Family, metadata.Style, metadata.Filename)
}

type SystemFonts struct {
	Version   int
	Generics  map[string][]string
	Fonts     map[string]map[Style]*FontMetadata
	firstName string
	lookup    func(string) *SystemFonts
}

// SystemFontIndexVersion changes when persisted discovery metadata needs a rescan.
const SystemFontIndexVersion = 1

func LoadSystemFonts(filename string) (*SystemFonts, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fonts := &SystemFonts{}
	if err = gob.NewDecoder(f).Decode(fonts); err != nil {
		return nil, err
	}
	return fonts, nil
}

func (s *SystemFonts) Save(filename string) error {
	f, err := os.Create(filename)
	if err != nil {
		return err
	}
	if err = gob.NewEncoder(f).Encode(s); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (s *SystemFonts) Add(metadata FontMetadata) {
	s.addFace(metadata, false)
}

func (s *SystemFonts) addFace(metadata FontMetadata, shareAliases bool) {
	// 默认查询索引中，同一字体面的各个名称可共享只有一个样式的只读表。
	// 新增第二种样式时单独建表，避免将该样式泄漏给其他别名。
	var single map[Style]*FontMetadata
	add := func(key string) {
		styles := s.Fonts[key]
		previous := styles[metadata.Style]
		if previous != nil && (isFontCollection(metadata.Filename) && !isFontCollection(previous.Filename) ||
			metadata.Filename == previous.Filename && previous.Index < metadata.Index) {
			return
		}
		if len(styles) == 0 || len(styles) == 1 && previous != nil {
			if single == nil || !shareAliases {
				single = map[Style]*FontMetadata{metadata.Style: &metadata}
			}
			s.Fonts[key] = single
			return
		}
		if len(styles) == 1 {
			styles = maps.Clone(styles)
			s.Fonts[key] = styles
		}
		styles[metadata.Style] = &metadata
	}
	addName := func(name string) {
		if name == "" {
			return
		}
		add(name)
		if lower := strings.ToLower(name); lower != name {
			add(lower)
		}
	}
	addName(metadata.Family)
	for _, alias := range metadata.Aliases {
		if alias != metadata.Family {
			addName(alias)
		}
	}
}

func isFontCollection(path string) bool {
	ext := filepath.Ext(path)
	return strings.EqualFold(ext, ".ttc") || strings.EqualFold(ext, ".otc")
}

func (s *SystemFonts) Match(name string, style Style) (FontMetadata, bool) {
	if s.lookup != nil && name != s.firstName {
		return s.lookup(name).Match(name, style)
	}
	// expand generic font names
	families := strings.Split(name, ",")
	for i := 0; i < len(families); i++ {
		families[i] = strings.TrimSpace(families[i])
		if names, ok := s.Generics[families[i]]; ok {
			families = append(families[:i], append(names, families[i+1:]...)...)
			i += len(names) - 1
		}
	}

	// find the first font name that exists
	var metadatas map[Style]*FontMetadata
	for _, family := range families {
		metadatas, _ = s.Fonts[family]
		if metadatas == nil {
			metadatas = s.Fonts[strings.ToLower(family)]
		}
		if metadatas != nil {
			break
		}
	}
	if metadatas == nil {
		return FontMetadata{}, false
	}

	// exact style match
	if metadata, ok := metadatas[style]; ok {
		return *metadata, true
	}

	styles := []Style{}
	weight := style.Weight()
	if weight == Regular {
		styles = append(styles, Medium)
	} else if weight == Medium {
		styles = append(styles, Regular)
	}
	if weight == SemiBold || weight == Bold || weight == ExtraBold || weight == Black {
		for s := weight + 1; s <= Black; s++ {
			styles = append(styles, s)
		}
		for s := weight - 1; Thin <= s; s-- {
			styles = append(styles, s)
		}
	} else {
		for s := weight - 1; Thin <= s; s-- {
			styles = append(styles, s)
		}
		for s := weight + 1; s <= Black; s++ {
			styles = append(styles, s)
		}
	}

	for _, s := range styles {
		if metadata, ok := metadatas[style&Italic|s]; ok {
			return *metadata, true
		}
	}
	for _, metadata := range metadatas {
		for _, requested := range families {
			for _, faceName := range metadata.FaceNames {
				if strings.EqualFold(faceName, requested) {
					return *metadata, true
				}
			}
		}
	}
	return FontMetadata{}, false
}

func (s *SystemFonts) String() string {
	sb := &strings.Builder{}

	fmt.Fprintf(sb, "Generic font families:")
	generics := make([]string, 0, len(s.Generics))
	for generic := range s.Generics {
		generics = append(generics, generic)
	}
	sort.Strings(generics)
	for _, generic := range generics {
		fmt.Fprintf(sb, "\n  %s:", generic)
		for i, family := range s.Generics[generic] {
			if i != 0 {
				fmt.Fprintf(sb, ",")
			}
			fmt.Fprintf(sb, " %s", family)
		}
	}

	fmt.Fprintf(sb, "\n\nFont family styles:")
	families := make([]string, 0, len(s.Fonts))
	for family := range s.Fonts {
		families = append(families, family)
	}
	sort.Strings(families)
	for _, family := range families {
		fmt.Fprintf(sb, "\n  %s:", family)
		styles := make([]Style, 0, len(s.Fonts[family]))
		for style := range s.Fonts[family] {
			styles = append(styles, style)
		}
		sort.SliceStable(styles, func(i, j int) bool {
			return styles[i] < styles[j]
		})
		for i, style := range styles {
			if i != 0 {
				fmt.Fprintf(sb, ",")
			}
			fmt.Fprintf(sb, " %v", style)
		}
	}
	fmt.Fprintf(sb, "\n")
	return sb.String()
}

const systemFontScanBatchSize = 64

// addSystemFontBatch 并行读取字体元数据，再按遍历顺序合并同名字体。
// 这样不会因读取完成顺序不同而改变独立字体、集合字体和字体面的选择。
func addSystemFontBatch(fonts *SystemFonts, paths []string, cache *fontScanCache) {
	results := make([]fontFileRecord, len(paths))
	readFont := func(i int) {
		if cache != nil {
			if info, err := os.Stat(paths[i]); err == nil {
				record := fontFileRecord{Size: info.Size(), Modified: info.ModTime().UnixNano()}
				if old, ok := cache.previous[paths[i]]; ok && old.Size == record.Size && old.Modified == record.Modified {
					results[i] = old
					return
				}
				results[i] = record
			}
		}
		f, err := os.Open(paths[i])
		if err != nil {
			return
		}
		metadata, err := ReadFontMetadata(f)
		_ = f.Close()
		if err == nil {
			results[i].Faces = metadata
		}
	}

	workers := min(4, runtime.GOMAXPROCS(0), len(paths))
	if workers <= 1 {
		for i := range paths {
			readFont(i)
		}
	} else {
		var group sync.WaitGroup
		jobs := make(chan int, len(paths))
		for range workers {
			group.Go(func() {
				for i := range jobs {
					readFont(i)
				}
			})
		}
		for i := range paths {
			jobs <- i
		}
		close(jobs)
		group.Wait()
	}
	for i, record := range results {
		if cache != nil && len(record.Faces) > 0 && record.Size > 0 {
			cache.current[paths[i]] = record
		}
		for _, metadata := range record.Faces {
			metadata.Filename = paths[i]
			if cache != nil && cache.lowerName != "" {
				cache.faces = append(cache.faces, metadata)
				if !matchesFamily(metadata, cache.lowerName) {
					continue
				}
			}
			fonts.addFace(metadata, cache != nil)
		}
	}
}

func FindSystemFonts(dirs []string) (*SystemFonts, error) {
	return scanSystemFonts(dirs, nil)
}

func scanSystemFonts(dirs []string, cache *fontScanCache) (*SystemFonts, error) {
	// 用上次扫描的字体族及别名数估算匹配表容量，减少重建索引时的扩容。
	names := 0
	if cache != nil && cache.lowerName == "" {
		for _, record := range cache.previous {
			for _, face := range record.Faces {
				names += 1 + len(face.Aliases)
			}
		}
	}
	fonts := &SystemFonts{
		Version: SystemFontIndexVersion,
		Fonts:   make(map[string]map[Style]*FontMetadata, names),
	}
	walkedDirs := map[string]bool{}
	walkDir := func(dir string) error {
		paths := make([]string, 0, systemFontScanBatchSize)
		flush := func() {
			if len(paths) != 0 {
				addSystemFontBatch(fonts, paths, cache)
				paths = paths[:0]
			}
		}
		err := fs.WalkDir(os.DirFS(dir), ".", func(path string, d fs.DirEntry, err error) error {
			path = filepath.Join(dir, path)
			if err != nil {
				return err
			} else if d.IsDir() {
				if walkedDirs[path] {
					return filepath.SkipDir
				}
				walkedDirs[path] = true
				return nil
			} else if !d.Type().IsRegular() {
				return nil
			}

			switch strings.ToLower(filepath.Ext(path)) {
			case ".ttf", ".otf", ".ttc", ".otc":
				paths = append(paths, path)
				if len(paths) == cap(paths) {
					flush()
				}
			}
			return nil
		})
		flush()
		return err
	}

	var Err error
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err != nil {
			if !os.IsNotExist(err) && Err == nil {
				Err = err
			}
			continue
		}
		if !info.IsDir() {
			continue
		}

		if err := walkDir(dir); err != nil && Err == nil {
			Err = err
		}
	}
	if Err != nil {
		return nil, Err
	}
	fonts.Generics = DefaultGenericFonts()
	return fonts, nil
}

// 首次查询只筛选候选；仍由 addFace 处理名称大小写、别名及文件优先级。
func matchesFamily(face FontMetadata, lower string) bool {
	if matchesLowerName(face.Family, lower) {
		return true
	}
	for _, alias := range face.Aliases {
		if matchesLowerName(alias, lower) {
			return true
		}
	}
	return false
}

// 对齐 addFace 的 strings.ToLower，首个不同字符即可排除，无需分配整个别名。
func matchesLowerName(name, lower string) bool {
	for _, r := range name {
		want, n := utf8.DecodeRuneInString(lower)
		if n == 0 || unicode.ToLower(r) != want {
			return false
		}
		lower = lower[n:]
	}
	return lower == ""
}

func read(r io.Reader, length int) ([]byte, error) {
	b := make([]byte, length) // TODO: reuse
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

func u16(b []byte) uint16 {
	return (uint16(b[0]) << 8) + uint16(b[1])
}

func u32(b []byte) uint32 {
	return (uint32(b[0]) << 24) + (uint32(b[1]) << 16) + (uint32(b[2]) << 8) + uint32(b[3])
}

func getSFNTMetadata(r io.ReadSeeker) (FontMetadata, error) {
	return readSFNTMetadataAt(r, 0)
}
