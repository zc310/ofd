package converter

import (
	"bytes"
	"fmt"
	"image"
	"sync"

	"github.com/zc310/ofd/internal/contextio"
	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/internal/render"
)

// 每个槽独占像素和编码缓冲，按页序写完后才复用。
type pngSlot struct {
	done sync.WaitGroup
	img  image.RGBA
	buf  bytes.Buffer
	err  error
}

func (s *pngSlot) start(c *Converter, surface render.VectorSurface) {
	s.done.Go(func() {
		img := surface.Rasterize(c.dpi, &s.img)
		if c.checkCancelled() == nil {
			s.err = media.EncodePNGLevel(contextio.Writer(c.Context(), &s.buf), img, c.pngCompressionLevel)
		}
	})
}

func (s *pngSlot) write(c *Converter, n int) (err error) {
	s.done.Wait()
	if err := c.checkCancelled(); err != nil {
		return err
	}
	if s.err != nil {
		return fmt.Errorf("写入第%d页失败: %w", n, s.err)
	}
	w, err := c.fileWriter(n)
	if err != nil {
		return fmt.Errorf("创建文件写入器失败: %w", err)
	}
	defer func() {
		if closeErr := w.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("关闭第%d页文件写入器失败: %w", n, closeErr)
		}
		if cancelled := c.checkCancelled(); cancelled != nil {
			err = cancelled
		}
	}()
	if _, err := s.buf.WriteTo(contextio.Writer(c.Context(), w)); err != nil {
		return fmt.Errorf("写入第%d页失败: %w", n, err)
	}
	return nil
}

// renderPNGPages 串行创建画布和调用 Writer，仅并行光栅化与编码。
func (c *Converter) renderPNGPages(pages []documentPage, workers int) error {
	slots := make([]pngSlot, workers)
	defer func() {
		// 失败或取消时也要等所有画布使用完毕，才能释放文档资源。
		for i := range slots {
			slots[i].done.Wait()
		}
	}()
	next := 0
	flushTo := func(end int) error {
		for next < end {
			if err := slots[next%workers].write(c, pages[next].pageNumber); err != nil {
				return err
			}
			next++
		}
		return nil
	}
	dpmm := c.dpi.DPMM()
	for i, page := range pages {
		if err := flushTo(i + 1 - workers); err != nil {
			return err
		}
		if err := c.checkCancelled(); err != nil {
			return err
		}
		surface, err := page.document.Page(page.page)
		// 每槽最多约 32 MiB 原始像素，大页沿用串行流式编码。
		if err == nil && surface.Width()*surface.Height()*dpmm*dpmm <= 8<<20 {
			slots[i%workers].start(c, surface)
			continue
		}
		if pendingErr := flushTo(i); pendingErr != nil {
			return pendingErr
		}
		if err != nil {
			return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, err)
		}
		clear(slots[1:])
		if err := c.renderPage(page.pageNumber, surface, &slots[0].img); err != nil {
			return err
		}
		next++
	}
	return flushTo(len(pages))
}
