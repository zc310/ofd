package main

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

type displayReplayCounter struct {
	pageScene

	replays int
}

func (s *displayReplayCounter) RenderTo(renderer canvas.Renderer) {
	s.replays++
	s.pageScene.RenderTo(renderer)
}

// 两种印章在后台准备矢量裁剪，缩放不能触发重新记录或整页合成。
func TestSealDisplayReusesRecordingAcrossZoomAndCachedPages(t *testing.T) {
	for _, fixture := range []string{"zsbk.ofd", "999.ofd"} {
		t.Run(fixture, func(t *testing.T) {
			model, err := openDocument(filepath.Join("../../testdata/ofdrw", fixture))
			if errors.Is(err, os.ErrNotExist) {
				t.Skipf("缺少样例：%v", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer model.close()
			first := model.scene
			for index := range min(2, len(model.pages)) {
				scene, err := model.sceneAt(index)
				if err != nil {
					t.Fatal(err)
				}
				counted := &displayReplayCounter{pageScene: scene}
				var recording sceneRecording
				var ops op.Ops
				gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(1200, 900))}
				recording.draw(gtx, counted, 4)
				for _, scale := range []float32{5, 3, 6, 2, 4} {
					ops.Reset()
					if !recording.drawCached(gtx, counted, scale) {
						t.Fatalf("第 %d 页缩放后无法复用印章显示记录", index+1)
					}
					recording.draw(gtx, counted, scale)
				}
				if counted.replays != 1 || recording.nativeLinear {
					t.Fatalf("第 %d 页缩放重复生成显示记录：replays=%d", index+1, counted.replays)
				}
			}
			if _, cached := model.scenes.Get(0); cached {
				again, err := model.sceneAt(0)
				if err != nil || again != first {
					t.Fatalf("缓存页被重新准备：%v", err)
				}
			}
			if model.scenes.Weight() <= 0 || model.scenes.Weight() > pageSceneCacheBytes {
				t.Fatalf("矢量显示记录未按页面缓存预算计费：%d", model.scenes.Weight())
			}
		})
	}
}

// 只测页面已加载后的首次操作记录和缩放，区分后台准备与事件线程的耗时。
func BenchmarkZsbkViewerRecording(b *testing.B) {
	model, err := openDocument(filepath.Join("../../testdata/ofdrw", "zsbk.ofd"))
	if errors.Is(err, os.ErrNotExist) {
		b.Skipf("缺少样例：%v", err)
	}
	if err != nil {
		b.Fatal(err)
	}
	defer model.close()
	for _, name := range []string{"first", "zoom"} {
		b.Run(name, func(b *testing.B) {
			var ops op.Ops
			var recording sceneRecording
			gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(1200, 900))}
			recording.draw(gtx, model.scene, 4)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				ops.Reset()
				if name == "first" {
					recording.clear()
				}
				recording.draw(gtx, model.scene, 4+float32(i%2))
			}
		})
	}
}
