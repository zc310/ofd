package font

import (
	"encoding/gob"
	"maps"
	"os"
	"path/filepath"
	"runtime"
)

type fontFileRecord struct {
	Size, Modified int64
	Faces          []FontMetadata
}

type fontScanCache struct {
	previous, current map[string]fontFileRecord
}

type fontFileIndex struct {
	Version int
	Files   map[string]fontFileRecord
}

// DefaultSystemFonts 在首次系统字体查找时复用当前用户的字体元数据。
func DefaultSystemFonts() (*SystemFonts, error) {
	dirs := DefaultFontDirs()
	if runtime.GOARCH == "wasm" {
		return FindSystemFonts(dirs)
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return FindSystemFonts(dirs)
	}
	return cachedSystemFonts(dirs, filepath.Join(root, "zc310", "ofd", "fonts.gob"))
}

// 每个进程按当前目录顺序重建匹配表，确保新增、删除和重名字体的优先级正确。
func cachedSystemFonts(dirs []string, path string) (*SystemFonts, error) {
	var cache fontScanCache
	if f, err := os.Open(path); err == nil {
		var index fontFileIndex
		if gob.NewDecoder(f).Decode(&index) == nil && index.Version == SystemFontIndexVersion {
			cache.previous = index.Files
		}
		_ = f.Close()
	}
	cache.current = make(map[string]fontFileRecord, len(cache.previous))
	fonts, err := scanSystemFonts(dirs, &cache)
	if err == nil && !maps.EqualFunc(cache.previous, cache.current, func(a, b fontFileRecord) bool {
		return a.Size == b.Size && a.Modified == b.Modified
	}) {
		saveFontIndex(path, fontFileIndex{Version: SystemFontIndexVersion, Files: cache.current})
	}
	return fonts, err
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
