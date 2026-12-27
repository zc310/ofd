package converter

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"

	"github.com/zc310/ofd/internal/render"
	"github.com/zc310/ofd/internal/version"
)

func init() { Register(&pdfEncoder{}) }

type pdfEncoder struct{}

func (e *pdfEncoder) Name() string         { return "pdf" }
func (e *pdfEncoder) Kind() Kind           { return KindDocument }
func (e *pdfEncoder) Extensions() []string { return []string{".pdf"} }
func (e *pdfEncoder) MIME() string         { return "application/pdf" }
func (e *pdfEncoder) Encode(input any, output io.Writer, conv *Converter) error {
	return encodeOFD(input, output, conv, e.encodeDocuments)
}

// pdfRenderOptions 是 PDF 输出选项：压缩内容流、子集化 TrueType 字体。
// 默认不新增有损压缩；显式开启时图片颜色可转 JPEG，透明蒙版仍无损保存。
func pdfRenderOptions(conv *Converter, pages []documentPage) render.PDFOptions {
	var source *render.Document
	for _, page := range pages {
		if source == nil {
			source = page.document
		} else if source != page.document {
			source = nil
			break
		}
	}
	creation, modification := render.PDFDocumentDates(source)
	return render.PDFOptions{
		Compress: true, SubsetFonts: true, LossyImages: conv.pdfLossyImages,
		EmbedExternalFonts: conv.pdfEmbedExternalFonts,
		Producer:           "zc310/ofd v" + version.Version,
		CreationDate:       creation,
		ModDate:            modification,
		OmitCreationDate:   true,
	}
}

func (e *pdfEncoder) encodeDocuments(documents []*render.Document, output io.Writer, conv *Converter) error {
	if output == nil {
		return errors.New("未设置 PDF 输出参数")
	}
	return pdfDocumentsWithConverter(documents, output, conv)
}

const maxPDFRenderWorkers = 4

// PDF 解析 input 中的 OFD 文档并按全局页码写入一个 PDF。
func PDF(ctx context.Context, input any, output io.Writer, opts ...Option) error {
	return Encode(ctx, "pdf", input, output, opts...)
}

func pdfDocumentsWithConverter(documents []*render.Document, output io.Writer, conv *Converter) error {
	// 保证缓冲区由本次转换独占，避免复用并刷新调用方已有的 bufio.Writer。
	buffered := bufio.NewWriterSize(struct{ io.Writer }{output}, 256*1024)
	var err error
	if !conv.parallelRendering {
		err = pdfDocumentsSerial(documents, buffered, conv)
	} else {
		workers := min(runtime.GOMAXPROCS(0), maxPDFRenderWorkers)
		err = pdfDocumentsWithWorkersConv(documents, buffered, workers, conv)
	}
	if flushErr := buffered.Flush(); err == nil && flushErr != nil {
		return flushErr
	}
	return err
}

// 每页刷新以尽早发现底层写入错误或由写入触发的取消。
func flushPDFPage(output io.Writer) error {
	if buffered, ok := output.(*bufio.Writer); ok {
		return buffered.Flush()
	}
	return nil
}

// pdfDocumentsSerial 串行渲染各页写入 PDF。
func pdfDocumentsSerial(documents []*render.Document, output io.Writer, conv *Converter) (err error) {
	pages := collectDocumentPages(documents)
	if len(pages) == 0 {
		return errors.New("文档没有页面")
	}
	pageStart, pageEnd, err := pageRange(len(pages), conv.page)
	if err != nil {
		return err
	}
	pages = pages[pageStart:pageEnd]

	writer := &outputErrorRecorder{output: output}
	options := pdfRenderOptions(conv, pages)
	pdfDoc, err := render.NewPDFDocument(writer, options)
	if err != nil {
		return err
	}
	defer closePDFDocument(pdfDoc, &err)
	if writer.err != nil {
		return writer.err
	}
	// 跳转目标必须换算成输出页序，因此映射在写页之前建好。
	resolvers := newPageLinkResolvers(pages)
	for _, page := range pages {
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		surface, err := page.document.PDFPage(page.page, options)
		if err != nil {
			return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, err)
		}
		links := page.document.PageLinks(page.page, resolvers[page.document])
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		if err := pdfDoc.AddPage(surface, links); err != nil {
			return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, err)
		}
		if writer.err != nil {
			return writer.err
		}
		if err := flushPDFPage(output); err != nil {
			return err
		}
	}
	if err := conv.checkCancelled(); err != nil {
		return err
	}
	return addDocumentOutlines(pdfDoc, documents, resolvers)
}

// addDocumentOutlines 把各文档体的大纲汇总写入同一个 PDF。
//
// 多文档体时按传入顺序依次追加，层级在每个文档体内部独立计算：PDF 的大纲树是
// 一棵，跨文档体拼成同级会让后者的顶层项挂到前者的子项下。
func addDocumentOutlines(pdfDoc render.PDFDocument, documents []*render.Document,
	resolvers map[*render.Document]render.PageLinkResolver) error {
	outlines := make([]render.PageOutline, 0, 16)
	for _, document := range documents {
		if document == nil || document.Document == nil {
			continue
		}
		outlines = append(outlines, document.Outlines(resolvers[document])...)
	}
	if len(outlines) == 0 {
		return nil
	}
	return pdfDoc.AddOutlines(outlines)
}

// closePDFDocument 在所有退出路径上收尾 PDF 文档。
//
// PDF 只有在写出交叉引用表与 trailer 之后才可打开，而这两样都由 Close 写出。
// 转换中途失败时若不关闭，输出会停在半截：文件能打开但缺页面，或干脆无法解析。
// 因此这里无论成功还是失败都关闭；关闭失败只在没有其它错误时上报，避免用收尾
// 错误盖掉真正的失败原因。
func closePDFDocument(pdfDoc render.PDFDocument, err *error) {
	if closeErr := pdfDoc.Close(); closeErr != nil && *err == nil {
		*err = fmt.Errorf("关闭 PDF 文档失败: %w", closeErr)
	}
}

// pdfDocumentsWithWorkersConv 分批并行渲染页面、再按页序串行写入 PDF。
func pdfDocumentsWithWorkersConv(documents []*render.Document, output io.Writer, workers int, conv *Converter) (err error) {
	if output == nil {
		return errors.New("未设置 PDF 输出参数")
	}
	totalPages := countDocumentPages(documents)
	if totalPages == 0 {
		return errors.New("文档没有页面")
	}
	pageStart, pageEnd, err := pageRange(totalPages, conv.page)
	if err != nil {
		return err
	}

	pages := collectSelectedPages(documents, pageStart, pageEnd)
	writer := &outputErrorRecorder{output: output}
	options := pdfRenderOptions(conv, pages)
	pdfDoc, err := render.NewPDFDocument(writer, options)
	if err != nil {
		return err
	}
	defer closePDFDocument(pdfDoc, &err)
	if writer.err != nil {
		return writer.err
	}
	// 跳转目标必须换算成输出页序，因此映射在写页之前建好。
	resolvers := newPageLinkResolvers(pages)
	workers = max(1, min(workers, pageEnd-pageStart))
	type pageJob struct {
		page     documentPage
		surface  render.VectorSurface
		err      error
		finished *sync.WaitGroup
	}
	jobs := make(chan *pageJob, workers)
	var pool sync.WaitGroup
	pool.Add(workers)
	for range workers {
		go func() {
			defer pool.Done()
			for job := range jobs {
				// 已取消时只把 finished 标记掉，不做渲染：否则取消后还要
				// 继续跑完这一批的全部页面才停。
				if err := conv.checkCancelled(); err != nil {
					job.err = err
					job.finished.Done()
					continue
				}
				job.surface, job.err = job.page.document.PDFPage(job.page.page, options)
				job.finished.Done()
			}
		}()
	}
	defer func() {
		close(jobs)
		pool.Wait()
	}()

	// 每批先并行生成全部页面画布，再按页序串行写入 PDF。这样下一批
	// 不会在上一批写入期间访问共享的字体状态。
	batch := make([]documentPage, 0, workers)
	flush := func() error {
		// 每批派发前查一次。并行渲染是最贵的一段，而一批只做完几页，
		// 不查的话取消要等到整批结束才生效。
		if err := conv.checkCancelled(); err != nil {
			return err
		}
		jobsInBatch := make([]*pageJob, len(batch))
		var finished sync.WaitGroup
		finished.Add(len(batch))
		for index, page := range batch {
			job := &pageJob{page: page, finished: &finished}
			jobsInBatch[index] = job
			jobs <- job
		}
		finished.Wait()
		for index, page := range batch {
			// 每页写出前再查一次：并行路径的 worker 只覆盖渲染段，写页段若不查，
			// 取消后同一批的后续页仍会照写。串行路径每页都查，这里保持一致。
			if err := conv.checkCancelled(); err != nil {
				return err
			}
			job := jobsInBatch[index]
			if job.err != nil {
				return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, job.err)
			}
			if job.surface == nil {
				return fmt.Errorf("处理第%d页失败: 页面画布为空", page.pageNumber)
			}
			links := page.document.PageLinks(page.page, resolvers[page.document])
			if err := conv.checkCancelled(); err != nil {
				return err
			}
			if err := pdfDoc.AddPage(job.surface, links); err != nil {
				return fmt.Errorf("处理第%d页失败: %w", page.pageNumber, err)
			}
			if writer.err != nil {
				return writer.err
			}
			if err := flushPDFPage(output); err != nil {
				return err
			}
		}
		batch = batch[:0]
		return nil
	}
	if err := walkDocumentPages(documents, pageStart, pageEnd, func(page documentPage) error {
		batch = append(batch, page)
		if len(batch) == workers {
			return flush()
		}
		return nil
	}); err != nil {
		return err
	}
	if len(batch) > 0 {
		if err := flush(); err != nil {
			return err
		}
	}
	if err := conv.checkCancelled(); err != nil {
		return err
	}
	return addDocumentOutlines(pdfDoc, documents, resolvers)
}
