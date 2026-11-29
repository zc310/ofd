package creator

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fontfile "github.com/zc310/ofd/internal/thirdparty/font"
)

// 测试字体优先使用指定文件，再按文件名查找系统字体目录。
func creatorSystemFontPaths(t *testing.T, paths []string, names ...string) []string {
	t.Helper()
	for _, dir := range fontfile.DefaultFontDirs() {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				for _, name := range names {
					if strings.EqualFold(entry.Name(), name) {
						paths = append(paths, path)
						break
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("查找系统字体目录 %q: %v", dir, err)
		}
	}
	return paths
}

func creatorReadTestFont(t *testing.T, paths []string) []byte {
	t.Helper()
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatalf("读取测试字体 %q: %v", path, err)
		}
		t.Logf("测试字体: %s", path)
		return data
	}
	t.Skipf("测试字体不存在，候选路径: %q", paths)
	return nil
}
