package converter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"strings"

	"github.com/zc310/ofd/internal/parser"

	"github.com/zc310/ofd/internal/media"
	"github.com/zc310/ofd/internal/ooxml/pptx"
	"github.com/zc310/ofd/internal/render"
)

func init() { Register(&pptxEncoder{}) }

type pptxEncoder struct{}

func (e *pptxEncoder) Name() string         { return "pptx" }
func (e *pptxEncoder) Kind() Kind           { return KindDocument }
func (e *pptxEncoder) Extensions() []string { return []string{".pptx"} }
func (e *pptxEncoder) MIME() string {
	return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
}

func (e *pptxEncoder) Encode(input any, output io.Writer, conv *Converter) error {
	return encodeOFD(input, output, conv, e.encodeDocuments)
}

func (e *pptxEncoder) encodeDocuments(documents []*render.Document, output io.Writer, conv *Converter) error {
	if output == nil {
		return errors.New("未设置 PPTX 输出参数")
	}
	total := countDocumentPages(documents)
	if total == 0 {
		return errNoTextPages
	}
	start, end, err := pageRange(total, conv.page)
	if err != nil {
		return err
	}

	type renderedPage struct {
		widthMM  float64
		heightMM float64
		png      []byte
		name     string
		texts    []pptx.TextRun
	}
	pages := make([]renderedPage, 0, end-start)
	reusable := &image.RGBA{}
	slideWidthMM, slideHeightMM := 0.0, 0.0
	err = walkDocumentPages(documents, start, end, func(pageInfo documentPage) error {
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		page, err := pageInfo.document.Page(pageInfo.document.Pages[pageInfo.pageIndex])
		if err != nil {
			return fmt.Errorf("处理第%d页失败: %w", pageInfo.pageNumber, err)
		}
		// 渲染为 PNG 后嵌入幻灯片。PPTX 这里采用固定版式导出：每页 OFD 对应一张幻灯片，
		// 保留视觉效果与页面尺寸，不尝试恢复可编辑的母版/文本框语义。
		reusable = page.Rasterize(conv.dpi, reusable)
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		var buf bytes.Buffer
		if err := media.EncodePNG(&buf, reusable); err != nil {
			return fmt.Errorf("编码第%d页 PNG 失败: %w", pageInfo.pageNumber, err)
		}
		w, h := page.Width(), page.Height()
		if !(w > 0) || !(h > 0) {
			return fmt.Errorf("第%d页尺寸无效", pageInfo.pageNumber)
		}
		// 以所选第一页的尺寸作为整份演示文稿的幻灯片尺寸。
		if slideWidthMM == 0 {
			slideWidthMM, slideHeightMM = w, h
		}
		textRuns, textErr := pptxTextRuns(pageInfo.document, pageInfo.document.Pages[pageInfo.pageIndex], w, h)
		if textErr != nil {
			return fmt.Errorf("提取第%d页文字失败: %w", pageInfo.pageNumber, textErr)
		}
		pages = append(pages, renderedPage{
			widthMM:  w,
			heightMM: h,
			png:      append([]byte(nil), buf.Bytes()...),
			name:     fmt.Sprintf("page-%d", pageInfo.pageNumber),
			texts:    textRuns,
		})
		return conv.checkCancelled()
	})
	if err != nil {
		return err
	}
	if err := conv.checkCancelled(); err != nil {
		return err
	}

	slides := make([]pptx.Slide, 0, len(pages))
	for _, p := range pages {
		// 页面尺寸与幻灯片不一致时，按比例完整放入并居中，避免拉伸变形。
		w, h := p.widthMM, p.heightMM
		scale := math.Min(slideWidthMM/w, slideHeightMM/h)
		if !(scale > 0) || math.IsNaN(scale) || math.IsInf(scale, 0) {
			scale = 1
		}
		drawW := w * scale
		drawH := h * scale
		offsetX := (slideWidthMM - drawW) / 2
		offsetY := (slideHeightMM - drawH) / 2
		texts := make([]pptx.TextRun, 0, len(p.texts))
		for _, tr := range p.texts {
			texts = append(texts, pptx.TextRun{
				Text:     tr.Text,
				XMM:      tr.XMM * scale,
				YMM:      tr.YMM * scale,
				WidthMM:  tr.WidthMM * scale,
				HeightMM: tr.HeightMM * scale,
				FontMM:   tr.FontMM * scale,
				Bold:     tr.Bold,
				Italic:   tr.Italic,
				Angle:    tr.Angle,
			})
		}
		slides = append(slides, pptx.Slide{
			WidthMM:   drawW,
			HeightMM:  drawH,
			OffsetXMM: offsetX,
			OffsetYMM: offsetY,
			ImagePNG:  p.png,
			Name:      p.name,
			Texts:     texts,
		})
	}

	return pptx.Write(output, pptx.Options{Title: conv.docTitle}, slideWidthMM, slideHeightMM, slides)
}

// PPTX 将 input 中的 OFD 文档转换为 PPTX 演示文稿。
// 每页 OFD 渲染为一张幻灯片图片，保留页面尺寸与视觉效果，属于固定版式导出。
// 同时叠加透明文字层，支持在 PowerPoint/WPS 中选中和复制文字。
func PPTX(ctx context.Context, input any, output io.Writer, opts ...Option) error {
	return Encode(ctx, "pptx", input, output, opts...)
}

func pptxTextRuns(doc *render.Document, page *parser.Page, pageWidthMM, pageHeightMM float64) ([]pptx.TextRun, error) {
	layouts, err := doc.QueryTextLayouts(page, render.TextQueryOptions{})
	if err != nil {
		return nil, err
	}
	merged := mergePPTXTextRuns(layouts)
	runs := make([]pptx.TextRun, 0, len(merged))
	for _, seg := range merged {
		if strings.TrimSpace(seg.Text) == "" {
			continue
		}
		// 简单裁剪到页面范围内，避免极端坐标导致形状异常。
		x, y := seg.X, seg.Y
		w, h := seg.Width, seg.Height
		if w <= 0 {
			w = math.Max(seg.FontMM, 1)
		}
		if h <= 0 {
			h = math.Max(seg.FontMM, 1)
		}
		if pageWidthMM > 0 && x > pageWidthMM {
			continue
		}
		if pageHeightMM > 0 && y > pageHeightMM {
			continue
		}
		runs = append(runs, pptx.TextRun{
			Text:     seg.Text,
			XMM:      x,
			YMM:      y,
			WidthMM:  w,
			HeightMM: h,
			FontMM:   seg.FontMM,
			Bold:     seg.Bold,
			Italic:   seg.Italic,
			Angle:    seg.Angle,
		})
	}
	return runs, nil
}

type pptxTextSeg struct {
	Text   string
	X, Y   float64
	Width  float64
	Height float64
	FontMM float64
	Bold   bool
	Italic bool
	Angle  float64
}

func mergePPTXTextRuns(layouts []render.TextLayout) []pptxTextSeg {
	segs := make([]pptxTextSeg, 0, len(layouts))
	for _, layout := range layouts {
		text := layout.Text
		if text == "" {
			continue
		}
		size := layout.Size
		if !(size > 0) {
			size = layout.Height
		}
		if !(size > 0) {
			size = 3
		}
		seg := pptxTextSeg{
			Text:   text,
			X:      layout.X,
			Y:      layout.Y,
			Width:  layout.Width,
			Height: layout.Height,
			FontMM: size,
			Bold:   layout.Bold,
			Italic: layout.Italic,
			Angle:  pptxRunAngle(layout),
		}
		if len(segs) == 0 {
			segs = append(segs, seg)
			continue
		}
		last := &segs[len(segs)-1]
		if canMergePPTXText(last, &seg) {
			last.Text += seg.Text
			if end := seg.X + seg.Width; end > last.X+last.Width {
				last.Width = end - last.X
			}
			if bottom := seg.Y + seg.Height; bottom > last.Y+last.Height {
				last.Height = bottom - last.Y
			}
			continue
		}
		segs = append(segs, seg)
	}
	return segs
}

func canMergePPTXText(a, b *pptxTextSeg) bool {
	if a.Bold != b.Bold || a.Italic != b.Italic || math.Abs(a.Angle-b.Angle) > 0.1 {
		return false
	}
	if math.Abs(a.FontMM-b.FontMM) > 0.1 {
		return false
	}
	// 仅合并同一行且水平相邻的片段，避免跨行/跨列误合并。
	if math.Abs(a.Y-b.Y) > math.Max(1, math.Min(a.Height, b.Height)*0.5) {
		return false
	}
	gap := b.X - (a.X + a.Width)
	limit := math.Max(a.Height, b.Height) * 2
	if limit < 2 {
		limit = 2
	}
	return gap >= -1 && gap <= limit
}

func pptxRunAngle(layout render.TextLayout) float64 {
	if len(layout.Glyphs) > 0 && layout.Glyphs[0].Angle != 0 {
		return layout.Glyphs[0].Angle
	}
	return float64(layout.CharDirection)
}
