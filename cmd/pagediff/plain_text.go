//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

func (w *window) drawTextEncodingOptions(c *ui.Context, busy bool) {
	values := w.session.TextEncodings()
	names := w.session.Names()
	selected := w.session.TextComparisonOptions()
	ui.Row(c).FillWidth().Padding(0, 16).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
		for i, label := range []string{"baselineEncoding", "targetEncoding"} {
			if !textFileName(names[i]) {
				continue
			}
			ui.Text(c, tr(label)).FontSize(12).TextColor(reportHeaderMuted(c.Theme().Dark))
			if ui.Select(c.Key(fmt.Sprintf("text-encoding-%d", i)), &values[i],
				[]string{"auto", "utf-8", "utf-16le", "utf-16be", "gb18030"}).
				Width(150).Label(tr(label)).Disabled(busy).Changed() {
				if err := w.session.setTextEncodings(values); err != nil {
					w.status = errorMessage(err)
				} else {
					w.inputsReady()
				}
			}
		}
		mode := 0
		if selected.mode == "content" || (selected.mode == "" && mixedTextInputs(names)) {
			mode = 1
		}
		if ui.Segmented(c.Key("text-mode"), &mode, tr("textStrictMode"), tr("textContentMode")).
			Label(tr("textMode")).Disabled(busy).Changed() {
			if err := w.session.setTextComparisonOptions([]string{"strict", "content"}[mode], selected.pages); err != nil {
				w.status = errorMessage(err)
			} else {
				w.inputsReady()
			}
		}
		if mixedTextInputs(names) {
			w.drawTextPageRange(c, busy, selected)
		}
	})
}

func (w *window) drawTextPageRange(c *ui.Context, busy bool, selected textComparisonOptions) {
	container := ui.Row(c.Key("text-pages")).Gap(6).AlignItems(ui.Center)
	draft := ui.Local(container, "draft", func() string { return selected.pages })
	previous := ui.Local(container, "previous", func() string { return selected.pages })
	if *previous != selected.pages {
		*draft, *previous = selected.pages, selected.pages
	}
	container.Children(func() {
		ui.Text(c, tr("textDocumentPages")).FontSize(12).TextColor(reportHeaderMuted(c.Theme().Dark))
		input := ui.TextInput(c, draft).Width(100).Placeholder(tr("allPages")).Label(tr("textDocumentPages")).Disabled(busy)
		if input.Changed() {
			*previous = *draft
			if err := w.session.editTextPages(*draft); err != nil {
				w.status = errorMessage(err)
			} else {
				w.inputsReady()
			}
		}
	})
}

type nativeTextRow struct {
	block  int
	row    compare.TextRow
	hidden int
}

func (v *nativeReport) rebuildTextRows() {
	v.textRows = nil
	for i, block := range v.comparison().Text.Blocks {
		if block.Folded && !v.textExpanded {
			v.textRows = append(v.textRows, nativeTextRow{block: i, hidden: len(block.Rows)})
			continue
		}
		for _, row := range block.Rows {
			v.textRows = append(v.textRows, nativeTextRow{block: i, row: row})
		}
	}
}

func (v *nativeReport) stepText(direction int) {
	v.textRaw = false
	blocks := v.comparison().Text.Blocks
	if len(blocks) == 0 {
		return
	}
	start := v.textBlock
	if start < 0 {
		start = -1
		if direction < 0 {
			start = 0
		}
	}
	for offset := 1; offset <= len(blocks); offset++ {
		i := ((start+direction*offset)%len(blocks) + len(blocks)) % len(blocks)
		if blocks[i].Equal {
			continue
		}
		v.textBlock = i
		for n, row := range v.textRows {
			if row.block == i {
				v.textList.ScrollTo(n, ui.Center)
				break
			}
		}
		return
	}
}

func sourceContent(source *compare.TextSource) string {
	var b strings.Builder
	for _, line := range source.Lines {
		b.WriteString(line.Text)
	}
	return b.String()
}

func (v *nativeReport) drawPlainText(c *ui.Context) {
	result := v.comparison().Text
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(8).Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			ui.Text(c, reportVerdict(v.report)).Bold()
			ui.Text(c, tr("textChangesCount", "count", result.Changes)).TextColor(c.Theme().TextMuted)
			ui.Row(c).Grow(1)
			if ui.Button(c, tr("previousDifference")).Disabled(result.Changes == 0).Clicked() {
				v.stepText(-1)
			}
			if ui.Button(c, tr("nextDifference")).Disabled(result.Changes == 0).Clicked() {
				v.stepText(1)
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			if ui.Checkbox(c, &v.textExpanded, tr("expandEqualText")).Changed() {
				v.rebuildTextRows()
			}
			key := "textLineSummary"
			if v.report.Text.Mode == "content" {
				key = "textUnitSummary"
			}
			ui.Text(c, tr(key, "added", result.Added, "removed", result.Removed, "modified", result.Modified)).
				TextColor(c.Theme().TextMuted)
			ui.Checkbox(c, &v.textRaw, tr("showRawText"))
		})
		if len(v.report.Text.EmptyPages) > 0 {
			ui.Text(c, tr("textEmptyPages", "pages", nativePageNumbers(v.report.Text.EmptyPages))).
				Wrap().TextColor(c.Theme().Warning)
		}
		if result.Coarse {
			ui.Text(c, tr("textCoarse")).Wrap().TextColor(c.Theme().Warning)
		}
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			for i, input := range v.report.Inputs {
				ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(8).Children(func() {
					label := input.Text.Encoding
					if input.Format != "txt" {
						label = strings.ToUpper(input.Format)
					}
					ui.Text(c, input.Name+" · "+label).Grow(1).MinWidth(0).SingleLine()
					label = "copyBaselineText"
					if i == 1 {
						label = "copyTargetText"
					}
					if ui.Button(c, tr(label)).Clicked() {
						mygo.Clipboard.WriteText(sourceContent(input.Text))
					}
				})
			}
		})
		if v.textRaw {
			v.drawRawText(c)
			return
		}
		if len(v.textRows) == 0 {
			reportMuted(c, tr("emptyTextFiles"))
			return
		}
		ui.List(c, &v.textList, len(v.textRows), func(i int) {
			item := v.textRows[i]
			if item.hidden > 0 {
				if ui.Button(c, tr("foldedTextLines", "count", item.hidden)).FillWidth().Clicked() {
					v.textExpanded = true
					v.rebuildTextRows()
				}
				return
			}
			container := ui.Row(c).FillWidth().AlignItems(ui.Stretch).
				BorderWidth(0, 0, 1, 0).BorderColor(c.Theme().Border)
			if item.block == v.textBlock {
				container.Background(c.Theme().SurfacePressed)
			}
			container.Children(func() {
				for side, number := range []int{item.row.Before, item.row.After} {
					v.drawPlainTextCell(c, item.row, side, number)
				}
			})
		}).Label(tr("textReview")).FillWidth().Grow(1).MinHeight(0).Selectable()
		key := "plainTextHelp"
		if v.report.Text.DocumentInput > 0 {
			key = "textDocumentHelp"
		} else if v.report.Text.Mode == "content" {
			key = "textContentHelp"
		}
		ui.Text(c, tr(key)).FontSize(11).TextColor(c.Theme().TextMuted).Wrap()
	})
}

func (v *nativeReport) drawPlainTextCell(c *ui.Context, row compare.TextRow, side, number int) {
	ui.Row(c).WidthPercent(50).MinWidth(0).Padding(4, 8).Gap(8).Children(func() {
		label := ""
		if number > 0 {
			label = nativeTextLocation(v.report.Inputs[side].Text, number)
		}
		ui.Text(c, label).Width(64).Font("monospace").FontSize(12).TextColor(c.Theme().TextMuted).Wrap()
		if number == 0 {
			return
		}
		text := v.report.Inputs[side].Text.ReviewLines()[number-1].Text
		spans := []ui.Span{{Text: strings.ReplaceAll(text, "\n", "↵"), Color: c.Theme().Text}}
		if len(row.Spans) > 0 {
			spans = diffSpans(c, row.Spans, side)
			for i := range spans {
				spans[i].Text = strings.ReplaceAll(spans[i].Text, "\n", "↵")
			}
		}
		ui.RichText(c, spans...).Font("monospace").Wrap().Grow(1).MinWidth(0)
	})
}

func nativePageNumbers(pages []int) string {
	values := make([]string, len(pages))
	for i, page := range pages {
		values[i] = strconv.Itoa(page)
	}
	return strings.Join(values, ",")
}

func nativeTextLocation(source *compare.TextSource, number int) string {
	location := source.Location(number)
	if len(location.Pages) > 0 {
		return tr("sourcePages", "pages", nativePageNumbers(location.Pages))
	}
	if location.FirstLine != location.LastLine {
		return fmt.Sprintf("%d–%d", location.FirstLine, location.LastLine)
	}
	return strconv.Itoa(location.FirstLine)
}

func (v *nativeReport) drawRawText(c *ui.Context) {
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
		for i, input := range v.report.Inputs {
			ui.List(c.Key(fmt.Sprintf("raw-text-%d", i)), &v.textRawLists[i], len(input.Text.Lines), func(n int) {
				line := input.Text.Lines[n]
				label := strconv.Itoa(line.Number)
				if line.Page > 0 {
					label = tr("sourcePages", "pages", strconv.Itoa(line.Page))
				}
				ui.Row(c).FillWidth().Gap(8).Padding(4, 18, 4, 4).Children(func() {
					ui.Text(c, label).Width(64).TextColor(c.Theme().TextMuted).Wrap()
					ui.Text(c, strings.TrimSuffix(line.Text, "\n")).Font("monospace").Grow(1).MinWidth(0).Wrap()
				})
			}).Label(tr("rawTextPane", "side", []string{tr("baseline"), tr("target")}[i])).
				WidthPercent(50).Grow(1).MinWidth(0).FillHeight().MinHeight(0).
				KeepScrollbars(true).Selectable()
		}
	})
}
