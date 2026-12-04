package compare

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"runtime/debug"

	pdfiumlib "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// pdfiumRuntime 持有一次 PDF 比较共用的 WebAssembly 池。
// 每个快照使用独立实例和文档，避免基准与目标相互影响。
type pdfiumRuntime struct {
	pool pdfiumlib.Pool
}

type pdfiumDocument struct {
	instance pdfiumlib.Pdfium
	document references.FPDF_DOCUMENT
	file     *os.File
	ctx      context.Context //nolint:containedctx // 文档与比较上下文同生共灭；清理时据此丢弃已取消的 WASM 实例。
}

func openPDFiumRuntime(ctx context.Context) (*pdfiumRuntime, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pool, err := webassembly.Init(webassembly.Config{
		Context: ctx, MinIdle: 0, MaxIdle: 2, MaxTotal: 2,
		// WASI 的原始输出不能污染调用方的报告流；错误通过 API 返回。
		Stdout: io.Discard, Stderr: io.Discard,
		RuntimeConfig: wazero.NewRuntimeConfig().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithCloseOnContextDone(true),
	})
	if err != nil {
		return nil, pdfiumContextError(ctx, fmt.Errorf("初始化 PDFium WebAssembly: %w", err))
	}
	return &pdfiumRuntime{pool: pool}, nil
}

func (r *pdfiumRuntime) close() {
	if r == nil || r.pool == nil {
		return
	}
	_ = r.pool.Close()
	r.pool = nil
}

// open 使用保留在磁盘上的只读快照文件，不把整份 PDF 复制进 WebAssembly 内存。
func (r *pdfiumRuntime) open(ctx context.Context, filename string) (*pdfiumDocument, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	instance, err := r.pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, pdfiumContextError(ctx, fmt.Errorf("获取 PDFium 实例: %w", err))
	}
	file, err := os.Open(filename)
	if err != nil {
		_ = instance.Close()
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		_ = instance.Close()
		return nil, err
	}
	document, err := instance.OpenDocument(&requests.OpenDocument{FileReader: file, FileReaderSize: info.Size()})
	if err != nil {
		_ = file.Close()
		_ = instance.Close()
		return nil, pdfiumContextError(ctx, fmt.Errorf("打开 PDFium 文档: %w", err))
	}
	return &pdfiumDocument{instance: instance, document: document.Document, file: file, ctx: ctx}, nil
}

func (d *pdfiumDocument) close() {
	if d == nil || d.instance == nil {
		return
	}
	if d.ctx.Err() != nil {
		// 上下文取消后 WebAssembly 模块可能已经停止响应，直接丢弃实例。
		_ = d.instance.Kill()
	} else {
		_, _ = d.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.document})
		_ = d.instance.Close()
	}
	d.instance = nil
	if d.file != nil {
		_ = d.file.Close()
		d.file = nil
	}
}

func (s *pdfSnapshot) renderPDFium(ctx context.Context, number int, options Options) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	page := s.pageRequest(number)
	size, err := s.pdfium.instance.GetPageSize(&requests.GetPageSize{Page: page})
	if err != nil {
		return nil, pdfiumContextError(ctx, fmt.Errorf("读取第 %d 页尺寸: %w", number, err))
	}
	scale := options.DPI / 72
	width := int(math.Ceil(size.Width * scale))
	height := int(math.Ceil(size.Height * scale))
	if width <= 0 || height <= 0 || int64(width) > options.MaxPagePixels/int64(height) {
		return nil, fmt.Errorf("%w: 实际渲染尺寸超过单页像素预算", errPDFLimit)
	}
	rendered, err := s.pdfium.instance.RenderPageInPixels(&requests.RenderPageInPixels{
		Page: page, Width: width, Height: height,
		RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT, RenderForm: true,
	})
	if err != nil {
		return nil, pdfiumContextError(ctx, fmt.Errorf("渲染第 %d 页: %w", number, err))
	}
	defer rendered.Cleanup()
	source := rendered.Result.RenderedImage
	if source == nil {
		return nil, fmt.Errorf("%w: PDFium 没有返回页面图像", errPDFText)
	}
	bounds := source.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 || int64(bounds.Dx()) > options.MaxPagePixels/int64(bounds.Dy()) {
		return nil, fmt.Errorf("%w: 实际渲染尺寸超过单页像素预算", errPDFLimit)
	}
	// PDFium WebAssembly 的图像内存由 Cleanup 释放，先复制到独立缓冲区。
	img := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(img, img.Bounds(), source, bounds.Min, draw.Src)
	s.whitenIgnoreRegions(img, number, options.DPI)
	return img, ctx.Err()
}

func (s *pdfSnapshot) pageRequest(number int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: s.pdfium.document, Index: number - 1}}
}

// pdfiumContextError 优先保留调用方上下文的可识别取消原因。
func pdfiumContextError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return err
}

// pdfiumVersionLabel 描述链接进当前程序的可选后端实现。
// PDFium 自身没有公开库版本接口，报告保留封装模块版本和 WebAssembly 运行时。
func pdfiumVersionLabel() string {
	version := ""
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, dependency := range build.Deps {
			if dependency.Path == "github.com/klippa-app/go-pdfium" {
				version = dependency.Version
				break
			}
		}
	}
	if version == "" {
		return "PDFium WebAssembly"
	}
	return "PDFium WebAssembly · go-pdfium " + version
}
