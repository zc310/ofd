package compare

import (
	"context"
	"errors"
	"image"
	"image/color"
	"math"
	"reflect"
	"testing"
)

func TestVisualRegionsSeparateDistantChangesAndKeepPixelCounts(t *testing.T) {
	a, b := image.NewRGBA(image.Rect(0, 0, 180, 120)), image.NewRGBA(image.Rect(0, 0, 180, 120))
	for _, box := range []image.Rectangle{image.Rect(10, 10, 16, 16), image.Rect(130, 80, 139, 89)} {
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				b.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
			}
		}
	}
	v, err := compareImages(t.Context(), a, b, Options{DPI: 72, MaxPagePixels: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if v.RegionCount != 2 || len(v.Regions) != 2 || v.ChangedPixels != 36+81 {
		t.Fatalf("错误的区域或像素统计: %+v", v)
	}
	for i, want := range [][4]int{{9, 9, 18, 18}, {129, 78, 141, 90}} {
		if v.Regions[i].Bounds != want {
			t.Fatalf("区域 %d: %v，期望 %v", i, v.Regions[i].Bounds, want)
		}
	}
}

func TestRegionNoiseFilterDoesNotChangeRawVisualResult(t *testing.T) {
	a, b := image.NewRGBA(image.Rect(0, 0, 60, 60)), image.NewRGBA(image.Rect(0, 0, 60, 60))
	b.SetRGBA(5, 5, color.RGBA{A: 255})
	for y := 30; y < 32; y++ {
		for x := 30; x < 32; x++ {
			b.SetRGBA(x, y, color.RGBA{A: 255})
		}
	}
	v, err := compareImages(t.Context(), a, b, Options{DPI: 72, MaxPagePixels: 10000, MinRegionPixels: 2})
	if err != nil {
		t.Fatal(err)
	}
	if v.ChangedPixels != 5 || v.IgnoredRegionPixels != 1 || v.RegionCount != 1 || v.Regions[0].ChangedPixels != 4 {
		t.Fatalf("过滤改变了原始差异或漏掉了有效区域: %+v", v)
	}
}

func TestVisualRegionDetailsAreBoundedAndDeterministic(t *testing.T) {
	g := newRegionGrid(240, 240, 72)
	for y := 0; y < 240; y += 6 {
		for x := 0; x < 240; x += 6 {
			g.add(x, y)
		}
	}
	regions, count, ignored, err := g.regions(t.Context(), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1600 || len(regions) != maxVisualRegions || ignored != 0 {
		t.Fatalf("%d %d %d", count, len(regions), ignored)
	}
	if regions[0].Bounds != [4]int{0, 0, 3, 3} || regions[199].Bounds != [4]int{234, 24, 237, 27} {
		t.Fatal("同大小区域的保留顺序不稳定")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, _, err := g.regions(ctx, 1, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAddedPageAndDifferentPageSizesHaveRegions(t *testing.T) {
	a := image.NewRGBA(image.Rect(0, 0, 10, 10))
	b := image.NewRGBA(image.Rect(0, 0, 20, 10))
	v, err := compareImages(t.Context(), a, b, Options{DPI: 72, MaxPagePixels: 1000})
	if err != nil || v.ChangedPixels != 100 || v.RegionCount != 1 {
		t.Fatalf("%+v %v", v, err)
	}
	v, err = compareImages(t.Context(), nil, b, Options{DPI: 72, MaxPagePixels: 1000})
	if err != nil || v.ChangedPixels != 200 || v.RegionCount != 1 || v.BeforePNG != "" {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestRegionDensityRemovesSparseConnectedBoxAndKeepsDenseStamp(t *testing.T) {
	a, b := image.NewRGBA(image.Rect(0, 0, 240, 200)), image.NewRGBA(image.Rect(0, 0, 240, 200))
	// 黑白边缘差值很大，但对角线连成的外接框仅有 1% 的变化像素。
	for i := range 100 {
		b.SetRGBA(i, i, color.RGBA{A: 255})
	}
	stamp := image.Rect(150, 140, 180, 170)
	for y := stamp.Min.Y; y < stamp.Max.Y; y++ {
		for x := stamp.Min.X; x < stamp.Max.X; x++ {
			b.SetRGBA(x, y, color.RGBA{R: 220, A: 255})
		}
	}
	raw, err := compareImages(t.Context(), a, b, Options{MaxPagePixels: 100000})
	if err != nil {
		t.Fatal(err)
	}
	if raw.RegionCount != 2 {
		t.Fatal("测试样本没有形成独立的稀疏大框和印章")
	}
	for _, minimum := range []int{1, 512} {
		filtered, err := compareImages(t.Context(), a, b, Options{
			MaxPagePixels: 100000, MinRegionPixels: minimum, MinRegionDensity: .05,
		})
		if err != nil {
			t.Fatal(err)
		}
		if filtered.RegionCount != 1 || filtered.IgnoredRegionPixels != 100 || len(filtered.Regions) != 1 ||
			filtered.Regions[0].Bounds != [4]int{150, 140, 180, 170} || filtered.Regions[0].ChangedPixels != 900 {
			t.Fatalf("密度过滤未去除稀疏框或丢失了印章：%+v", filtered)
		}
		filtered.Regions, filtered.RegionCount, filtered.IgnoredRegionPixels = raw.Regions, raw.RegionCount, raw.IgnoredRegionPixels
		if !reflect.DeepEqual(raw, filtered) {
			t.Fatal("区域过滤改变了原始变化统计、变化范围或预览图")
		}
	}
}

func TestRegionDensityFiltersBeforeSelectingTopRegions(t *testing.T) {
	const sparseCount = maxVisualRegions + 1
	g := newRegionGrid((sparseCount+1)*60, 50, 0)
	for n := range sparseCount {
		// 每个 L 形区域 99 个像素，外接框 50×50，密度不足 5%。
		for i := range 50 {
			g.add(n*60+i, 0)
			if i > 0 {
				g.add(n*60, i)
			}
		}
	}
	// 小实心区域的像素数少于上述 201 个区域，仍须获得展示名额。
	for y := range 2 {
		for x := range 2 {
			g.add(sparseCount*60+x, y)
		}
	}
	regions, count, ignored, err := g.regions(t.Context(), 1, .05)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || len(regions) != 1 || ignored != sparseCount*99 || regions[0].ChangedPixels != 4 {
		t.Fatalf("稀疏区域占据了展示名额：%v %d %d", regions, count, ignored)
	}
}

func TestRegionDensityUsesClippedGridBoundsAndKeepsExactThreshold(t *testing.T) {
	for _, tc := range []struct {
		density float64
		count   int
		ignored int64
	}{
		{0, 1, 0}, {.25, 1, 0}, {math.Nextafter(.25, 1), 0, 1},
	} {
		// 72 DPI 网格边长为 3；右下角网格裁到图像边缘后只有 2×2。
		g := newRegionGrid(5, 5, 72)
		g.add(4, 4)
		regions, count, ignored, err := g.regions(t.Context(), 1, tc.density)
		if err != nil || count != tc.count || ignored != tc.ignored ||
			(count == 1 && (len(regions) != 1 || regions[0].Bounds != [4]int{3, 3, 5, 5})) {
			t.Fatalf("密度 %g 的边缘网格过滤不正确：%v %d %d %v", tc.density, regions, count, ignored, err)
		}
	}
}

func TestRegionFilterOptionsRejectInvalidValuesBeforeReadingInputs(t *testing.T) {
	for _, density := range []float64{-1, 1.01, math.NaN(), math.Inf(1), math.Inf(-1)} {
		if _, err := normalizeOptions(Options{MinRegionDensity: density}); err == nil {
			t.Fatalf("接受了无效密度：%g", density)
		}
		if _, err := NormalizeDocumentPairOptions(DocumentPairOptions{MinRegionDensity: density}); err == nil {
			t.Fatalf("桌面选项接受了无效密度：%g", density)
		}
		if _, err := DocumentPair(t.Context(), "missing.png", "missing.png", &DocumentPairOptions{MinRegionDensity: density}); !errors.Is(err, errRegionDensity) {
			t.Fatalf("图片选项未在读取前校验密度：%g，%v", density, err)
		}
	}
	if _, err := NormalizeDocumentPairOptions(DocumentPairOptions{MinRegionPixels: -1}); !errors.Is(err, errRegionPixels) {
		t.Fatal("桌面选项接受了负的最小区域像素数", err)
	}
}
