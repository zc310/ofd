package font

import (
	"encoding/gob"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func TestCachedSystemFontsTracksChangesAndRecovers(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(t.TempDir(), "ofd", "fonts.gob")
	first := filepath.Join(dir, "first.ttf")
	second := filepath.Join(dir, "second.ttf")
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(path string) {
		t.Helper()
		want, err := FindSystemFonts([]string{dir})
		if err != nil {
			t.Fatal(err)
		}
		got, err := cachedSystemFonts([]string{dir}, path)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("缓存与直接扫描结果不一致，路径 %s，错误 %v", path, err)
		}
	}
	write(first, goregular.TTF)
	check(index)
	check(index)
	write(first, gobold.TTF)
	write(second, goregular.TTF)
	check(index)
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	check(index)
	write(index, []byte("broken"))
	check(index)
	f, err := os.Open(index)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rebuilt fontFileIndex
	if err := gob.NewDecoder(f).Decode(&rebuilt); err != nil || len(rebuilt.Files) != 1 || len(rebuilt.Files[second].Faces) != 1 {
		t.Fatalf("索引重建失败：%v", err)
	}
	// 普通文件不能作为缓存目录，即使以特权用户运行也能覆盖写入失败。
	check(filepath.Join(second, "fonts.gob"))
}
