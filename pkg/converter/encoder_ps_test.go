package converter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/zc310/ofd/internal/render"
)

func TestPSCombinesDocumentBodiesAndSelectsGlobalPage(t *testing.T) {
	documents := []*render.Document{testRenderDocument(2), testRenderDocument(1)}
	for _, document := range documents {
		t.Cleanup(document.Close)
	}
	for _, tc := range []struct {
		page, count int
	}{{0, 3}, {3, 1}} {
		var output bytes.Buffer
		if err := Encode(t.Context(), "ps", documents, &output, Page(tc.page)); err != nil {
			t.Fatal(err)
		}
		data := output.String()
		if !strings.HasPrefix(data, "%!PS-Adobe-3.0\n") || !strings.HasSuffix(data, "%%EOF\n") ||
			strings.Count(data, "\nshowpage\n") != tc.count ||
			!strings.Contains(data, fmt.Sprintf("\n%%%%Pages: %d\n", tc.count)) {
			t.Fatalf("PS 全局页码 %d 的分页或收尾错误：%s", tc.page, data)
		}
	}
	for _, page := range []int{-1, 4} {
		var output bytes.Buffer
		if err := Encode(t.Context(), "ps", documents, &output, Page(page)); !errors.Is(err, ErrInvalidPage) || output.Len() != 0 {
			t.Fatalf("无效 PS 页码 %d 仍写入输出：%v", page, err)
		}
	}
}

func TestPSRejectsMissingOutputAndHonorsInitialCancellation(t *testing.T) {
	if err := Encode(t.Context(), "ps", []byte("未解析"), nil); err == nil {
		t.Fatal("PS 未拒绝空输出")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Encode(ctx, "ps", []byte("未解析"), io.Discard); err != context.Canceled { //nolint:errorlint // 转换契约要求原样返回取消错误。
		t.Fatalf("PS 入口取消错误 = %v", err)
	}
}

func TestPSOutputFailureStopsSubsequentPages(t *testing.T) {
	input := conversionOutputFixture(t, 3)
	for _, short := range []bool{false, true} {
		output := &failedPDFOutput{short: short}
		background := &failureObservedBackground{writer: output}
		err := Encode(t.Context(), "ps", input, output, BgColor(background))
		want := pdfOutputFailure
		if short {
			want = io.ErrShortWrite
		}
		if !errors.Is(err, want) || output.writes != 1 || background.draws.Load() != 0 {
			t.Fatalf("short=%v: err=%v writes=%d drawsAfterFailure=%d", short, err, output.writes, background.draws.Load())
		}
	}
}
