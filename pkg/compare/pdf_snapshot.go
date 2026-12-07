package compare

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

type pdfWord struct {
	start, end int
	bounds     [4]float64
}

type pdfSnapshot struct {
	creationDate dateLocation
	structure    map[int]*structurePage
	fonts        []PDFFont
	filename     string
	name         string
	pageCount    int
	options      PDFOptions
	tools        pdfTools
	settings     *PDFSettings
	words        map[int][]pdfWord
	rotations    map[int]int
	visualPages  map[int]Page
	pdfium       *pdfiumDocument
}

func (s *pdfSnapshot) close() {
	if s.pdfium != nil {
		s.pdfium.close()
		s.pdfium = nil
	}
}

func openPDFSnapshot(ctx context.Context, filename string, options PDFOptions, tools pdfTools, settings *PDFSettings) (_ *snapshot, err error) {
	options.progress("snapshot", filename, 0, 0)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	input, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: 输入不是普通文件: %s", errPDFInput, filename)
	}
	if info.Size() > options.MaxInputBytes {
		return nil, fmt.Errorf("%w: 超过输入字节限制", errPDFLimit)
	}
	dir, err := os.MkdirTemp(options.TempDir, "pdf-compare-")
	if err != nil {
		return nil, err
	}
	s := &snapshot{
		dir:   dir,
		input: Input{Name: filename, Format: "pdf", Documents: 1, Files: []File{}, Directories: []string{}, Pages: []Page{}},
		pdf:   &pdfSnapshot{filename: filepath.Join(dir, "input.pdf"), name: filename, options: options, tools: tools, settings: settings, words: map[int][]pdfWord{}, rotations: map[int]int{}},
	}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	s.input.Size, s.input.SHA256, err = copySnapshotInput(ctx, input, s.pdf.filename, options.MaxInputBytes, errPDFLimit)
	if err != nil {
		return nil, err
	}
	s.pdf.progress("inspect", 0)
	if err := inspectPDFSnapshot(ctx, s); err != nil {
		return nil, err
	}
	if tools.pdfium != nil {
		s.pdf.pdfium, err = tools.pdfium.open(ctx, s.pdf.filename)
		if err != nil {
			return nil, err
		}
	}
	count := s.pdf.pageCount
	ranges, err := ParsePageRanges(options.Pages)
	if err != nil {
		return nil, err
	}
	if options.documentSelection != nil {
		for _, r := range ranges {
			if r.Last > count {
				return nil, fmt.Errorf("%w: 页范围 %q 超过实际总页数 %d", ErrDocumentSelection, options.Pages, count)
			}
		}
	}
	for number := 1; number <= count; number++ {
		page := Page{Number: number, Document: 1, PageInDocument: number}
		if pageSelected(ranges, number) {
			if options.visualOnly {
				page = s.pdf.visualPages[number]
			} else {
				s.pdf.progress("text", number)
				page, err = s.pdf.extractPage(ctx, number)
				if err != nil {
					return nil, fmt.Errorf("第 %d 页: %w", number, err)
				}
			}
		}
		if err := reserveData(options.Options, page); err != nil {
			return nil, err
		}
		s.input.Pages = append(s.input.Pages, page)
	}
	if len(selectedPages(s.input.Pages, options.Pages)) == 0 {
		return nil, fmt.Errorf("%w: 指定页范围 %q 在文件 %q 中未选中任何页面", errPDFInput, options.Pages, filename)
	}
	if err := reserveData(options.Options, s.input.Metadata); err != nil {
		return nil, err
	}
	if err := reserveData(options.Options, filename); err != nil {
		return nil, err
	}
	if options.Structure {
		s.pdf.structure, s.pdf.fonts, err = readPDFStructure(ctx, s)
		if err != nil {
			return nil, fmt.Errorf("读取 PDF 结构: %w", err)
		}
	}
	return s, ctx.Err()
}

func inspectPDFSnapshot(ctx context.Context, s *snapshot) error {
	file, err := os.Open(s.pdf.filename)
	if err != nil {
		return err
	}
	defer file.Close()
	conf, err := pdfStructureConfiguration(s.pdf.options)
	if err != nil {
		return err
	}
	doc, err := api.ReadContext(ctx, file, conf)
	if err != nil {
		if errors.Is(err, pdfcpu.ErrWrongPassword) {
			return fmt.Errorf("%w: 不支持加密 PDF，请先解密后比较: %w", errPDFInput, err)
		}
		return err
	}
	if doc.Encrypt != nil {
		return fmt.Errorf("%w: 不支持加密 PDF，请先解密后比较", errPDFInput)
	}
	if err := doc.EnsurePageCount(); err != nil {
		return err
	}
	if doc.PageCount < 1 || doc.PageCount > s.pdf.options.MaxPages {
		return fmt.Errorf("%w: 页数无效或超过限制 %d", errPDFLimit, s.pdf.options.MaxPages)
	}
	s.pdf.pageCount = doc.PageCount
	info := doc.DirectInfoDict
	if doc.Info != nil {
		info, err = doc.DereferenceDict(*doc.Info)
		if err != nil {
			return fmt.Errorf("读取 PDF 文档信息: %w", err)
		}
	}
	metadata := DocumentInfo{Number: 1}
	for _, field := range []struct {
		key   string
		value *string
	}{{"Title", &metadata.Title}, {"Author", &metadata.Author}, {"Subject", &metadata.Subject}, {"Creator", &metadata.Creator}} {
		if info[field.key] != nil {
			*field.value, err = doc.DereferenceStringOrHexLiteral(info[field.key], model.V10, nil)
			if err != nil {
				return fmt.Errorf("读取 PDF 文档信息 %s: %w", field.key, err)
			}
		}
	}
	s.input.Metadata = []DocumentInfo{metadata}
	ranges, err := ParsePageRanges(s.pdf.options.Pages)
	if err != nil {
		return err
	}
	s.pdf.visualPages = map[int]Page{}
	for number := 1; number <= doc.PageCount; number++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.pdf.options.documentSelection != nil && !pageSelected(ranges, number) {
			continue
		}
		_, _, attrs, err := doc.PageDict(ctx, number, false)
		if err != nil {
			return fmt.Errorf("读取第 %d 页: %w", number, err)
		}
		if attrs.Rotate%90 != 0 {
			return fmt.Errorf("%w: 页面旋转角度无效", errPDFInput)
		}
		s.pdf.rotations[number] = (attrs.Rotate%360 + 360) % 360
		if s.pdf.options.visualOnly && pageSelected(ranges, number) {
			box := attrs.CropBox
			if box == nil {
				box = attrs.MediaBox
			}
			if box == nil {
				return fmt.Errorf("%w: 页面缺少尺寸", errPDFInput)
			}
			width, height := box.Width()*25.4/72, box.Height()*25.4/72
			if !finitePDFNumber(width) || !finitePDFNumber(height) || width <= 0 || height <= 0 {
				return fmt.Errorf("%w: 页面尺寸无效", errPDFInput)
			}
			if s.pdf.rotations[number] == 90 || s.pdf.rotations[number] == 270 {
				width, height = height, width
			}
			s.pdf.visualPages[number] = Page{Number: number, Document: 1, PageInDocument: number,
				Width: width, Height: height, Rotation: s.pdf.rotations[number], Selected: true}
		}
	}
	return ctx.Err()
}

func (s *pdfSnapshot) render(ctx context.Context, number int, options Options) (*image.RGBA, error) {
	s.progress("render", number)
	if s.pdfium != nil {
		return s.renderPDFium(ctx, number, options)
	}
	page := strconv.Itoa(number)
	outputLimit := min(options.MaxPagePixels, (math.MaxInt64-(1<<20))/4)*4 + 1<<20
	data, log, err := runPDFTool(ctx, s.tools.render, outputLimit,
		"-f", page, "-l", page, "-singlefile", "-cropbox", "-png",
		"-r", strconv.FormatFloat(options.DPI, 'f', -1, 64), s.filename)
	if err != nil {
		return nil, err
	}
	s.settings.warn(log)
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width) > options.MaxPagePixels/int64(config.Height) {
		return nil, fmt.Errorf("%w: 实际渲染尺寸超过单页像素预算", errPDFLimit)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(decoded.Bounds())
	draw.Draw(img, img.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	s.whitenIgnoreRegions(img, number, options.DPI)
	return img, ctx.Err()
}

// whitenIgnoreRegions 将忽略区域遮为白色；坐标使用可见页面左上角毫米位置。
func (s *pdfSnapshot) whitenIgnoreRegions(img *image.RGBA, number int, dpi float64) {
	width, height := float64(img.Bounds().Dx()), float64(img.Bounds().Dy())
	scale := dpi / 25.4
	for _, region := range s.options.IgnoreRegions {
		if region.Page != 0 && region.Page != number {
			continue
		}
		// 先限制到图像范围，再转换为整数，避免极大坐标溢出。
		rect := image.Rect(
			int(math.Floor(min(region.X*scale, width))),
			int(math.Floor(min(region.Y*scale, height))),
			int(math.Ceil(min((region.X+region.Width)*scale, width))),
			int(math.Ceil(min((region.Y+region.Height)*scale, height))),
		).Intersect(img.Bounds())
		draw.Draw(img, rect, image.White, image.Point{}, draw.Src)
	}
}

func (s *pdfSnapshot) progress(stage string, page int) {
	s.options.progress(stage, s.name, page, s.pageCount)
}
