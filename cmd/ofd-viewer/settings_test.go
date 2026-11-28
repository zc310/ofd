package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSettingsRoundTripAndMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "settings.json")
	initial, err := loadSettings(path)
	if err != nil || initial.Fit != "width" || !initial.Continuous || initial.DoublePage || len(initial.Recent) != 0 || initial.HidePageControls {
		t.Fatalf("缺省偏好错误: %v %v", initial, err)
	}
	want := viewerSettings{Fit: "page", Recent: []string{filepath.Join(t.TempDir(), "文档.ofd")}, Thumbnails: true, Continuous: true, DoublePage: true, HidePageControls: true,
		Navigation: true, NavigationTab: "bookmarks", Background: "custom", BackgroundCustom: "#12345680",
		WindowWidth: 1000, WindowHeight: 700, WindowMaximized: true}
	if err := saveSettings(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := loadSettings(path)
	if err != nil || got.Fit != want.Fit || got.Thumbnails != want.Thumbnails || got.Continuous != want.Continuous || got.DoublePage != want.DoublePage || got.HidePageControls != want.HidePageControls ||
		got.WindowWidth != want.WindowWidth || got.WindowHeight != want.WindowHeight || got.WindowMaximized != want.WindowMaximized ||
		got.Navigation != want.Navigation || got.NavigationTab != want.NavigationTab || got.Background != want.Background || got.BackgroundCustom != want.BackgroundCustom || !slices.Equal(got.Recent, want.Recent) {
		t.Fatalf("偏好往返错误: got=%v err=%v", got, err)
	}
	var v viewer
	v.applySettings(got)
	if v.viewport.mode != fitWhole || !v.continuous.enabled || !v.continuous.double || !v.hidePageControls ||
		v.background != want.Background || v.backgroundCustom != want.BackgroundCustom {
		t.Fatalf("阅读偏好未恢复到视图: %+v", v)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("最近文件路径应仅用户可读: %v", info.Mode())
	}
}

func TestSettingsDiscardInvalidWindowDimensions(t *testing.T) {
	for _, data := range []string{
		`{}`,
		`{"window_width":900}`,
		`{"window_width":-1,"window_height":700}`,
		`{"window_width":1e9,"window_height":700}`,
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		settings, err := loadSettings(path)
		if err != nil || settings.WindowWidth != 0 || settings.WindowHeight != 0 {
			t.Fatalf("无效窗口尺寸未清理：%+v / %v", settings, err)
		}
	}
}

func TestSettingsPreserveExplicitSinglePageAndDefaultMissingFields(t *testing.T) {
	for _, tc := range []struct {
		data       string
		continuous bool
		fit        string
	}{
		{`{"continuous":false,"fit":"page"}`, false, "page"},
		{`{}`, true, "width"},
	} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(tc.data), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := loadSettings(path)
		if err != nil || got.Continuous != tc.continuous || got.Fit != tc.fit {
			t.Fatalf("配置 %s 恢复错误: %+v %v", tc.data, got, err)
		}
		var v viewer
		v.applySettings(got)
		if v.continuous.enabled != tc.continuous || (v.viewport.mode == fitWidth) != (tc.fit == "width") {
			t.Fatalf("配置 %s 未应用到视图", tc.data)
		}
	}
}

func TestNavigationSettingsDefaultToClosedOutlinesAndNormalizeUnknownTab(t *testing.T) {
	for _, data := range []string{`{"fit":"width"}`, `{"navigation_tab":"unknown"}`} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		settings, err := loadSettings(path)
		if err != nil || settings.Navigation || settings.NavigationTab != "outlines" {
			t.Fatalf("旧配置或未知标签应回退为关闭的目录侧栏: %+v / %v", settings, err)
		}
	}
}

func TestOldSettingsKeepPageControlsVisible(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"fit":"width"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(path)
	if err != nil || settings.HidePageControls {
		t.Fatalf("旧偏好应默认显示页码栏: %v %v", settings, err)
	}
}

func TestRecentFilesDeduplicatedAndBounded(t *testing.T) {
	var recent []string
	for i := range 12 {
		recent = rememberRecent(recent, filepath.Join(t.TempDir(), strings.Repeat("x", i+1)+".ofd"))
	}
	if len(recent) != maxRecentFiles {
		t.Fatalf("最近文件数量 = %d", len(recent))
	}
	revisit := recent[5]
	recent = rememberRecent(recent, revisit)
	if len(recent) != maxRecentFiles || recent[0] != revisit || slices.Contains(recent[1:], revisit) {
		t.Fatalf("重复打开未提升到顶部: %v", recent)
	}
	if got := rememberRecent(recent, strings.Repeat("x", 5000)); !slices.Equal(got, recent) {
		t.Fatal("过长路径不应写入偏好")
	}
}

func TestCorruptAndOversizedSettingsAreNotOverwritten(t *testing.T) {
	for _, data := range []string{"{broken", strings.Repeat("x", maxSettingsSize+1)} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadSettings(path); err == nil {
			t.Fatal("损坏或过大的偏好应返回错误")
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != data {
			t.Fatal("读取失败不应改写偏好")
		}
	}
}
