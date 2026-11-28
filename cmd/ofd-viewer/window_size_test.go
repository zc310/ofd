package main

import (
	"image"
	"math"
	"testing"

	"gioui.org/app"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

func TestWindowGeometryRestoresLogicalSizeAndMaximizedState(t *testing.T) {
	if !rememberWindowGeometry() {
		t.Skip("仅桌面平台保存窗口尺寸")
	}
	settings := defaultViewerSettings()
	if !recordWindowGeometry(&settings, app.Windowed, image.Pt(1500, 1050), unit.Metric{PxPerDp: 1.5}) {
		t.Fatal("调整后的窗口尺寸未记录")
	}
	if settings.WindowWidth != 1000 || settings.WindowHeight != 700 {
		t.Fatalf("窗口尺寸未按逻辑像素保存：%+v", settings)
	}
	if recordWindowGeometry(&settings, app.Windowed, image.Pt(1500, 1050), unit.Metric{PxPerDp: 1.5}) {
		t.Fatal("相同窗口尺寸不应重复标记变更")
	}
	if !recordWindowGeometry(&settings, app.Maximized, image.Pt(1920, 1080), unit.Metric{PxPerDp: 1}) {
		t.Fatal("最大化状态未记录")
	}
	for _, mode := range []app.WindowMode{app.Minimized, app.Fullscreen} {
		if recordWindowGeometry(&settings, mode, image.Pt(3840, 2160), unit.Metric{PxPerDp: 1}) {
			t.Fatal("最小化或全屏不应改变恢复状态")
		}
	}
	var config app.Config
	for _, option := range initialWindowOptions(continuousTestTheme(), settings) {
		option(unit.Metric{PxPerDp: 2}, &config)
	}
	if config.Size != image.Pt(2000, 1400) || config.Mode != app.Windowed {
		t.Fatalf("下次启动未先在新缩放比例下建立普通尺寸：%+v", config)
	}
	if recordWindowGeometry(&settings, app.Windowed, image.Point{}, unit.Metric{}) {
		t.Fatal("无效尺寸不能覆盖记录")
	}
	if !recordWindowGeometry(&settings, app.Windowed, image.Pt(900, 650), unit.Metric{}) || settings.WindowMaximized {
		t.Fatal("恢复普通窗口后未清除最大化状态")
	}
}

// 模拟当前 Gio Wayland 后端的关键行为：最大化从旧配置保存还原尺寸，
// 同一次 Configure 的 Size 只在 Windowed 分支应用。
func TestStartupMaximizeWaitsForWindowSizeBeforeRestore(t *testing.T) {
	if !rememberWindowGeometry() {
		t.Skip("仅桌面平台恢复最大化")
	}
	for _, settings := range []viewerSettings{
		{WindowWidth: 1000, WindowHeight: 700, WindowMaximized: true},
		{WindowMaximized: true},
	} {
		var config app.Config
		var restoreSize image.Point
		calls := 0
		metric := unit.Metric{PxPerDp: 2}
		configure := func(options ...app.Option) {
			calls++
			previousSize := config.Size
			next := config
			for _, option := range options {
				option(metric, &next)
			}
			switch next.Mode {
			case app.Maximized:
				restoreSize = config.Size
				config.Mode = app.Maximized
				config.Size = image.Pt(3840, 2160)
			case app.Windowed:
				if config.Mode == app.Maximized {
					config.Size = restoreSize
				}
				if next.Size != previousSize {
					config.Size = next.Size
				}
				config.Mode = app.Windowed
			case app.Fullscreen, app.Minimized:
				t.Fatal("启动恢复不应进入全屏或最小化")
			}
		}
		startup := windowStartup{maximize: settings.WindowMaximized}
		configure(initialWindowOptions(continuousTestTheme(), settings)...)
		normalSize := config.Size
		if config.Mode != app.Windowed || normalSize.X <= 0 || normalSize.Y <= 0 {
			t.Fatalf("首帧前未建立普通窗口：%+v", config)
		}
		startup.afterFrame(image.Point{}, configure)
		if calls != 1 || !startup.maximize {
			t.Fatal("无效帧不能提前恢复最大化")
		}
		startup.afterFrame(normalSize, configure)
		if config.Mode != app.Maximized || restoreSize != normalSize || startup.maximize {
			t.Fatalf("首帧后未保留还原尺寸并最大化：config=%+v restore=%v", config, restoreSize)
		}
		startup.afterFrame(config.Size, configure)
		if calls != 2 {
			t.Fatal("后续帧不能重复发送最大化")
		}
		configure(app.Windowed.Option())
		if config.Size != normalSize || config.Mode != app.Windowed {
			t.Fatalf("点击还原后得到无效尺寸：%+v", config)
		}
	}
}

func TestInitialWindowSizeFallsBackForMissingOrInvalidSettings(t *testing.T) {
	th := continuousTestTheme()
	width, height := defaultWindowSize(th)
	for _, settings := range []viewerSettings{
		{},
		{WindowWidth: 900},
		{WindowWidth: -1, WindowHeight: 600},
		{WindowWidth: 1e9, WindowHeight: 1e9},
	} {
		var config app.Config
		for _, option := range initialWindowOptions(th, settings) {
			option(unit.Metric{PxPerDp: 1}, &config)
		}
		if config.Size != image.Pt(int(width), int(height)) {
			t.Fatalf("无效或缺失尺寸未回退默认窗口：%+v", config)
		}
	}
}

func TestDefaultWindowReadingAreaFitsA4(t *testing.T) {
	th := continuousTestTheme()
	width, height := defaultWindowSize(th)
	if width != 700 || height <= width {
		t.Fatalf("启动窗口尺寸异常: %v × %v", width, height)
	}
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(int(width), int(height))), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	v := viewer{scene: &countedScene{Canvas: canvas.New(210, 297)}, total: 1}
	v.layout(gtx, th)
	viewport := v.viewport.viewport
	wantHeight := float64(viewport.X) * 297 / 210
	if math.Abs(float64(viewport.Y)-wantHeight) > 1.1 {
		t.Fatalf("阅读区应为 A4 比例: viewport=%v wantHeight=%.2f", viewport, wantHeight)
	}
}

func TestDefaultSizeTracksActualToolbarHeight(t *testing.T) {
	th := continuousTestTheme()
	_, height := defaultWindowSize(th)
	th.TextSize *= 1.5
	_, largeHeight := defaultWindowSize(th)
	if largeHeight <= height {
		t.Fatalf("较大字号应计入工具栏和状态栏: normal=%v large=%v", height, largeHeight)
	}
}
