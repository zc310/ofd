//go:build (linux && !android) || darwin || windows

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func historyTestDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	switch runtime.GOOS {
	case "windows":
		t.Setenv("AppData", dir)
		return filepath.Join(dir, "zc310", "pagediff")
	case "darwin":
		t.Setenv("HOME", dir)
		return filepath.Join(dir, "Library", "Application Support", "zc310", "pagediff")
	default:
		t.Setenv("XDG_DATA_HOME", dir)
		return filepath.Join(dir, "zc310", "pagediff")
	}
}

func TestHistoryDirUsesVendorDirectoryWithLinuxFallback(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("仅验证 Linux 的 XDG 默认目录")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"", "relative-data"} {
		t.Setenv("XDG_DATA_HOME", value)
		dir, err := historyDir()
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(home, ".local", "share", "zc310", "pagediff")
		if dir != want {
			t.Fatalf("XDG_DATA_HOME=%q：历史目录为 %q，预期 %q", value, dir, want)
		}
	}
}

func TestHistoryPersistsAndUpdatesOrderedPairs(t *testing.T) {
	dir := historyTestDir(t)
	first := [2]string{"/a.pdf", "/b.ofd"}
	reverse := [2]string{"/b.ofd", "/a.pdf"}
	now := time.Now().UTC().Truncate(time.Second)
	for _, pair := range [][2]string{first, reverse, first} {
		if err := recordHistory(historyEntry{Paths: pair, Time: now, Options: &historyOptions{Mode: "all", DPI: 144}}); err != nil {
			t.Fatal(err)
		}
		now = now.Add(time.Second)
	}
	entries, err := loadHistory()
	if err != nil || len(entries) != 2 || entries[0].Paths != first || entries[1].Paths != reverse || !entries[0].Time.Equal(now.Add(-time.Second)) {
		t.Fatalf("历史记录不正确：%+v，%v", entries, err)
	}
	info, err := os.Stat(filepath.Join(dir, "history.json"))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("历史文件权限不正确：%v，%v", info, err)
	}
	entries, err = removeHistory(entries[0])
	if err != nil || len(entries) != 1 || entries[0].Paths != reverse {
		t.Fatalf("删除记录失败：%+v，%v", entries, err)
	}
}

func TestHistoryConcurrentUpdatesAndCorruptFile(t *testing.T) {
	dir := historyTestDir(t)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, pair := range [][2]string{{"/a.pdf", "/b.pdf"}, {"/c.pdf", "/d.pdf"}} {
		wg.Go(func() {
			errs <- recordHistory(historyEntry{Paths: pair, Time: time.Now(), Options: &historyOptions{Mode: "all", DPI: 144}})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := loadHistory()
	if err != nil || len(entries) != 2 {
		t.Fatalf("并发记录丢失：%+v，%v", entries, err)
	}
	path := filepath.Join(dir, "history.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := recordHistory(historyEntry{Paths: [2]string{"/e.pdf", "/f.pdf"}, Time: time.Now()}); err == nil {
		t.Fatal("损坏的历史文件不应被覆盖")
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "{" {
		t.Fatalf("损坏的历史文件被覆盖：%q，%v", data, err)
	}
}
