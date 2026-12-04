//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"strings"

	"github.com/zc310/ofd/pkg/compare"
)

func documentInputs(paths [2]string) bool {
	for _, path := range paths {
		if !strings.HasSuffix(strings.ToLower(path), ".ofd") && !strings.HasSuffix(strings.ToLower(path), ".pdf") {
			return false
		}
	}
	return true
}

type documentComparisonOptions struct {
	mode  string
	pages [2]string
	pairs string
	dpi   float64
}

func (o documentComparisonOptions) defaults() documentComparisonOptions {
	if o.mode == "" {
		o.mode = "all"
	}
	if o.dpi == 0 {
		o.dpi = 144
	}
	return o
}

func (o documentComparisonOptions) settings() (compare.DocumentPairOptions, error) {
	o = o.defaults()
	settings := compare.DocumentPairOptions{DPI: o.dpi}
	switch o.mode {
	case "all":
	case "ranges":
		settings.PageSelection = &compare.DocumentPageSelection{Mode: o.mode, Pages: o.pages}
	case "pairs":
		settings.PageSelection = &compare.DocumentPageSelection{Mode: o.mode, Pairs: o.pairs}
	default:
		return settings, fmt.Errorf("%w: 文档选页模式无效: %s", compare.ErrDocumentSelection, o.mode)
	}
	return compare.NormalizeDocumentPairOptions(settings)
}

func (d *Desktop) documentOptions() documentComparisonOptions {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.documentComparison.defaults()
}

// 编辑期间保留无效草稿，开始比较时再次校验，避免误用旧参数。
func (d *Desktop) editDocumentOptions(options documentComparisonOptions) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.busy {
		return errBusy
	}
	d.documentComparison = options
	_, err := options.settings()
	return err
}

func (d *Desktop) setDocumentOptions(settings compare.DocumentPairOptions) error {
	settings, err := compare.NormalizeDocumentPairOptions(settings)
	if err != nil {
		return err
	}
	options := documentComparisonOptions{dpi: settings.DPI}
	if selection := settings.PageSelection; selection != nil {
		options.mode, options.pages, options.pairs = selection.Mode, selection.Pages, selection.Pairs
	}
	return d.editDocumentOptions(options)
}

func (o documentComparisonOptions) swapped() documentComparisonOptions {
	o.pages[0], o.pages[1] = o.pages[1], o.pages[0]
	if o.pairs != "" {
		parts := strings.Split(o.pairs, ",")
		for i, part := range parts {
			if before, after, ok := strings.Cut(part, ":"); ok {
				parts[i] = after + ":" + before
			}
		}
		o.pairs = strings.Join(parts, ",")
	}
	return o
}
