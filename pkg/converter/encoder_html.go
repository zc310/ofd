package converter

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"strconv"
	"strings"

	"github.com/zc310/ofd/internal/media"
	webpcodec "github.com/zc310/ofd/internal/media/webp"
	"github.com/zc310/ofd/internal/parser"
	"github.com/zc310/ofd/internal/render"
)

func init() { Register(&htmlEncoder{}) }

type htmlEncoder struct{}

func (e *htmlEncoder) Name() string         { return "html" }
func (e *htmlEncoder) Kind() Kind           { return KindDocument }
func (e *htmlEncoder) Extensions() []string { return []string{".html", ".htm"} }
func (e *htmlEncoder) MIME() string         { return "text/html" }
func (e *htmlEncoder) Encode(input any, output io.Writer, conv *Converter) error {
	return encodeOFD(input, output, conv, e.htmlFromDocuments)
}

func (e *htmlEncoder) htmlFromDocuments(documents []*render.Document, output io.Writer, conv *Converter) error {
	title := "OFD 文档"
	if conv.docTitle != "" {
		title = conv.docTitle
	}
	return htmlDocuments(documents, title, output, conv)
}

// HTML 将 input 中的 OFD 文档转换为单个 HTML 文件。
// 默认每页使用内嵌 PNG 图片，也可以通过 HTMLJPG、HTMLWEBP 或 HTMLSVG 选择格式。
func HTML(ctx context.Context, input any, output io.Writer, opts ...Option) error {
	return Encode(ctx, "html", input, output, opts...)
}

func htmlDocuments(documents []*render.Document, title string, output io.Writer, conv *Converter) error {
	if output == nil {
		return errors.New("未设置 HTML 输出参数")
	}
	total := countDocumentPages(documents)
	if total == 0 {
		return errors.New("文档没有页面")
	}
	if conv.htmlImageFormat != "png" && conv.htmlImageFormat != "jpg" && conv.htmlImageFormat != "webp" && conv.htmlImageFormat != "svg" {
		return fmt.Errorf("不支持的 HTML 页面格式: %s", conv.htmlImageFormat)
	}
	start, end, err := pageRange(total, conv.page)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(output, htmlHeader(title)); err != nil {
		return fmt.Errorf("写入 HTML 头部失败: %w", err)
	}
	reusable := &image.RGBA{}
	err = walkDocumentPages(documents, start, end, func(pageInfo documentPage) error {
		// 每页栅格化前查一次取消。
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		page, err := pageInfo.document.Page(pageInfo.document.Pages[pageInfo.pageIndex])
		if err != nil {
			return fmt.Errorf("处理第%d页失败: %w", pageInfo.pageNumber, err)
		}
		if conv.htmlImageFormat == "webp" {
			if err := validateWebPPageSize(page.Width(), page.Height(), conv.dpi); err != nil {
				return fmt.Errorf("第%d页: %w", pageInfo.pageNumber, err)
			}
		}
		var textLayer strings.Builder
		if conv.htmlTextLayer() {
			layouts, err := pageInfo.document.QueryTextLayouts(pageInfo.document.Pages[pageInfo.pageIndex], render.TextQueryOptions{})
			if err != nil {
				return fmt.Errorf("读取第%d页文字布局失败: %w", pageInfo.pageNumber, err)
			}
			if err := writeHTMLTextLayer(&textLayer, layouts, page.Width(), page.Height()); err != nil {
				return fmt.Errorf("处理第%d页文字层失败: %w", pageInfo.pageNumber, err)
			}
		}
		return writeHTMLPage(output, pageInfo.pageNumber, page.Width(), page.Height(), conv.htmlImageFormat, textLayer.String(), func(encoded io.Writer) error {
			if conv.htmlImageFormat == "svg" {
				var data bytes.Buffer
				if err := page.Write(&data, "svg"); err != nil {
					return fmt.Errorf("编码第%d页 SVG 失败: %w", pageInfo.pageNumber, err)
				}
				_, err := encoded.Write(stripSVGXMLDeclaration(data.Bytes()))
				return err
			}
			reusable = page.Rasterize(conv.dpi, reusable)
			if err := conv.checkCancelled(); err != nil {
				return err
			}
			var err error
			switch conv.htmlImageFormat {
			case "jpg":
				err = jpeg.Encode(encoded, opaqueImage(reusable, color.White), &jpeg.Options{Quality: 90})
			case "webp":
				err = webpcodec.Encode(encoded, reusable)
			default:
				err = media.EncodePNG(encoded, reusable)
			}
			if err != nil {
				return fmt.Errorf("编码第%d页 %s 失败: %w", pageInfo.pageNumber, conv.htmlImageFormat, err)
			}
			return conv.checkCancelled()
		})
	})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(output, htmlFooter()); err != nil {
		return fmt.Errorf("写入 HTML 尾部失败: %w", err)
	}
	return nil
}

func opaqueImage(source image.Image, background color.Color) image.Image {
	if opaque, ok := source.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		return source
	}
	bounds := source.Bounds()
	result := image.NewRGBA(bounds)
	draw.Draw(result, bounds, &image.Uniform{C: background}, image.Point{}, draw.Src)
	draw.Draw(result, bounds, source, bounds.Min, draw.Over)
	return result
}

// writeHTMLPage 输出一页。textLayer 非空时作为页面图像之上的透明文字层写出，
// 使文字可选中、可被浏览器内查找、可被朗读。
//
// 图像的 alt 只在没有文字层时才有意义：有文字层时屏幕阅读器会读文字层，
// 再读一遍 alt 会造成重复。
func writeHTMLPage(output io.Writer, number int, width, height float64, format string, textLayer string, encode func(io.Writer) error) error {
	if _, err := fmt.Fprintf(output, "<section class=\"page\" aria-label=\"第%d页\" style=\"width:%smm;height:%smm\">",
		number, htmlNumber(width), htmlNumber(height)); err != nil {
		return err
	}
	if format == "svg" {
		if err := encode(output); err != nil {
			return err
		}
		_, err := io.WriteString(output, textLayer+"</section>\n")
		return err
	}
	mimeType := "image/png"
	if format == "jpg" {
		mimeType = "image/jpeg"
	} else if format == "webp" {
		mimeType = "image/webp"
	}
	alt := ""
	if textLayer == "" {
		alt = fmt.Sprintf(" alt=\"第%d页\"", number)
	}
	if _, err := fmt.Fprintf(output, "<img src=\"data:%s;base64,", mimeType); err != nil {
		return err
	}
	encoded := base64.NewEncoder(base64.StdEncoding, output)
	if err := encode(encoded); err != nil {
		return err
	}
	// 必须写出最后不足三个字节的尾部，并传播尾部写入错误。
	if err := encoded.Close(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(output, "\"%s>%s</section>\n", alt, textLayer)
	return err
}

func htmlHeader(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "OFD 文档"
	}
	return "<!doctype html>\n<html lang=\"zh-CN\">\n<head>\n<meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n<title>" + html.EscapeString(title) + "</title>\n<style>html,body{margin:0;padding:0;background:#eef1f5}.document{padding:24px}.page{box-sizing:border-box;margin:0 auto 24px;background:#fff;overflow:hidden;box-shadow:0 2px 12px #17203326}.page{position:relative;container-type:inline-size}.page img,.page svg{display:block;width:100%;height:100%}.text-layer{position:absolute;inset:0;overflow:hidden}.text-run{position:absolute;overflow:hidden;color:transparent;line-height:1;white-space:pre;font-family:sans-serif}.text-run:hover{background:#2476bd0d}.text-run::selection{color:transparent;background:#3b82f699}@media print{html,body{background:#fff}.document{padding:0}.page{margin:0;box-shadow:none;break-after:page;page-break-after:always}.page:last-child{break-after:auto;page-break-after:auto}}</style>\n</head>\n<body><main class=\"document\">\n"
}

func htmlFooter() string {
	return "</main></body>\n</html>\n"
}

func htmlNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', 4, 64)
}

func stripSVGXMLDeclaration(data []byte) []byte {
	data = bytes.TrimLeft(data, " \t\r\n")
	if !bytes.HasPrefix(data, []byte("<?xml")) {
		return data
	}
	if end := bytes.Index(data, []byte("?>")); end >= 0 {
		return bytes.TrimLeft(data[end+2:], " \t\r\n")
	}
	return data
}

// documentTitle 返回 OFD 第一个文档体的非空 DocInfo.Title；没有标题时返回默认标题。
func documentTitle(ofd *parser.OFD) string {
	if ofd != nil {
		for _, body := range ofd.DocBodies {
			if body.DocInfo.Title != nil {
				if title := strings.TrimSpace(*body.DocInfo.Title); title != "" {
					return title
				}
			}
		}
	}
	return "OFD 文档"
}
