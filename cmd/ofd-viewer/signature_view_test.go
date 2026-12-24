package main

import (
	"image"
	"math"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// 页面签章热区按可见边界命中，点击后打开属性浮层；与链接热区使用同一套毫米坐标。
func TestSealHotspotOpensSignaturePopover(t *testing.T) {
	seal := pageSeal{
		Info:  signatureInfo{Scope: 0, ID: "s1", Provider: "测试签章", Method: "1.2.156.10197.1.501", HasDigest: true, DigestValid: true, HasVerification: true, Verified: true},
		Stamp: signatureStamp{ID: "stamp-1", Page: 0, Boundary: signatureBox{X: 17, Y: 18, Width: 8, Height: 3}, VisibleBoundary: signatureBox{X: 17, Y: 18, Width: 8, Height: 3}, HasSeal: true, SealType: "png"},
	}
	scene := newLinkedPageScene(&countedScene{Canvas: canvas.New(210.5, 297.25)}, nil, seal)
	v := viewer{scene: scene, viewScene: scene, total: 2, viewport: pageViewport{mode: fitManual, scale: 3}}
	var router input.Router
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Source: router.Source(), Constraints: layout.Exact(image.Pt(850, 600)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	th := continuousTestTheme()
	frame := func() {
		ops.Reset()
		v.layout(gtx, th)
		router.Frame(&ops)
	}
	frame()
	margin := gtx.Dp(readingMargin)
	point := f32.Pt(float32(margin)+float32(math.Round(float64(v.viewport.offset.X)))+20*3,
		float32(600-margin-v.viewport.viewport.Y)+float32(math.Round(float64(v.viewport.offset.Y)))+19.5*3)
	router.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: point})
	frame()
	if router.Cursor() != pointer.CursorPointer {
		t.Fatalf("签章位置没有显示手形光标: point=%v cursor=%v", point, router.Cursor())
	}
	router.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: point})
	frame()
	router.Queue(pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: point})
	frame()
	frame()
	if !v.sealPopover.open {
		t.Fatal("点击签章没有打开属性浮层")
	}
	if v.sealPopover.seal.key() != seal.key() {
		t.Fatalf("浮层签章 = %+v，期望 %+v", v.sealPopover.seal, seal)
	}
	if v.sealPopover.anchor.Empty() {
		t.Fatal("浮层没有使用签章屏幕位置作为锚点")
	}
}

func TestSealPopoverFrameClampsToWindow(t *testing.T) {
	window := image.Pt(800, 600)
	frame := sealPopoverFrame(window, image.Rect(780, 580, 790, 590), 300, 200)
	if frame.Empty() {
		t.Fatal("弹层位置为空")
	}
	if frame.Min.X < 0 || frame.Min.Y < 0 || frame.Max.X > window.X || frame.Max.Y > window.Y {
		t.Fatalf("弹层超出窗口: %+v", frame)
	}
	if frame.Dx() != 300 || frame.Dy() != 200 {
		t.Fatalf("弹层尺寸 = %v，期望 300x200", frame.Size())
	}
	centered := sealPopoverFrame(window, image.Rectangle{}, 300, 200)
	if centered.Min.X != 250 || centered.Min.Y != 200 {
		t.Fatalf("无锚点时未居中: %+v", centered)
	}
}

func TestSealPreviewLayoutShowsImage(_ *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	v := viewer{sealPreview: sealPreviewState{open: true, title: "印章", image: paint.NewImageOp(img), hasImage: true}}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(800, 600)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	v.layoutSealPreview(gtx, continuousTestAppTheme())
}

func TestSignatureSidebarLayoutBuildsStampRows(t *testing.T) {
	state := signatureState{open: true, data: &documentSignatures{infos: []signatureInfo{{
		Scope: 0, ID: "s1", Provider: "测试签章", Method: "1.2.156.10197.1.501",
		HasDigest: true, DigestValid: true, HasVerification: true, Verified: true,
		Stamps: []signatureStamp{
			{ID: "a", Page: 0, Boundary: signatureBox{X: 10, Y: 10, Width: 20, Height: 20}, VisibleBoundary: signatureBox{X: 10, Y: 10, Width: 20, Height: 20}, HasSeal: true},
			{ID: "b", Page: 1, Boundary: signatureBox{X: 10, Y: 10, Width: 20, Height: 20}, VisibleBoundary: signatureBox{X: 10, Y: 10, Width: 20, Height: 20}},
		},
	}}}}
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(280, 400)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	state.layout(gtx, continuousTestAppTheme(), 0, false)
	if len(state.rows) != 1 {
		t.Fatalf("签章侧栏行数 = %d，期望 1", len(state.rows))
	}
	if len(state.rows[0].stamps) != 2 || len(state.rows[0].seals) != 2 {
		t.Fatalf("签章行按钮未建立: %+v", state.rows[0])
	}
}

func TestSignatureStampPageRequiresValidBounds(t *testing.T) {
	stamp := signatureStamp{Page: 1, Boundary: signatureBox{X: 10, Y: 10, Width: 0, Height: 10}}
	if _, ok := stamp.page(3); ok {
		t.Fatal("无效边界不应允许定位")
	}
	stamp.Boundary = signatureBox{X: 10, Y: 10, Width: 10, Height: 10}
	if page, ok := stamp.page(3); !ok || page != 1 {
		t.Fatalf("有效签章页码 = %d, %v", page, ok)
	}
	if _, ok := stamp.page(1); ok {
		t.Fatal("页码超出范围不应允许定位")
	}
}
