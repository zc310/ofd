//go:build (linux && !android) || darwin || windows

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/zc310/ofd/internal/fileutil"
	"github.com/zc310/ofd/internal/version"
	"github.com/zc310/ofd/pkg/compare"
)

var (
	errInput     = errors.New("请选择两份 OFD、PDF、PNG、JPEG、WebP 或 TXT 普通文件")
	errBusy      = errors.New("比较正在进行，请先取消或等待完成")
	errNoReport  = errors.New("请先完成这两份文件的比较")
	errOverwrite = errors.New("报告路径不能指向输入文档")
)

func imageFileName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp":
		return true
	default:
		return false
	}
}

func textFileName(name string) bool { return strings.EqualFold(filepath.Ext(name), ".txt") }

func standaloneInputs(paths [2]string) bool {
	return (imageFileName(paths[0]) && imageFileName(paths[1])) ||
		((textFileName(paths[0]) || textFileName(paths[1])) &&
			!strings.EqualFold(filepath.Ext(paths[0]), ".pdf") && !strings.EqualFold(filepath.Ext(paths[1]), ".pdf"))
}

func mixedTextInputs(paths [2]string) bool {
	if !textFileName(paths[0]) && !textFileName(paths[1]) {
		return false
	}
	document := paths[0]
	if textFileName(document) {
		document = paths[1]
	}
	ext := strings.ToLower(filepath.Ext(document))
	return ext == ".pdf" || ext == ".ofd"
}

type textComparisonOptions struct {
	mode  string
	pages string
}

func mixedImageInputs(paths [2]string) bool {
	document := paths[0]
	if imageFileName(paths[0]) {
		document = paths[1]
	} else if !imageFileName(paths[1]) {
		return false
	}
	ext := strings.ToLower(filepath.Ext(document))
	return ext == ".ofd" || ext == ".pdf"
}

type imageDocumentOptions struct {
	page int
	dpi  float64
}

func (o imageDocumentOptions) defaults() imageDocumentOptions {
	if o.page == 0 {
		o.page = 1
	}
	if o.dpi == 0 {
		o.dpi = 144
	}
	return o
}

// Desktop 保存当前窗口的输入和最后一次成功的比较结果。
type Desktop struct {
	mu                       sync.Mutex
	paths                    [2]string
	busy                     bool
	report                   *compare.Report
	reportPaths              [2]string // 最后一次成功比较的输入，与待比较文件分开保存。
	pdfBackend               string
	reportBackend            string
	imageDocument            imageDocumentOptions
	reportImageDocument      imageDocumentOptions
	textEncodings            [2]string
	reportTextEncodings      [2]string
	textComparison           textComparisonOptions
	reportTextComparison     textComparisonOptions
	documentComparison       documentComparisonOptions
	reportDocumentComparison documentComparisonOptions
	regionDisplay            regionDisplayOptions
	id                       uint64
}

func (d *Desktop) setFiles(slot int, paths []string) error {
	if slot < 0 || slot > 1 {
		return errInput
	}
	if err := validateInputFiles(paths); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	if len(paths) == 2 {
		slot = 0
	}
	copy(d.paths[slot:], paths)
	return nil
}

func validateInputFiles(paths []string) error {
	if len(paths) == 0 || len(paths) > 2 {
		return errInput
	}
	for _, path := range paths {
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".ofd" && ext != ".pdf" && !imageFileName(path) && !textFileName(path) {
			return errInput
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errInput
		}
	}
	return nil
}

// clearFiles 开始准备新一组比较，清空文件选择和上次报告。
func (d *Desktop) clearFiles() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.paths, d.reportPaths = [2]string{}, [2]string{}
	d.report = nil
	d.imageDocument = imageDocumentOptions{}
	d.textEncodings = [2]string{}
	d.textComparison = textComparisonOptions{}
	d.documentComparison = documentComparisonOptions{}
	d.regionDisplay = regionDisplayOptions{}
	return nil
}

func (d *Desktop) reportMatchesInputs() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report == nil || d.paths != d.reportPaths {
		return false
	}
	for _, input := range d.report.Inputs {
		if input.Format == "pdf" && d.backend() != d.reportBackend {
			return false
		}
	}
	if d.report.Text != nil {
		encodings := d.textEncodingOptions()
		for i := range d.report.Inputs {
			if d.report.Inputs[i].Format == "txt" && encodings[i] != d.reportTextEncodings[i] {
				return false
			}
		}
		effective := func(options textComparisonOptions) textComparisonOptions {
			if !mixedTextInputs(d.paths) {
				options.pages = ""
			}
			if options.mode == "" {
				options.mode = "strict"
				if mixedTextInputs(d.paths) {
					options.mode = "content"
				}
			}
			return options
		}
		return effective(d.textComparison) == effective(d.reportTextComparison)
	}
	regions := d.regionDisplay.defaults()
	if regions.minPixels != d.report.Options.MinRegionPixels || regions.minDensity != d.report.Options.MinRegionDensity {
		return false
	}
	if d.report.Image == nil {
		current, err := d.documentComparison.settings()
		if err != nil {
			return false
		}
		published, err := d.reportDocumentComparison.settings()
		if err != nil || current.DPI != published.DPI {
			return false
		}
		if current.PageSelection == nil || published.PageSelection == nil {
			return current.PageSelection == published.PageSelection
		}
		return *current.PageSelection == *published.PageSelection
	}
	return d.report.Image == nil || d.report.Image.DocumentInput == 0 ||
		d.imageDocument.defaults() == d.reportImageDocument
}

func (d *Desktop) TextComparisonOptions() textComparisonOptions {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textComparison
}

func (d *Desktop) setTextComparisonOptions(mode, pages string) error {
	selected, err := compare.NormalizeDocumentPairOptions(compare.DocumentPairOptions{TextMode: mode, TextPages: pages})
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.textComparison = textComparisonOptions{mode: selected.TextMode, pages: selected.TextPages}
	return nil
}

// 编辑期间保留未完成的页码范围，开始比较时由引擎统一校验，避免误用旧范围。
func (d *Desktop) editTextPages(pages string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.textComparison.pages = pages
	_, err := compare.NormalizeDocumentPairOptions(compare.DocumentPairOptions{TextPages: pages})
	return err
}

// textEncodingOptions 在持有会话锁时读取，空值统一为 auto。
func (d *Desktop) textEncodingOptions() [2]string {
	values := d.textEncodings
	for i := range values {
		if values[i] == "" {
			values[i] = "auto"
		}
	}
	return values
}

func (d *Desktop) TextEncodings() [2]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.textEncodingOptions()
}

func (d *Desktop) setTextEncodings(values [2]string) error {
	selected, err := compare.NormalizeDocumentPairOptions(compare.DocumentPairOptions{TextEncodings: values})
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.textEncodings = selected.TextEncodings
	return nil
}

func (d *Desktop) imageDocumentOptions() imageDocumentOptions {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.imageDocument.defaults()
}

func (d *Desktop) setImageDocumentOptions(page int, dpi float64) error {
	selected, err := compare.NormalizeDocumentPairOptions(compare.DocumentPairOptions{DocumentPage: page, DPI: dpi})
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.imageDocument = imageDocumentOptions{page: selected.DocumentPage, dpi: selected.DPI}
	return nil
}

// backend 在持有会话锁时读取当前选择，零值对应默认后端。
func (d *Desktop) backend() string {
	if d.pdfBackend == "" {
		return "poppler"
	}
	return d.pdfBackend
}

func (d *Desktop) setPDFBackend(backend string) error {
	if _, err := compare.NormalizePDFOptions(compare.PDFOptions{Backend: backend}); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.pdfBackend = backend
	return nil
}

func (d *Desktop) PDFBackend() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.backend()
}

// Names 返回基准版和对比版的文件名。
func (d *Desktop) Names() [2]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	names := d.paths
	for i, path := range names {
		if path != "" {
			names[i] = filepath.Base(path)
		}
	}
	return names
}

// selectionDirectory 优先使用当前侧文件的目录，当前侧为空时使用另一侧。
// 末尾保留路径分隔符，让文件选择框将其视为目录而非预选文件名。
func (d *Desktop) selectionDirectory(slot int) string {
	if slot < 0 || slot >= len(d.paths) {
		return ""
	}
	d.mu.Lock()
	path := d.paths[slot]
	if path == "" {
		path = d.paths[1-slot]
	}
	d.mu.Unlock()
	if path == "" {
		return ""
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	separator := string(os.PathSeparator)
	return strings.TrimSuffix(filepath.Dir(absolute), separator) + separator
}

func (d *Desktop) absolutePaths() ([2]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	paths := d.paths
	for i, path := range paths {
		var err error
		paths[i], err = filepath.Abs(path)
		if err != nil {
			return [2]string{}, err
		}
	}
	return paths, nil
}

// Swap 交换待比较文件的两侧，保留上次成功的报告。
func (d *Desktop) Swap() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.paths[0], d.paths[1] = d.paths[1], d.paths[0]
	d.textEncodings[0], d.textEncodings[1] = d.textEncodings[1], d.textEncodings[0]
	d.documentComparison = d.documentComparison.swapped()
	return nil
}

func (d *Desktop) compare(ctx context.Context, progress func(compare.PDFProgress)) (uint64, error) {
	d.mu.Lock()
	paths := d.paths
	if d.busy {
		d.mu.Unlock()
		return 0, errBusy
	}
	if paths[0] == "" || paths[1] == "" {
		d.mu.Unlock()
		return 0, errInput
	}
	documentOptions := d.documentComparison.defaults()
	var documentSettings compare.DocumentPairOptions
	if documentInputs(paths) {
		var err error
		documentSettings, err = documentOptions.settings()
		if err != nil {
			d.mu.Unlock()
			return 0, err
		}
	}
	d.busy = true
	backend := d.backend()
	imageOptions := d.imageDocument.defaults()
	textEncodings := d.textEncodingOptions()
	textOptions := d.textComparison
	regions := d.regionDisplay.defaults()
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		d.busy = false
		d.mu.Unlock()
	}()
	dpi := imageOptions.dpi
	if documentInputs(paths) {
		dpi = documentSettings.DPI
	}
	report, err := compare.DocumentPair(ctx, paths[0], paths[1], &compare.DocumentPairOptions{
		PDFBackend: backend, OnProgress: progress, DocumentPage: imageOptions.page, DPI: dpi, TextEncodings: textEncodings,
		TextMode: textOptions.mode, TextPages: textOptions.pages,
		PageSelection:   documentSettings.PageSelection,
		MinRegionPixels: regions.minPixels, MinRegionDensity: regions.minDensity,
	})
	if err != nil {
		return 0, err
	}
	for i := range report.Inputs {
		report.Inputs[i].Name = filepath.Base(paths[i])
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	d.id++
	d.report = report
	d.reportPaths = paths
	d.reportBackend = backend
	d.reportImageDocument = imageOptions
	d.reportTextEncodings = textEncodings
	d.reportTextComparison = textOptions
	d.reportDocumentComparison = documentOptions
	return d.id, nil
}

// result 返回发布后不再修改的结果，原生视图与导出共用同一份数据。
func (d *Desktop) result(id uint64) (*compare.Report, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report == nil || id != d.id {
		return nil, errNoReport
	}
	return d.report, nil
}

func (d *Desktop) save(id uint64, path string) error {
	return d.saveLanguage(id, path, "")
}

func writePageDiffHTML(w io.Writer, report *compare.Report) error {
	return compare.WriteHTMLReport(w, report, compare.HTMLReportOptions{
		GeneratorName:    "PageDiff",
		GeneratorVersion: "v" + version.Version,
		GeneratorURL:     projectURL,
	})
}

func (d *Desktop) saveLanguage(id uint64, path, language string) error {
	d.mu.Lock()
	if d.report == nil || id != d.id {
		d.mu.Unlock()
		return errNoReport
	}
	for _, input := range [4]string{d.paths[0], d.paths[1], d.reportPaths[0], d.reportPaths[1]} {
		if input == "" {
			continue
		}
		if fileutil.SamePath(input, path) {
			d.mu.Unlock()
			return errOverwrite
		}
	}
	// 只复制报告头和选项；发布后的比较数据保持只读，导出语言不写回窗口结果。
	report := *d.report
	if language != "" {
		report.Options.Language = language
	}
	d.mu.Unlock()
	f, err := os.CreateTemp(filepath.Dir(path), ".pagediff-*.html")
	if err != nil {
		return err
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	if err := writePageDiffHTML(f, &report); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("%s: %w", tr("saveReport"), err)
	}
	return nil
}
