package compare

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func textDocumentPair(ctx context.Context, paths []string, texts [2]bool, selected DocumentPairOptions) (*Report, error) {
	selected, err := NormalizeDocumentPairOptions(selected)
	if err != nil {
		return nil, err
	}
	if selected.TextMode == "" {
		selected.TextMode = "content"
	}
	options, err := normalizeOptions(Options{Pages: selected.TextPages, pagesOnly: true, progress: selected.OnProgress})
	if err != nil {
		return nil, err
	}
	document := 0
	if texts[0] {
		document = 1
	}
	report := newReport(paths, options)
	report.Text = &TextSettings{Normalization: "bom-and-line-endings", Encodings: selected.TextEncodings,
		Mode: selected.TextMode, DocumentInput: document + 1, DocumentPages: selected.TextPages}
	if selected.TextMode == "content" {
		report.Text.Normalization = "layout-whitespace-and-line-breaks"
	}
	report.CrossFormat = true
	var doc *snapshot
	if strings.EqualFold(filepath.Ext(paths[document]), ".pdf") {
		pdf, err := NormalizePDFOptions(PDFOptions{Options: options, Profile: "regression", Backend: selected.PDFBackend, OnProgress: selected.OnProgress})
		if err != nil {
			return nil, err
		}
		options = pdf.Options
		report.PDF = newPDFSettings(pdf)
		report.PDF.TextNormalization = "positioned_lines"
		pdf.progress("tools", "", 0, 0)
		tools, err := discoverPDFTools(ctx, true, false, pdf.Backend, report.PDF)
		if err != nil {
			return nil, err
		}
		defer tools.close()
		doc, err = openPDFSnapshot(ctx, paths[document], pdf, tools, report.PDF)
		if err != nil {
			return nil, err
		}
	} else {
		doc, err = openSnapshot(ctx, paths[document], options)
		if err != nil {
			return nil, err
		}
	}
	defer doc.close()
	report.Inputs[document] = doc.input
	report.Inputs[1-document], err = openTextSnapshot(ctx, paths[1-document], selected.TextEncodings[1-document], options)
	if err != nil {
		return nil, err
	}
	source, empty, err := documentTextSource(ctx, doc.input)
	if err != nil {
		return nil, err
	}
	report.Text.EmptyPages = empty
	report.Inputs[document].Text = source
	if selected.TextMode == "content" {
		for i := range report.Inputs {
			if err := prepareTextContent(ctx, report.Inputs[i].Text); err != nil {
				return nil, err
			}
		}
	}
	if selected.OnProgress != nil {
		selected.OnProgress(PDFProgress{Stage: "compare"})
	}
	result, err := compareTextSources(ctx, report.Inputs[0].Text, report.Inputs[1].Text)
	if err != nil {
		return nil, err
	}
	equal := result.Changes == 0
	report.Comparisons = []Comparison{{Target: 2, Equal: equal, PagesEqual: equal, Text: result}}
	// 文本报告不渲染；页码范围只应用于文档，原始页面列表仍保留全局编号。
	report.Options = options
	report.Options.progress, report.Options.dataBudget, report.Options.images = nil, nil, nil
	report.Options.DPI, report.Options.PageMatch = 0, ""
	if err := reserveData(options, report.Text); err != nil {
		return nil, err
	}
	for _, input := range report.Inputs {
		if err := reserveData(options, input.Text); err != nil {
			return nil, err
		}
	}
	if err := reserveData(options, result); err != nil {
		return nil, err
	}
	if report.PDF != nil {
		if err := reserveData(options, report.PDF); err != nil {
			return nil, err
		}
	}
	return report, ctx.Err()
}

func documentTextSource(ctx context.Context, input Input) (*TextSource, []int, error) {
	source := &TextSource{Encoding: "document-text", Lines: []TextLine{}}
	var empty []int
	offset, size := 0, 0
	hasText := false
	selected := 0
	for _, page := range input.Pages {
		if !page.Selected {
			continue
		}
		selected++
		text := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(page.Text)
		if strings.TrimSpace(text) == "" {
			empty = append(empty, page.Number)
		} else {
			hasText = true
		}
		// 页面边界与物理折行在原文视图保留为 LF，内容模式再按书写规则连接。
		if selected > 1 && len(source.Lines) > 0 {
			last := &source.Lines[len(source.Lines)-1]
			if !strings.HasSuffix(last.Text, "\n") {
				last.Text += "\n"
				last.End++
				offset++
				size++
				if size > maxPlainTextBytes {
					return nil, nil, fmt.Errorf("%w: 提取全文超过 8 MiB", errTextInput)
				}
			}
		}
		for text != "" {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			n := strings.IndexByte(text, '\n') + 1
			if n == 0 {
				n = len(text)
			}
			part := text[:n]
			size += len(part)
			if size > maxPlainTextBytes || len(source.Lines) >= maxPlainTextLines {
				return nil, nil, fmt.Errorf("%w: 提取全文超过 8 MiB 或 100000 行", errTextInput)
			}
			if !utf8.ValidString(part) || strings.ContainsRune(part, 0) {
				return nil, nil, fmt.Errorf("%w: 提取文字含无效 Unicode 或 NUL", errTextInput)
			}
			end := offset + utf8.RuneCountInString(part)
			source.Lines = append(source.Lines, TextLine{Number: len(source.Lines) + 1, Start: offset, End: end, Text: part, Page: page.Number})
			offset, text = end, text[n:]
		}
	}
	if !hasText {
		return nil, nil, fmt.Errorf("%w: 所选文档页没有可提取文字；扫描件或轮廓文字需要 OCR，当前不支持", errTextInput)
	}
	return source, empty, ctx.Err()
}
