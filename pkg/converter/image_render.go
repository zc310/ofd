package converter

import (
	"bufio"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"runtime"

	"github.com/kovidgoyal/imaging"
	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/internal/media"
	webpcodec "github.com/zc310/ofd/internal/media/webp"
	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/render/geom"
)

var errWebPMissingPageArea = errors.New("页面缺少物理区域")

func validateWebPPageSize(width, height float64, dpi geom.Resolution) error {
	for _, length := range []float64{width, height} {
		pixels := length * dpi.DPMM()
		if !(pixels > 0) || pixels > webpcodec.MaxDimension {
			return webpcodec.ErrDimensions
		}
	}
	return nil
}

// useRasterBackend 判断当前配置是否应把位图输出交给可替换的栅格后端：
// 仅当显式设置了 RasterBackend 且输出为 PNG/JPEG/WebP/TIFF 时启用；矢量格式
// （SVG）仍走 VectorSurface。
func (c *Converter) useRasterBackend() bool {
	if c.rasterBackend == "" {
		return false
	}
	switch c.format {
	case "png", "jpeg", "jpg", "webp", "tiff":
		return true
	default:
		return false
	}
}

// renderPage 渲染单个页面（默认路径：canvas 矢量表面光栅化）。
func (c *Converter) renderPage(pageNumber int, page render.VectorSurface, reusable *image.RGBA) (err error) {
	var rendered *image.RGBA
	rasterize := func() *image.RGBA {
		if rendered == nil {
			rendered = page.Rasterize(c.dpi, reusable)
		}
		return rendered
	}
	if err := c.checkCancelled(); err != nil {
		return err
	}
	if c.format == "webp" && c.fileWriter != nil {
		if err := validateWebPPageSize(page.Width(), page.Height(), c.dpi); err != nil {
			return fmt.Errorf("第%d页: %w", pageNumber, err)
		}
	}
	if c.fileWriter != nil {
		w, createErr := c.fileWriter(pageNumber)
		if createErr != nil {
			return fmt.Errorf("创建文件写入器失败: %w", createErr)
		}
		defer func() {
			if closeErr := w.Close(); closeErr != nil && err == nil {
				err = fmt.Errorf("关闭第%d页文件写入器失败: %w", pageNumber, closeErr)
			}
		}()
		if err := c.checkCancelled(); err != nil {
			return err
		}
		output := contextio.Writer(c.Context(), w)

		switch c.format {
		case "svg":
			buffer := bufio.NewWriterSize(output, 64*1024)
			if err := page.Write(contextio.Writer(c.Context(), buffer), c.format); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
			if err := buffer.Flush(); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		case "png":
			img := rasterize()
			if err := c.checkCancelled(); err != nil {
				return err
			}
			if err := c.encodePNGPage(output, img); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		case "jpeg", "jpg":
			img := opaqueImage(rasterize(), color.White)
			if err := c.checkCancelled(); err != nil {
				return err
			}
			if err := jpeg.Encode(output, img, &jpeg.Options{Quality: 90}); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		case "webp":
			img := rasterize()
			if err := c.checkCancelled(); err != nil {
				return err
			}
			if err := webpcodec.Encode(output, img); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		default:
			if err := page.Write(output, c.format); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		}
	}

	if c.imageWriter != nil {
		if err := c.checkCancelled(); err != nil {
			return err
		}
		var img image.Image = rasterize()
		if c.thumbnail > 0 {
			img = c.resizeThumbnail(img)
		}
		if err := c.checkCancelled(); err != nil {
			return err
		}
		if err := c.imageWriter(pageNumber, img); err != nil {
			return fmt.Errorf("写入第%d页图像失败: %w", pageNumber, err)
		}
	}

	return c.checkCancelled()
}

// renderRasterPage 用已由栅格后端光栅化的页面图像完成写出。
func (c *Converter) renderRasterPage(pageNumber int, img image.Image) (err error) {
	if err := c.checkCancelled(); err != nil {
		return err
	}
	if c.fileWriter != nil {
		w, createErr := c.fileWriter(pageNumber)
		if createErr != nil {
			return fmt.Errorf("创建文件写入器失败: %w", createErr)
		}
		defer func() {
			if closeErr := w.Close(); closeErr != nil && err == nil {
				err = fmt.Errorf("关闭第%d页文件写入器失败: %w", pageNumber, closeErr)
			}
		}()
		if err := c.checkCancelled(); err != nil {
			return err
		}
		output := contextio.Writer(c.Context(), w)

		switch c.format {
		case "png":
			if err := c.encodePNGPage(output, img); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		case "webp":
			if err := webpcodec.Encode(output, img); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		default: // jpeg / jpg
			opaque := opaqueImage(img, color.White)
			if err := jpeg.Encode(output, opaque, &jpeg.Options{Quality: 90}); err != nil {
				return fmt.Errorf("写入第%d页失败: %w", pageNumber, err)
			}
		}
	}

	if c.imageWriter != nil {
		if err := c.checkCancelled(); err != nil {
			return err
		}
		out := img
		if c.thumbnail > 0 {
			out = c.resizeThumbnail(out)
		}
		if err := c.checkCancelled(); err != nil {
			return err
		}
		if err := c.imageWriter(pageNumber, out); err != nil {
			return fmt.Errorf("写入第%d页图像失败: %w", pageNumber, err)
		}
	}

	return c.checkCancelled()
}

// resizeThumbnail 生成缩略图
func (c *Converter) resizeThumbnail(img image.Image) image.Image {
	bounds := img.Bounds()
	width := bounds.Dx()
	height := bounds.Dy()
	if width > height {
		return imaging.Resize(img, c.thumbnail, 0, imaging.Lanczos)
	}
	return imaging.Resize(img, 0, c.thumbnail, imaging.Lanczos)
}

// validateConfig 验证配置
func (c *Converter) validateConfig() error {
	if c.fileWriter == nil && c.imageWriter == nil {
		return errors.New("未设置图像输出参数")
	}
	return nil
}

func (c *Converter) encodePNGPage(w io.Writer, img image.Image) error {
	if c.pngCompressionLevel == 0 {
		return media.EncodePNGCompact(w, img)
	}
	return media.EncodePNGLevel(w, img, c.pngCompressionLevel)
}

func (c *Converter) renderDocument(doc *render.Document) error {
	return c.renderDocuments([]*render.Document{doc})
}

func (c *Converter) renderDocuments(documents []*render.Document) error {
	pages := collectDocumentPages(documents)
	if len(pages) == 0 {
		return errors.New("文档没有页面")
	}
	pageStart, pageEnd, err := pageRange(len(pages), c.page)
	if err != nil {
		return err
	}
	pages = pages[pageStart:pageEnd]
	if c.parallelRendering && c.format == "png" && c.fileWriter != nil && c.imageWriter == nil && !c.useRasterBackend() {
		if workers := min(4, runtime.GOMAXPROCS(0), len(pages)); workers > 1 {
			return c.renderPNGPages(pages, workers)
		}
	}

	var reusable *image.RGBA
	// 原尺寸图像可能被回调留存；缩略图有独立像素，因此可复用其原始页面缓冲。
	if c.imageWriter == nil || c.thumbnail > 0 {
		reusable = &image.RGBA{}
	}
	for _, page := range pages {
		// 每页之前查一次取消：万页文档渲染到第 9999 页被取消，等于把
		// 99.98% 的算力白扔了。
		if err := c.checkCancelled(); err != nil {
			return err
		}
		// PNG/JPEG/WebP 指定了栅格后端时直接经 RasterizePage 取图，跳过 canvas
		// 矢量表面的创建与光栅化。
		if c.useRasterBackend() {
			if c.format == "webp" && c.fileWriter != nil {
				lease, err := page.page.AcquireLease()
				if err != nil {
					return fmt.Errorf("读取第%d页失败: %w", page.pageNumber, err)
				}
				content := lease.Content()
				if content == nil || content.Area == nil {
					lease.Release()
					return fmt.Errorf("第%d页: %w", page.pageNumber, errWebPMissingPageArea)
				}
				box := content.Area.PhysicalBox
				err = validateWebPPageSize(box.Width, box.Height, c.dpi)
				lease.Release()
				if err != nil {
					return fmt.Errorf("第%d页: %w", page.pageNumber, err)
				}
			}
			img, err := page.document.RasterizePage(page.document.Pages[page.pageIndex], c.rasterBackend, c.dpi, reusable)
			if err != nil {
				return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, err)
			}
			if err := c.renderRasterPage(page.pageNumber, img); err != nil {
				return err
			}
			continue
		}

		surface, err := page.document.Page(page.document.Pages[page.pageIndex])
		if err != nil {
			return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, err)
		}
		if err := c.renderPage(page.pageNumber, surface, reusable); err != nil {
			return err
		}
	}
	return nil
}
