package font

import (
	"encoding/gob"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func TestSharedFontAliasesKeepIndependentStylesAndFilePriority(t *testing.T) {
	fonts := &SystemFonts{Fonts: make(map[string]map[Style]*FontMetadata)}
	fonts.addFace(FontMetadata{Family: "Demo", Aliases: []string{"示例", "Demo-Regular"}, Filename: "base.ttc", Style: Regular}, true)
	fonts.addFace(FontMetadata{Family: "Demo", Filename: "bold.ttf", Style: Bold}, true)
	fonts.Add(FontMetadata{Family: "示例", Filename: "other.ttf", Style: Regular})
	fonts.addFace(FontMetadata{Family: "示例", Filename: "later.ttc", Style: Regular}, true)
	for name, want := range map[string]string{
		"Demo": "bold.ttf", "demo": "bold.ttf", "Demo-Regular": "base.ttc", "示例": "other.ttf",
	} {
		if got, ok := fonts.Match(name, Bold); !ok || got.Filename != want {
			t.Errorf("%s 请求粗体得到 %q，期望 %q", name, got.Filename, want)
		}
	}
}

func TestFirstFontLookupMatchesFullIndexAndKeepsScanOrder(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(t.TempDir(), "fonts.gob")
	for file, data := range map[string][]byte{"a.ttf": goregular.TTF, "b.ttf": gobold.TTF, "c.ttf": goregular.TTF} {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	dirs := []string{dir}
	all, err := cachedSystemFonts(dirs, index)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Go", "GO", "Go-Bold", "未安装", "serif", "Missing, Go"} {
		first, err := cachedLookup(dirs, index, name)
		if err != nil {
			t.Fatal(err)
		}
		if name == "未安装" && (len(first.Fonts) != 0 || first.lookup == nil) {
			t.Fatal("首次查询不应建立无关字体的索引")
		}
		for _, query := range []string{name, "Go", "Go-Bold", "Go Regular", "Missing, Go", name} {
			for _, style := range []Style{Regular, Bold} {
				got, ok := first.Match(query, style)
				want, found := all.Match(query, style)
				if ok != found || !reflect.DeepEqual(got, want) {
					t.Fatalf("首次 %q，查询 %q 样式 %v：得到 %+v，期望 %+v", name, query, style, got, want)
				}
			}
		}
	}
}

func TestAdditionalLookupReusesNamesAndBoundsMisses(t *testing.T) {
	lookup := additionalFontLookup([]FontMetadata{
		{Family: "KaiTi", Aliases: []string{"楷体"}, Style: Regular, Filename: "kai.ttf"},
		{Family: "SimSun", Aliases: []string{"宋体"}, Style: Regular, Filename: "song.ttf"},
	})
	first := lookup("楷体")
	if first != lookup("楷体") || first.Fonts["宋体"] != nil || first.Fonts["楷体"][Regular] == nil {
		t.Fatal("应只构建并复用所查字体的索引")
	}
	lookup("missing1")
	lookup("missing2")
	all := lookup("missing3")
	if all != lookup("宋体") || all.Fonts["宋体"][Regular] == nil || all.Fonts["楷体"][Regular] == nil {
		t.Fatal("多次未命中后应复用完整索引")
	}
	for _, name := range []string{"Courier New", "楷体", "İTest", "Kelvin", "Σσς"} {
		if !matchesLowerName(name, strings.ToLower(name)) || matchesLowerName(name, strings.ToLower(name)+"x") {
			t.Fatalf("别名 %q 与完整索引的小写规则不一致", name)
		}
	}
}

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

// 就地覆盖字体文件不改变目录 mtime，仍必须通过文件 stat 发现。
func TestCachedSystemFontsDetectsInPlaceChangeWithoutDirChange(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(t.TempDir(), "ofd", "fonts.gob")
	path := filepath.Join(dir, "font.ttf")
	if err := os.WriteFile(path, goregular.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := cachedSystemFonts([]string{dir}, index); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, gobold.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !before.ModTime().Equal(after.ModTime()) {
		t.Skip("文件系统更新了目录 mtime，无法构造目录时间未变化的场景")
	}

	want, err := FindSystemFonts([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	got, err := cachedSystemFonts([]string{dir}, index)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("就地替换字体未被发现，错误 %v", err)
	}
}

// 子目录内容变化不改变根目录 mtime，仍要递归检查子目录。
func TestCachedSystemFontsDetectsSubdirChanges(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(t.TempDir(), "ofd", "fonts.gob")
	first := filepath.Join(sub, "first.ttf")
	if err := os.WriteFile(first, goregular.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		want, err := FindSystemFonts([]string{root})
		if err != nil {
			t.Fatal(err)
		}
		got, err := cachedSystemFonts([]string{root}, index)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("子目录变化未被发现，错误 %v", err)
		}
	}
	check()
	rootBefore, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(sub, "second.ttf")
	if err := os.WriteFile(second, gobold.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	rootAfter, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	if !rootBefore.ModTime().Equal(rootAfter.ModTime()) {
		t.Skip("文件系统更新了根目录 mtime，无法构造根目录时间未变化的场景")
	}
	check()
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestCachedSystemFontsDetectsChangesWithRestoredDirectoryTime(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(t.TempDir(), "fonts.gob")
	path := filepath.Join(dir, "font.ttf")
	check := func() {
		t.Helper()
		want, err := FindSystemFonts([]string{dir})
		if err != nil {
			t.Fatal(err)
		}
		got, err := cachedSystemFonts([]string{dir}, index)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("目录时间恢复后缓存与实际字体不一致，错误 %v", err)
		}
	}
	check()
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, goregular.TTF, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	check()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	check()
}
