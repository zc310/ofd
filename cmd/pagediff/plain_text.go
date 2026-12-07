//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

func (w *window) drawTextEncodingOptions() {
	c := ui.Current()
	ui.DynamicOn(func() [2]string { return w.session.Names() }, func(names [2]string) {
		values := w.session.TextEncodings()
		selected := w.session.TextComparisonOptions()
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 16), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			for i, label := range []string{"baselineEncoding", "targetEncoding"} {
				if !textFileName(names[i]) {
					continue
				}
				ui.Text(tr(label)).Style(s.FontSize(12), s.TextColor(reportHeaderMuted(ui.Untrack(c.Theme).Dark)))
				encoding := ui.NewSignal(values[i])
				ui.Select(encoding,
					[]string{"auto", "utf-8", "utf-16le", "utf-16be", "gb18030"}).Key(fmt.Sprintf("text-encoding-%d", i)).
					Style(s.Width(150)).Label(tr(label)).Disabled(w.busyBinding()).OnChange(func() {
					values[i] = encoding.Peek()
					if err := w.session.setTextEncodings(values); err != nil {
						w.setStatus(errorMessage(err))
					} else {
						w.inputsReady()
					}
				})
			}
			mode := 0
			if selected.mode == "content" || (selected.mode == "" && mixedTextInputs(names)) {
				mode = 1
			}
			textMode := ui.NewSignal(mode)
			ui.Segmented(textMode, tr("textStrictMode"), tr("textContentMode")).Key("text-mode").
				Label(tr("textMode")).Disabled(w.busyBinding()).OnChange(func() {
				if err := w.session.setTextComparisonOptions([]string{"strict", "content"}[textMode.Peek()], selected.pages); err != nil {
					w.setStatus(errorMessage(err))
				} else {
					w.inputsReady()
				}
			})
			if mixedTextInputs(names) {
				w.drawTextPageRange(selected)
			}
		})
	})
}

func (w *window) drawTextPageRange(selected textComparisonOptions) {
	ui.Row().Key("text-pages").Style(s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(tr("textDocumentPages")).Style(s.FontSize(12), s.TextColor(reportHeaderMuted(ui.Untrack(ui.Current().Theme).Dark)))
		draft := ui.NewSignal(selected.pages)
		ui.TextInput(draft).Placeholder(tr("allPages")).Style(s.Width(100)).
			Label(tr("textDocumentPages")).Disabled(w.busyBinding()).OnChange(func() {
			if err := w.session.editTextPages(draft.Peek()); err != nil {
				w.setStatus(errorMessage(err))
			} else {
				w.inputsReady()
			}
		})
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
		if block.Folded && !v.textExpanded.Peek() {
			v.textRows = append(v.textRows, nativeTextRow{block: i, hidden: len(block.Rows)})
			continue
		}
		for _, row := range block.Rows {
			v.textRows = append(v.textRows, nativeTextRow{block: i, row: row})
		}
	}
}

func (v *nativeReport) stepText(direction int) {
	v.textRaw.Set(false)
	blocks := v.comparison().Text.Blocks
	if len(blocks) == 0 {
		return
	}
	start := v.textBlock.Peek()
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
		v.textBlock.Set(i)
		for n, row := range v.textRows {
			if row.block == i {
				if v.textList != nil {
					v.textList.ScrollTo(n, s.Center)
				}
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

func (v *nativeReport) drawPlainText() {
	result := v.comparison().Text
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Padding(8), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Text(reportVerdict(v.report)).Style(s.FontWeight(s.Bold))
			ui.Text(tr("textChangesCount", "count", result.Changes)).Style(s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Grow(1))
			ui.Button(tr("previousDifference")).Disabled(result.Changes == 0).OnClick(func() {
				v.stepText(-1)
			})
			ui.Button(tr("nextDifference")).Disabled(result.Changes == 0).OnClick(func() {
				v.stepText(1)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Checkbox(v.textExpanded, tr("expandEqualText")).OnChange(func() {
				v.rebuildTextRows()
			})
			key := "textLineSummary"
			if v.report.Text.Mode == "content" {
				key = "textUnitSummary"
			}
			ui.Text(tr(key, "added", result.Added, "removed", result.Removed, "modified", result.Modified)).
				Style(s.TextColor(s.Palette.TextMuted))
			ui.Checkbox(v.textRaw, tr("showRawText"))
		})
		if len(v.report.Text.EmptyPages) > 0 {
			ui.Text(tr("textEmptyPages", "pages", nativePageNumbers(v.report.Text.EmptyPages))).
				Style(s.TextColor(s.Palette.Warning))
		}
		if result.Coarse {
			ui.Text(tr("textCoarse")).Style(s.TextColor(s.Palette.Warning))
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			for i, input := range v.report.Inputs {
				ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
					label := input.Text.Encoding
					if input.Format != "txt" {
						label = strings.ToUpper(input.Format)
					}
					ui.Text(input.Name+" · "+label).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
					label = "copyBaselineText"
					if i == 1 {
						label = "copyTargetText"
					}
					ui.Button(tr(label)).OnClick(func() {
						mygo.Clipboard.WriteText(sourceContent(input.Text))
					})
				})
			}
		})
		ui.Show(v.textRaw.Get, func() {
			v.drawRawText()
		}, func() {
			v.drawTextRows()
		})
	})
}

func (v *nativeReport) drawTextRows() {
	if len(v.textRows) == 0 {
		reportMuted(tr("emptyTextFiles"))
		return
	}
	items := func() []int {
		v.textExpanded.Get()
		return rowIndices(len(v.textRows))
	}
	list := ui.List(items, func(i int) int { return i }, func(i int, _ ui.ListRow) {
		item := v.textRows[i]
		if item.hidden > 0 {
			ui.Button(tr("foldedTextLines", "count", item.hidden)).Style(s.Width(s.Fill)).OnClick(func() {
				v.textExpanded.Set(true)
				v.rebuildTextRows()
			})
			return
		}
		container := ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.BorderColor(s.Palette.
			Border), s.BorderWidth(0, 0, 1, 0), s.Dynamic(func() s.Attr {
			if v.textBlock.Get() == item.block {
				return s.Background(s.Palette.SurfacePressed)
			}
			return s.Attr{}
		}))
		container.Children(func() {
			for side, number := range []int{item.row.Before, item.row.After} {
				v.drawPlainTextCell(item.row, side, number)
			}
		})
	}).Label(tr("textReview")).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0))
	v.textList = list
	list.Selectable()
	key := "plainTextHelp"
	if v.report.Text.DocumentInput > 0 {
		key = "textDocumentHelp"
	} else if v.report.Text.Mode == "content" {
		key = "textContentHelp"
	}
	ui.Text(tr(key)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
}

func (v *nativeReport) drawPlainTextCell(row compare.TextRow, side, number int) {
	ui.Row().Style(s.Width(s.Percent(50)), s.MinWidth(0), s.Padding(4, 8), s.Gap(8)).Children(func() {
		label := ""
		if number > 0 {
			label = nativeTextLocation(v.report.Inputs[side].Text, number)
		}
		ui.Text(label).Style(s.Width(64), s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		if number == 0 {
			return
		}
		text := v.report.Inputs[side].Text.ReviewLines()[number-1].Text
		spans := []ui.Span{{Text: strings.ReplaceAll(text, "\n", "↵"), Style: s.TextColor(s.Palette.Text)}}
		if len(row.Spans) > 0 {
			spans = diffSpans(row.Spans, side)
			for i := range spans {
				spans[i].Text = strings.ReplaceAll(spans[i].Text, "\n", "↵")
			}
		}
		ui.Spans(spans).Style(s.Font("monospace"), s.Wrap(true), s.Grow(1), s.MinWidth(0))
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

func (v *nativeReport) drawRawText() {
	ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(8)).Children(func() {
		for i, input := range v.report.Inputs {
			list := ui.List(rowIndices(len(input.Text.Lines)), func(n int) int { return n }, func(n int, _ ui.ListRow) {
				line := input.Text.Lines[n]
				label := strconv.Itoa(line.Number)
				if line.Page > 0 {
					label = tr("sourcePages", "pages", strconv.Itoa(line.Page))
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Padding(4, 18, 4, 4)).Children(func() {
					ui.Text(label).Style(s.Width(64), s.TextColor(s.Palette.TextMuted))
					ui.Text(strings.TrimSuffix(line.Text, "\n")).Style(s.Font("monospace"), s.Grow(1), s.MinWidth(0))
				})
			}).Label(tr("rawTextPane", "side", []string{tr("baseline"), tr("target")}[i])).
				Style(s.Width(s.Percent(50)), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.MinHeight(0))
			v.textRawLists[i] = list
			list.Key(fmt.Sprintf("raw-text-%d", i)).KeepScrollbars(true).Selectable()
		}
	})
}
