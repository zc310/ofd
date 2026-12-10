//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/zc310/ofd/pkg/compare"
)

// completedHistory 从已发布报告读取条件，不使用可能已被编辑的待比较草稿。
func (d *Desktop) completedHistory(id uint64, at time.Time) (historyEntry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.report == nil || id != d.id {
		return historyEntry{}, errNoReport
	}
	entry := historyEntry{Paths: d.reportPaths, Time: at, Options: &historyOptions{}}
	for i, path := range entry.Paths {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return historyEntry{}, err
		}
		entry.Paths[i] = absolute
	}
	report, options := d.report, entry.Options
	if report.Text == nil {
		options.MinRegionPixels, options.MinRegionDensity = report.Options.MinRegionPixels, report.Options.MinRegionDensity
	}
	for _, input := range report.Inputs {
		if input.Format == "pdf" && report.PDF != nil {
			options.PDFBackend = report.PDF.Backend
		}
	}
	switch {
	case report.Text != nil:
		options.TextMode = report.Text.Mode
		if report.Text.DocumentInput != 0 {
			options.TextPages = report.Text.DocumentPages
		}
		for i, input := range report.Inputs {
			if input.Format == "txt" {
				options.TextEncodings[i] = d.reportTextEncodings[i]
			}
		}
	case report.Image != nil:
		if report.Image.DocumentInput != 0 {
			options.DocumentPage, options.DPI = report.Image.DocumentPage, report.Options.DPI
		}
	default:
		options.Mode, options.DPI = "all", report.Options.DPI
		if selection := report.PageSelection; selection != nil {
			options.Mode, options.Pages, options.Pairs = selection.Mode, selection.Pages, selection.Pairs
		}
	}
	return entry, nil
}

func (options historyOptions) settings() (compare.DocumentPairOptions, error) {
	selected, err := (documentComparisonOptions{
		mode: options.Mode, pages: options.Pages, pairs: options.Pairs, dpi: options.DPI,
	}).settings()
	if err != nil {
		return selected, err
	}
	selected.DocumentPage, selected.TextMode = options.DocumentPage, options.TextMode
	selected.TextPages, selected.TextEncodings = options.TextPages, options.TextEncodings
	regions := (regionDisplayOptions{minPixels: options.MinRegionPixels, minDensity: options.MinRegionDensity}).defaults()
	selected.MinRegionPixels, selected.MinRegionDensity = regions.minPixels, regions.minDensity
	if options.PDFBackend != "" {
		pdf, err := compare.NormalizePDFOptions(compare.PDFOptions{Backend: options.PDFBackend})
		if err != nil {
			return selected, err
		}
		selected.PDFBackend = pdf.Backend
	}
	return compare.NormalizeDocumentPairOptions(selected)
}

// restoreHistory 全部校验通过后一起恢复文件与条件，旧报告继续保留。
func (d *Desktop) restoreHistory(entry historyEntry) error {
	var options historyOptions
	if entry.Options != nil {
		options = *entry.Options
	}
	settings, err := options.settings()
	if err != nil {
		return err
	}
	if err := validateInputFiles(entry.Paths[:]); err != nil {
		return err
	}
	document := documentComparisonOptions{mode: "all", dpi: settings.DPI}
	if selection := settings.PageSelection; selection != nil {
		document.mode, document.pages, document.pairs = selection.Mode, selection.Pages, selection.Pairs
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.paths = entry.Paths
	d.documentComparison = document
	d.imageDocument = imageDocumentOptions{page: settings.DocumentPage, dpi: settings.DPI}
	d.textEncodings = settings.TextEncodings
	d.textComparison = textComparisonOptions{mode: settings.TextMode, pages: settings.TextPages}
	d.regionDisplay = regionDisplayOptions{minPixels: settings.MinRegionPixels, minDensity: settings.MinRegionDensity}
	if settings.PDFBackend != "" {
		d.pdfBackend = settings.PDFBackend
	}
	return nil
}

func (entry historyEntry) summary() string {
	if entry.Options == nil {
		return tr("historyMissingOptions")
	}
	options := *entry.Options
	var parts []string
	switch {
	case documentInputs(entry.Paths):
		document := documentComparisonOptions{mode: options.Mode, pages: options.Pages, pairs: options.Pairs, dpi: options.DPI}
		if document.mode == "ranges" {
			before, after := options.Pages[0], options.Pages[1]
			if before == "" {
				before = tr("allPages")
			}
			if after == "" {
				after = tr("allPages")
			}
			parts = append(parts, tr("historyRanges", "before", before, "after", after), fmt.Sprintf("%g DPI", document.defaults().dpi))
		} else {
			parts = append(parts, documentOptionsSummary(document))
		}
	case textFileName(entry.Paths[0]) || textFileName(entry.Paths[1]):
		mode := "textStrictMode"
		if options.TextMode == "content" || (options.TextMode == "" && mixedTextInputs(entry.Paths)) {
			mode = "textContentMode"
		}
		parts = append(parts, tr("textMode")+": "+tr(mode))
		if mixedTextInputs(entry.Paths) {
			pages := options.TextPages
			if pages == "" {
				pages = tr("allPages")
			}
			parts = append(parts, tr("textDocumentPages")+": "+pages)
		}
		for i, label := range []string{"baselineEncoding", "targetEncoding"} {
			if textFileName(entry.Paths[i]) {
				encoding := options.TextEncodings[i]
				if encoding == "" {
					encoding = "auto"
				}
				parts = append(parts, tr(label)+": "+encoding)
			}
		}
	case mixedImageInputs(entry.Paths):
		parts = append(parts, tr("documentPage")+": "+strconv.Itoa(options.DocumentPage), fmt.Sprintf("%g DPI", options.DPI))
	default:
		parts = append(parts, tr("imageScope"))
	}
	if options.PDFBackend != "" {
		parts = append(parts, tr("pdfBackend")+": "+options.PDFBackend)
	}
	if visualInputs(entry.Paths) {
		regions := (regionDisplayOptions{minPixels: options.MinRegionPixels, minDensity: options.MinRegionDensity}).defaults()
		parts = append(parts, tr("regionDisplaySettings", "pixels", regions.minPixels, "density", fmt.Sprintf("%g%%", regions.minDensity*100)))
	}
	return strings.Join(parts, " · ")
}
