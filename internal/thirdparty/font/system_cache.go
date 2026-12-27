package font

import (
	"encoding/gob"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

type fontFileRecord struct {
	Size, Modified int64
	Faces          []FontMetadata
}

type fontScanCache struct {
	previous, current map[string]fontFileRecord
	lowerName         string
	faces             []FontMetadata
}

type fontFileIndex struct {
	Version int
	Files   map[string]fontFileRecord
}

// DefaultSystemFonts 在首次系统字体查找时复用当前用户的字体元数据。
func DefaultSystemFonts() (*SystemFonts, error) {
	return SystemFontsForLookup("")
}

// SystemFontsForLookup 仅供 Match 使用。少量字体按名称建立索引，
// 多字体查询时再按原始扫描顺序补全，不重复访问文件系统。
func SystemFontsForLookup(name string) (*SystemFonts, error) {
	dirs := DefaultFontDirs()
	if runtime.GOARCH == "wasm" {
		return FindSystemFonts(dirs)
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return FindSystemFonts(dirs)
	}
	return cachedLookup(dirs, filepath.Join(root, "zc310", "ofd", "fonts.gob"), name)
}

// 每个进程按当前目录顺序重建匹配表，确保新增、删除和重名字体的优先级正确。
func cachedSystemFonts(dirs []string, path string) (*SystemFonts, error) {
	return cachedLookup(dirs, path, "")
}

func singleFamilyKey(name string, generics map[string][]string) string {
	if name == "" || strings.Contains(name, ",") || strings.TrimSpace(name) != name || generics[name] != nil {
		return ""
	}
	return strings.ToLower(name)
}

func cachedLookup(dirs []string, path, name string) (*SystemFonts, error) {
	var cache fontScanCache
	if name != "" {
		cache.lowerName = singleFamilyKey(name, DefaultGenericFonts())
	}
	if f, err := os.Open(path); err == nil {
		var index fontFileIndex
		if gob.NewDecoder(f).Decode(&index) == nil && index.Version == SystemFontIndexVersion {
			cache.previous = index.Files
		}
		_ = f.Close()
	}
	cache.current = make(map[string]fontFileRecord, len(cache.previous))
	if cache.lowerName != "" {
		cache.faces = make([]FontMetadata, 0, len(cache.previous))
	}
	fonts, err := scanSystemFonts(dirs, &cache)
	if fonts != nil && cache.lowerName != "" {
		// 只保留有序字体面，不捕获本次扫描的两份文件索引。
		fonts.firstName = name
		fonts.lookup = additionalFontLookup(cache.faces)
	}
	if err == nil && !maps.EqualFunc(cache.previous, cache.current, func(a, b fontFileRecord) bool {
		return a.Size == b.Size && a.Modified == b.Modified
	}) {
		saveFontIndex(path, fontFileIndex{Version: SystemFontIndexVersion, Files: cache.current})
	}
	return fonts, err
}

// 常见票据仅用少数几个字体。首次名称以外最多再扫描三次内存中的元数据，
// 避免大量不同名称（包括未命中）反复线性扫描。已发布的索引保持只读。
func additionalFontLookup(faces []FontMetadata) func(string) *SystemFonts {
	var mu sync.Mutex
	var all *SystemFonts
	partial := make(map[string]*SystemFonts)
	generics := DefaultGenericFonts()
	return func(name string) *SystemFonts {
		mu.Lock()
		defer mu.Unlock()
		if all != nil {
			return all
		}
		if hit := partial[name]; hit != nil {
			return hit
		}
		lower := ""
		if len(partial) < 3 {
			lower = singleFamilyKey(name, generics)
		}
		capacity := 0
		if lower == "" {
			capacity = len(faces)
		}
		index := &SystemFonts{Version: SystemFontIndexVersion, Fonts: make(map[string]map[Style]*FontMetadata, capacity), Generics: generics}
		for _, face := range faces {
			if lower == "" || matchesFamily(face, lower) {
				index.addFace(face, true)
			}
		}
		if lower == "" {
			all, faces, partial = index, nil, nil
		} else {
			partial[name] = index
		}
		return index
	}
}

// 同目录临时文件关闭后再替换，多进程不会读到写了一半的索引。写入失败仍可用内存结果。
func saveFontIndex(path string, index fontFileIndex) {
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, "fonts-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	err = gob.NewEncoder(f).Encode(index)
	if closeErr := f.Close(); err == nil && closeErr == nil {
		_ = os.Rename(f.Name(), path)
	}
}
