//go:build (linux && !android) || darwin || windows

// PageDiff 在原生窗口中比较文档、图片或 TXT 文本并导出离线报告。
package main

import (
	"flag"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/zc310/ofd/internal/version"
	"github.com/zc310/ofd/pkg/compare"
)

func main() {
	os.Exit(command(os.Args[1:], os.Stdout, os.Stderr, launch))
}

func command(args []string, out, diagnostics io.Writer, start func([]string, compare.DocumentPairOptions) error) int {
	usage := tr("usage")
	flags := flag.NewFlagSet("pagediff", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var help, showVersion bool
	flags.BoolVar(&help, "help", false, "")
	flags.BoolVar(&help, "h", false, "")
	flags.BoolVar(&showVersion, "version", false, "")
	flags.BoolVar(&showVersion, "v", false, "")
	page := flags.Int("page", 1, "")
	dpi := flags.Float64("dpi", 144, "")
	encodingBefore := flags.String("encoding-before", "auto", "")
	encodingAfter := flags.String("encoding-after", "auto", "")
	textMode := flags.String("text-mode", "", "")
	textPages := flags.String("text-pages", "", "")
	beforePages := flags.String("pages-before", "", "")
	afterPages := flags.String("pages-after", "", "")
	pagePairs := flags.String("page-pairs", "", "")
	if err := flags.Parse(args); err != nil {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	if help {
		fmt.Fprintln(out, usage)
		return 0
	}
	if showVersion {
		fmt.Fprintln(out, "PageDiff v"+version.Version)
		return 0
	}
	paths := flags.Args()
	invalid := len(paths) != 0 && len(paths) != 2
	var rangesSet, pairsSet bool
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "pages-before" || f.Name == "pages-after" {
			rangesSet = true
		}
		if f.Name == "page-pairs" {
			pairsSet = true
		}
	})
	var selection *compare.DocumentPageSelection
	if rangesSet {
		selection = &compare.DocumentPageSelection{Mode: "ranges", Pages: [2]string{*beforePages, *afterPages}}
	}
	if pairsSet {
		selection = &compare.DocumentPageSelection{Mode: "pairs", Pairs: *pagePairs}
		if rangesSet {
			invalid = true
		}
	}
	if *page < 1 || *dpi < 10 || math.IsNaN(*dpi) || math.IsInf(*dpi, 0) {
		invalid = true
	}
	selected, err := compare.NormalizeDocumentPairOptions(compare.DocumentPairOptions{
		DocumentPage: *page, DPI: *dpi, TextEncodings: [2]string{*encodingBefore, *encodingAfter},
		TextMode: *textMode, TextPages: *textPages,
		PageSelection: selection,
	})
	if err != nil {
		invalid = true
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "page" && (len(paths) != 2 || !mixedImageInputs([2]string{paths[0], paths[1]})) {
			invalid = true
		}
		if f.Name == "dpi" && (len(paths) != 2 || (!mixedImageInputs([2]string{paths[0], paths[1]}) && !documentInputs([2]string{paths[0], paths[1]}))) {
			invalid = true
		}
		if (f.Name == "pages-before" || f.Name == "pages-after" || f.Name == "page-pairs") &&
			(len(paths) != 2 || !documentInputs([2]string{paths[0], paths[1]})) {
			invalid = true
		}
		if f.Name == "encoding-before" && (len(paths) != 2 || !textFileName(paths[0])) {
			invalid = true
		}
		if f.Name == "encoding-after" && (len(paths) != 2 || !textFileName(paths[1])) {
			invalid = true
		}
		if f.Name == "text-mode" && (len(paths) != 2 || (!textFileName(paths[0]) && !textFileName(paths[1]))) {
			invalid = true
		}
		if f.Name == "text-pages" && (len(paths) != 2 || !mixedTextInputs([2]string{paths[0], paths[1]})) {
			invalid = true
		}
	})
	if invalid {
		fmt.Fprintln(diagnostics, usage)
		return 2
	}
	if err := start(paths, selected); err != nil {
		fmt.Fprintln(diagnostics, err)
		return 1
	}
	return 0
}
