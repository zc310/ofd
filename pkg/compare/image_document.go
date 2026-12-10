package compare

import (
	"context"
	"fmt"
	"image"
	"path/filepath"
	"strconv"
	"strings"
)

func imageDocumentPair(ctx context.Context, paths []string, pictures [2]bool, selected DocumentPairOptions) (*Report, error) {
	selected, err := NormalizeDocumentPairOptions(selected)
	if err != nil {
		return nil, err
	}
	document := 0
	if pictures[0] {
		document = 1
	}
	options := Options{Visual: true, PageMatch: "number", DPI: selected.DPI, pagesOnly: true,
		visualOnly: true, previewUnchanged: true, progress: selected.OnProgress,
		MinRegionPixels: selected.MinRegionPixels, MinRegionDensity: selected.MinRegionDensity}
	pdf, err := NormalizePDFOptions(PDFOptions{Options: options, Profile: "regression",
		Backend: selected.PDFBackend, OnProgress: selected.OnProgress})
	if err != nil {
		return nil, err
	}
	options = pdf.Options
	var settings *PDFSettings
	var tools pdfTools
	isPDF := strings.EqualFold(filepath.Ext(paths[document]), ".pdf")
	if isPDF {
		settings = newPDFSettings(pdf)
		settings.TextNormalization = "not_applicable"
		pdf.progress("tools", "", 0, 0)
		tools, err = discoverPDFTools(ctx, false, true, pdf.Backend, settings)
		if err != nil {
			return nil, err
		}
		defer tools.close()
	}
	var versions map[string]string
	if settings != nil {
		versions = settings.Tools
	}
	env, err := collectEnvironment(ctx, true, !isPDF, versions)
	if err != nil {
		return nil, err
	}
	env.Renderers["Image"] = imageDecoderLabel(env.GoVersion)
	if settings != nil {
		applyPDFEnvironment(settings, env)
	}
	remaining := options.MaxTotalPixels
	var inputs [2]*snapshot
	for i, path := range paths {
		switch {
		case pictures[i]:
			inputs[i], err = openImageSnapshot(ctx, path, options, &remaining)
		case isPDF:
			pdf.Pages = strconv.Itoa(selected.DocumentPage)
			inputs[i], err = openPDFSnapshot(ctx, path, pdf, tools, settings)
		default:
			documentOptions := options
			documentOptions.Pages = strconv.Itoa(selected.DocumentPage)
			inputs[i], err = openSnapshot(ctx, path, documentOptions)
		}
		if err != nil {
			return nil, fmt.Errorf("读取 %q: %w", path, err)
		}
		defer inputs[i].close()
	}
	numbers := [2]int{1, 1}
	numbers[document] = selected.DocumentPage
	var pixels [2]*image.RGBA
	for i, s := range inputs {
		pixels[i], err = renderPage(ctx, s, numbers[i], options, &remaining)
		if err != nil {
			return nil, err
		}
		// 报告使用实际渲染的像素尺寸，不从毫米反推图片或最终输出的大小。
		page := &s.input.Pages[numbers[i]-1]
		page.PixelWidth, page.PixelHeight = pixels[i].Bounds().Dx(), pixels[i].Bounds().Dy()
	}
	if options.progress != nil {
		options.progress(PDFProgress{Stage: "compare"})
	}
	pixelOptions := options
	pixelOptions.DPI = 0
	visual, err := compareImageVisual(ctx, pixels[0], pixels[1], pixelOptions)
	if err != nil {
		return nil, err
	}
	page := PageChange{Before: numbers[0], After: numbers[1], Status: "unchanged",
		Match: PageMatchInfo{Method: "manual"}, Visual: visual,
		SizeChanged: pixels[0].Bounds().Size() != pixels[1].Bounds().Size()}
	comparison := Comparison{Target: 2, Equal: visual.ChangedPixels == 0 && !page.SizeChanged}
	comparison.PagesEqual = comparison.Equal
	if !comparison.Equal {
		page.Status = "modified"
		comparison.Summary.PagesModified = 1
	}
	if visual.ChangedPixels > 0 {
		comparison.Summary.VisualPagesChanged = 1
	}
	comparison.Pages = []PageChange{page}
	report := newReport(paths, options)
	report.Image = &ImageSettings{Alignment: "top-left", Background: "white",
		DocumentInput: document + 1, DocumentPage: selected.DocumentPage}
	report.PDF, report.Environment, report.CrossFormat = settings, env, true
	report.Inputs[0], report.Inputs[1] = inputs[0].input, inputs[1].input
	report.Comparisons = []Comparison{comparison}
	if err := reserveData(options, []any{env, report.Image, comparison}); err != nil {
		return nil, err
	}
	return report, ctx.Err()
}
