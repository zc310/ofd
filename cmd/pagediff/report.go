//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/zc310/ofd/pkg/compare"
)

const (
	reportOverview = iota
	reportPages
	reportFiles
)

// nativeReport 只保存审阅位置和当前页的解码图片；比较结果发布后保持只读。
type nativeReport struct {
	textRows     []nativeTextRow
	textExpanded bool
	textBlock    int
	textList     ui.ListState
	textRaw      bool
	textRawLists [2]ui.ListState
	report       *compare.Report
	section      int
	page         int
	tab          int // 0 画面，1 文字，2 结构。
	changedOnly  bool
	pageList     ui.ListState
	pageChoice   string
	textSplit    float32
	picture      pagePicture
	file         int
	fileReveal   bool
	fileList     ui.ListState
	fileQuery    string
	fileChanged  bool
	fileStatus   string
	fileRows     []reportFile
}

func (v *nativeReport) setReport(report *compare.Report, preserve bool) {
	old := *v
	*v = nativeReport{report: report, page: -1, file: -1, textSplit: 50, textBlock: -1}
	if report.Text != nil {
		if preserve && old.report != nil && old.report.Text != nil {
			v.textExpanded, v.textBlock = old.textExpanded, old.textBlock
			v.textRaw = old.textRaw
			if v.textBlock >= len(v.comparison().Text.Blocks) {
				v.textBlock = -1
			}
		}
		v.rebuildTextRows()
		return
	}
	if !preserve || old.report == nil {
		return
	}
	v.tab, v.changedOnly, v.section = old.tab, old.changedOnly, old.section
	if old.page >= 0 && old.page < len(old.comparison().Pages) {
		previous := old.comparison().Pages[old.page]
		for i, page := range v.comparison().Pages {
			if page.Before == previous.Before && page.After == previous.After {
				v.page = i
				break
			}
		}
	}
	if v.section == reportPages && v.page < 0 {
		v.section = reportOverview
	}
	if v.section == reportFiles && !v.report.HasPackageComparison() {
		v.section = reportOverview
	}
}

func (v *nativeReport) comparison() *compare.Comparison { return &v.report.Comparisons[0] }

func changedPage(page compare.PageChange) bool {
	return page.Status != "unchanged" || page.Moved || page.TextChanged || page.SizeChanged ||
		(page.Visual != nil && page.Visual.ChangedPixels > 0) ||
		(page.PDFStructure != nil && !page.PDFStructure.Equal)
}

func pageLabel(page compare.PageChange) string {
	number := func(n int) string {
		if n == 0 {
			return "—"
		}
		return strconv.Itoa(n)
	}
	return number(page.Before) + " → " + number(page.After)
}

func (v *nativeReport) choosePage(page int) {
	switch {
	case page == -2:
		v.section, v.page = reportFiles, -1
		return
	case page < 0:
		v.section, v.page = reportOverview, -1
		return
	}
	if v.page != page {
		v.page = page
		v.picture = pagePicture{}
	}
	v.section = reportPages
}

// step 同时遍历页面与页内变化区域；结构变化页也参与导航。
func (v *nativeReport) step(direction int) {
	if v.report.Text != nil {
		v.stepText(direction)
		return
	}
	pages := v.comparison().Pages
	if len(pages) == 0 {
		return
	}
	v.picture.init()
	if v.page >= 0 && v.page < len(pages) && v.tab == 0 {
		if visual := pages[v.page].Visual; visual != nil && len(visual.Regions) > 0 {
			next := v.picture.region + direction
			if v.picture.region < 0 {
				next = 0
				if direction < 0 {
					next = len(visual.Regions) - 1
				}
			}
			if next >= 0 && next < len(visual.Regions) {
				v.picture.focus(visual, next)
				v.section = reportPages
				return
			}
		}
	}
	start := v.page
	if start < 0 {
		start = 0
		if direction > 0 {
			start = -1
		}
	}
	for offset := 1; offset <= len(pages); offset++ {
		i := ((start+direction*offset)%len(pages) + len(pages)) % len(pages)
		if !changedPage(pages[i]) {
			continue
		}
		v.choosePage(i)
		if visual := pages[i].Visual; visual != nil && len(visual.Regions) > 0 && v.tab == 0 {
			region := 0
			if direction < 0 {
				region = len(visual.Regions) - 1
			}
			v.picture.focus(visual, region)
		}
		row := i
		if v.changedOnly {
			row = 0
			for _, page := range pages[:i] {
				if changedPage(page) {
					row++
				}
			}
		}
		v.pageList.ScrollTo(row, ui.Center)
		return
	}
}

func (v *nativeReport) draw(c *ui.Context) {
	if v.report == nil {
		return
	}
	if v.report.Text != nil {
		v.drawPlainText(c)
		return
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		v.drawNavigation(c)
		ui.Column(c).FillWidth().Grow(1).MinHeight(0).Background(c.Theme().Background).Children(func() {
			switch v.section {
			case reportFiles:
				v.drawFiles(c)
			case reportOverview:
				v.drawOverview(c)
			default:
				v.drawPage(c)
			}
		})
	})
}

func reportSurfaceCard(c *ui.Context) ui.Element {
	t := c.Theme()
	padding, gap := float32(20), float32(12)
	if compactReport(c) {
		padding, gap = 12, 8
	}
	return ui.Column(c).FillWidth().Padding(padding).Gap(gap).
		Background(t.Surface).Border(1, t.Border).Radius(10).
		Shadow(0, 1, 3, 0, reportShadow(t.Dark))
}

func reportSectionTitle(c *ui.Context, title, detail string) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, title).FontSize(18).Bold()
		if detail != "" {
			ui.Text(c, detail).TextColor(c.Theme().TextMuted).Wrap()
		}
	})
}

func reportMuted(c *ui.Context, text string) {
	ui.Text(c, text).Wrap().TextColor(c.Theme().TextMuted)
}

func selectable(c *ui.Context, text string) {
	ui.Text(c, text).Wrap().Selectable()
}

func disclosure(c *ui.Context, title string, expanded bool, draw func()) {
	container := ui.Column(c)
	open := ui.Local(container, "open", func() bool { return expanded })
	container.Children(func() { ui.Collapsible(c, title, open, draw) })
}

func statusBadge(c *ui.Context, status, label string) {
	foreground, background := statusColors(c.Theme().Dark, status)
	ui.Text(c, label).FontSize(12).Bold().SingleLine().TextColor(foreground).
		Background(background).Padding(2, 8).Radius(6)
}

func pageStatusBadge(c *ui.Context, page compare.PageChange) {
	label := tr("unchangedContent")
	status := "unchanged"
	if changedPage(page) {
		label, status = tr("foundChanges"), "modified"
	}
	statusBadge(c, status, label)
}

func (v *nativeReport) drawNavigation(c *ui.Context) {
	t := c.Theme()
	pages := v.comparison().Pages
	changed := 0
	for _, page := range pages {
		if changedPage(page) {
			changed++
		}
	}
	ui.Column(c).FillWidth().Padding(10, 16).Gap(8).
		Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
			section := v.section
			sections := []string{tr("overview"), tr("pageReview")}
			if v.report.Image != nil {
				sections[1] = tr("imageReview")
			}
			if v.report.HasPackageComparison() {
				sections = append(sections, tr("internalFiles"))
			}
			if ui.Segmented(c, &section, sections...).Changed() {
				v.switchSection(section)
			}
			ui.Row(c).Grow(1)
			if ui.Button(c, tr("previousDifference")).Disabled(changed == 0).Clicked() {
				v.step(-1)
			}
			if ui.Button(c, tr("nextDifference")).Disabled(changed == 0).Clicked() {
				v.step(1)
			}
			if changed > 0 {
				label := tr("changedPagesCount", "count", changed)
				if v.report.Image != nil {
					label = tr("imagesDifferent")
				}
				ui.Text(c, label).TextColor(t.Warning).Bold()
			}
		})
		if v.section == reportPages && v.report.Image == nil {
			v.drawPageBar(c, pages)
		}
	})
}

func (v *nativeReport) switchSection(section int) {
	if section == v.section {
		return
	}
	switch section {
	case reportOverview:
		v.section, v.page = reportOverview, -1
	case reportFiles:
		v.choosePage(-2)
	case reportPages:
		v.section = reportPages
		if v.page < 0 || v.page >= len(v.comparison().Pages) {
			v.page = v.firstChanged()
			if v.page < 0 && len(v.comparison().Pages) > 0 {
				v.page = 0
			}
		}
	}
}

func (v *nativeReport) firstChanged() int {
	for i, page := range v.comparison().Pages {
		if changedPage(page) {
			return i
		}
	}
	return -1
}

func (v *nativeReport) drawPageBar(c *ui.Context, pages []compare.PageChange) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(8).Children(func() {
		if ui.Checkbox(c, &v.changedOnly, tr("changedOnly")).Changed() && v.changedOnly &&
			v.page >= 0 && v.page < len(pages) && !changedPage(pages[v.page]) {
			if first := v.firstChanged(); first >= 0 {
				v.choosePage(first)
			}
		}
		indices := make([]int, 0, len(pages))
		options := make([]string, 0, len(pages))
		choice := 0
		for i, page := range pages {
			if v.changedOnly && !changedPage(page) {
				continue
			}
			if i == v.page {
				choice = len(options)
			}
			indices = append(indices, i)
			options = append(options, fmt.Sprintf("%d. %s", len(options)+1, pageLabel(page)))
		}
		position := tr("noPageSelected")
		if v.page >= 0 && v.page < len(pages) {
			position = tr("pagePosition", "page", v.page+1, "pages", len(pages))
			if v.changedOnly && changedPage(pages[v.page]) {
				position = tr("changedPagePosition", "page", choice+1, "pages", len(options))
			} else if v.changedOnly {
				position = tr("currentPageUnchanged")
			}
		}
		if len(options) == 0 {
			ui.Text(c, tr("noChangedPages")).TextColor(t.TextMuted)
		} else {
			if v.page >= 0 {
				v.pageChoice = options[choice]
			}
			selectBox := ui.Select(c, &v.pageChoice, options).Width(220).Label(tr("jumpToPage"))
			if selectBox.Changed() {
				for i, option := range options {
					if option == v.pageChoice {
						v.choosePage(indices[i])
						break
					}
				}
			}
		}
		ui.Text(c, position).TextColor(t.TextMuted)
	})
}

func (v *nativeReport) drawReportScroll(c *ui.Context, draw func()) {
	padding, gap := float32(20), float32(16)
	if compactReport(c) {
		padding, gap = 8, 10
	}
	ui.Scroll(c).Label(tr("reportBody")).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Label(tr("reportContent")).FillWidth().MinWidth(0).Padding(padding).Gap(gap).Children(draw)
	})
}

func (v *nativeReport) drawReportStage(c *ui.Context, draw func()) {
	padding, gap := float32(16), float32(12)
	if compactReport(c) {
		padding, gap = 8, 6
	}
	ui.Column(c).FillWidth().Grow(1).MinWidth(0).MinHeight(0).
		Padding(padding).Gap(gap).Children(draw)
}

func (v *nativeReport) drawOverview(c *ui.Context) {
	result := v.comparison()
	v.drawReportScroll(c, func() {
		v.drawVerdict(c)
		v.drawMetrics(c)
		v.drawInputs(c)
		v.drawDirectories(c)
		v.drawConditions(c)
		if v.report.Image == nil {
			v.drawPageDirectory(c)
		}
		v.drawMetadata(c)
		v.drawEnvironment(c)
		if structure := result.PDFStructure; structure != nil {
			reportCareNote(c, tr("structureSummary", "bytes", yesNo(structure.FileBytesEqual),
				"structure", yesNo(structure.Equal), "pages", structure.ChangedPages))
			v.drawFontList(c, structure)
		}
		for _, warning := range result.CoverageWarnings {
			ui.Text(c, diagnostic(warning)).Wrap().TextColor(c.Theme().Warning).
				Background(ui.RGBA(188, 130, 21, 0.12)).Padding(10, 12).Radius(6)
		}
	})
}

func reportCareNote(c *ui.Context, text string) {
	ui.Text(c, text).Wrap().TextColor(c.Theme().TextMuted).
		Background(reportSurfaceAlt(c.Theme().Dark)).Padding(8, 10).Radius(6)
}

func (v *nativeReport) drawVerdict(c *ui.Context) {
	t := c.Theme()
	result := v.comparison()
	report := v.report
	changed := reportHasChanges(report)
	status, statusLabel := "unchanged", tr("unchangedContent")
	if changed {
		status, statusLabel = "modified", tr("differences")
	}
	reportSurfaceCard(c).Padding(24).Children(func() {
		if report.PageSelection != nil {
			reportCareNote(c, tr("documentSelectionNote"))
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(12).Children(func() {
			ui.Text(c, reportVerdict(report)).FontSize(28).Bold().Wrap().Balance()
			ui.Row(c).Grow(1)
			statusBadge(c, status, statusLabel)
		})
		ui.Row(c).FillWidth().Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, report.Inputs[report.Baseline-1].Name).Bold()
			ui.Text(c, "→").TextColor(t.TextMuted)
			ui.Text(c, report.Inputs[result.Target-1].Name).Bold()
			ui.Row(c).Grow(1)
			first := v.firstChanged()
			label := tr("firstDifference")
			if first < 0 && len(result.Pages) > 0 {
				first, label = 0, tr("viewPage")
			}
			if report.Image != nil {
				label = tr("viewImage")
			}
			if first >= 0 && ui.PrimaryButton(c, label).Clicked() {
				v.choosePage(first)
				if visual := result.Pages[first].Visual; visual != nil && len(visual.Regions) > 0 {
					v.picture.focus(visual, 0)
				}
			}
			if report.HasPackageComparison() && ui.Button(c, tr("viewInternalFiles")).Clicked() {
				v.choosePage(-2)
			}
		})
		if result.PDFStructure != nil && result.PDFStructure.CreationDateOnly != nil {
			drawValueChanges(c, []compare.ValueChange{*result.PDFStructure.CreationDateOnly})
		}
	})
}

func reportHasChanges(report *compare.Report) bool {
	result := report.Comparisons[0]
	if !result.PagesEqual || !result.Equal {
		return true
	}
	return result.PDFStructure != nil && !result.PDFStructure.Equal
}

func (v *nativeReport) drawMetrics(c *ui.Context) {
	t := c.Theme()
	result := v.comparison()
	summary := result.Summary
	type metric struct{ label, value string }
	metrics := make([]metric, 0, 6)
	if v.report.HasPackageComparison() {
		metrics = append(metrics,
			metric{tr("modifiedFiles"), strconv.Itoa(summary.FilesModified)},
			metric{tr("addedRemovedFiles"), fmt.Sprintf("%d / %d", summary.FilesAdded, summary.FilesRemoved)},
			metric{tr("movedFiles"), strconv.Itoa(summary.FilesMoved)},
		)
	}
	metrics = append(metrics,
		metric{tr("changedPages"), strconv.Itoa(summary.PagesModified)},
		metric{tr("addedRemovedPages"), fmt.Sprintf("%d / %d", summary.PagesAdded, summary.PagesRemoved)},
		metric{tr("visualChangedPages"), strconv.Itoa(summary.VisualPagesChanged)},
	)
	if v.report.Image != nil {
		visual := result.Pages[0].Visual
		metrics = []metric{
			{tr("changedPixels"), strconv.FormatInt(visual.ChangedPixels, 10)},
			{tr("totalPixels"), strconv.FormatInt(visual.TotalPixels, 10)},
			{tr("differenceRegions"), strconv.Itoa(visual.RegionCount)},
		}
	}
	ui.Grid(c).Columns(3).Gap(12).Children(func() {
		for i, metric := range metrics {
			ui.Column(c).Key(i).Padding(16).Gap(2).Background(reportSurfaceAlt(t.Dark)).
				Border(1, t.Border).Radius(8).Children(func() {
				ui.Text(c, metric.value).FontSize(28).Bold().TextColor(reportAccentText(t.Dark))
				ui.Text(c, metric.label).TextColor(t.TextMuted).Wrap()
			})
		}
	})
}

func selectedPages(input compare.Input) int {
	selected := 0
	for _, page := range input.Pages {
		if page.Selected {
			selected++
		}
	}
	return selected
}

func (v *nativeReport) drawInputs(c *ui.Context) {
	if v.report.Image != nil {
		v.drawImageInputs(c)
		return
	}
	t := c.Theme()
	report := v.report
	columns := []ui.TableColumn{
		{Title: tr("file")},
		{Title: tr("size"), Width: 92, Align: ui.End},
		{Title: tr("documents"), Width: 92, Align: ui.End},
		{Title: tr("pagesSelected"), Width: 130, Align: ui.End},
		{Title: tr("summary"), Width: 170},
	}
	height := float32(44 + len(report.Inputs)*46)
	reportSurfaceCard(c).Children(func() {
		reportSectionTitle(c, tr("inputDocuments"), tr("inputCount", "count", len(report.Inputs)))
		ui.Table(c, nil, columns, len(report.Inputs), func(row, col int) {
			input := report.Inputs[row]
			switch col {
			case 0:
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, input.Name).Bold().SingleLine()
					if input.SHA256 != "" {
						ui.Text(c, "SHA-256 "+shortHash(input.SHA256)).FontSize(11).TextColor(t.TextMuted).SingleLine()
					}
				})
			case 1:
				ui.Text(c, fmt.Sprintf("%d B", input.Size)).FontSize(13)
			case 2:
				ui.Text(c, strconv.Itoa(input.Documents)).FontSize(13)
			case 3:
				ui.Text(c, fmt.Sprintf("%d / %d", len(input.Pages), selectedPages(input))).FontSize(13)
			case 4:
				text := tr("packageFileCount", "count", len(input.Files))
				if report.PDF != nil || report.PageSelection != nil {
					text = shortHash(input.SHA256)
				} else if report.CrossFormat {
					text = tr("crossFormat")
				}
				ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		}).FillWidth().Height(height)
	})
}

func shortHash(hash string) string {
	if len(hash) > 16 {
		return hash[:16] + "…"
	}
	if hash == "" {
		return "—"
	}
	return hash
}

func (v *nativeReport) drawDirectories(c *ui.Context) {
	if !v.report.HasPackageComparison() {
		return
	}
	baseline := v.report.Inputs[v.report.Baseline-1].Directories
	target := v.report.Inputs[v.comparison().Target-1].Directories
	if len(baseline) == 0 && len(target) == 0 {
		return
	}
	t := c.Theme()
	reportSurfaceCard(c).Children(func() {
		disclosure(c, tr("directories"), false, func() {
			columns := []struct {
				title string
				items []string
			}{{tr("beforeDirectories"), baseline}, {tr("afterDirectories"), target}}
			ui.Grid(c).Columns(2).Gap(12).Children(func() {
				for i, column := range columns {
					ui.Column(c).Key(i).FillWidth().MinWidth(0).Gap(6).Children(func() {
						ui.Text(c, column.title).Bold()
						if len(column.items) == 0 {
							ui.Text(c, tr("noDirectories")).TextColor(t.TextMuted)
							return
						}
						ui.Scroll(c).Height(180).Padding(8).Background(reportSurfaceAlt(t.Dark)).Radius(6).Children(func() {
							ui.Text(c, strings.Join(column.items, "\n")).Font("monospace").FontSize(12).
								Wrap().Selectable().TextColor(t.TextMuted)
						})
					})
				}
			})
			for _, item := range v.comparison().DirectoriesAdded {
				statusBadge(c, "added", tr("added")+" "+item+"/")
			}
			for _, item := range v.comparison().DirectoriesRemoved {
				statusBadge(c, "removed", tr("removed")+" "+item+"/")
			}
		})
	})
}

func (v *nativeReport) drawConditions(c *ui.Context) {
	t := c.Theme()
	report := v.report
	reportSurfaceCard(c).Children(func() {
		reportSectionTitle(c, tr("conditions"), "")
		match := tr("autoMatch")
		switch report.Options.PageMatch {
		case "number":
			match = tr("numberMatch")
		case "auto":
			if report.Options.PageMap != "" {
				match = tr("manualMap", "map", report.Options.PageMap)
			}
		}
		visual := tr("notEnabled")
		if report.Options.Visual {
			visual = tr("visualSettings", "dpi", report.Options.DPI, "tolerance", report.Options.PixelTolerance)
		}
		scope := report.Options.Pages
		if scope == "" {
			scope = tr("allPages")
		}
		rows := [][2]string{
			{tr("pageScope"), scope},
			{tr("pageMatching"), match},
			{tr("visualComparison"), visual},
		}
		switch {
		case report.PageSelection != nil:
			selection := report.PageSelection
			before, after := selection.Pages[0], selection.Pages[1]
			if before == "" {
				before = tr("allPages")
			}
			if after == "" {
				after = tr("allPages")
			}
			rows = append(rows[:0], [2]string{tr("comparisonScope"), tr("documentSelectionNote")},
				[2]string{tr("visualComparison"), visual})
			if selection.Mode == "pairs" {
				rows = append(rows, [2]string{tr("documentPairs"), selection.Pairs})
			} else {
				rows = append(rows, [2]string{tr("documentBeforePages"), before},
					[2]string{tr("documentAfterPages"), after},
					[2]string{tr("pageMatching"), tr("numberMatch")})
			}
		case report.Image != nil:
			rows = append(rows[:0],
				[2]string{tr("comparisonScope"), tr("imageScope")},
				[2]string{tr("visualComparison"), tr("imageSettings", "tolerance", report.Options.PixelTolerance)},
			)
			if report.Image.DocumentInput != 0 {
				rows = append(rows, [2]string{tr("documentPage"), strconv.Itoa(report.Image.DocumentPage)},
					[2]string{tr("renderDPI"), fmt.Sprintf("%g DPI", report.Options.DPI)})
			}
		case report.CrossFormat:
			rows = append(rows, [2]string{tr("comparisonScope"), tr("crossScope")})
		case report.PDF != nil:
			rows = append(rows, [2]string{tr("comparisonScope"), tr("pdfScope")})
		default:
			rows = append(rows, [2]string{tr("packageComparison"), tr("packageScope")})
		}
		if report.PDF != nil {
			rows = append(rows, [2]string{tr("pdfBackend"), report.PDF.Backend})
			if report.Image == nil {
				rows = append(rows, [2]string{tr("pdfMode"), report.PDF.Profile})
				ignored := tr("noIgnoreRegions")
				if len(report.PDF.IgnoreRegions) > 0 {
					ignored = tr("ignoreRegionsCount", "count", len(report.PDF.IgnoreRegions))
				}
				rows = append(rows, [2]string{tr("ignoreRegions"), ignored})
			}
		}
		for i, row := range rows {
			ui.Row(c).Key(i).FillWidth().Wrap().Gap(12).Children(func() {
				ui.Text(c, row[0]).Width(160).TextColor(t.TextMuted)
				ui.Text(c, row[1]).Wrap().Selectable().Grow(1)
			})
		}
	})
}

func (v *nativeReport) drawPageDirectory(c *ui.Context) {
	pages := v.comparison().Pages
	indices := make([]int, 0, len(pages))
	for i, page := range pages {
		if !v.changedOnly || changedPage(page) {
			indices = append(indices, i)
		}
	}
	reportSurfaceCard(c).Children(func() {
		reportSectionTitle(c, tr("pageDirectory"), tr("pagePairCount", "count", len(pages), "changed", countChanged(pages)))
		ui.Checkbox(c, &v.changedOnly, tr("changedOnly"))
		if len(indices) == 0 {
			reportMuted(c, tr("noMatchingPages"))
			return
		}
		height := float32(min(len(indices), 9) * 48)
		ui.List(c, &v.pageList, len(indices), func(row int) {
			i := indices[row]
			page := pages[i]
			label := tr("openPage", "page", pageLabel(page))
			button := ui.Button(c, "").Label(label).FillWidth().Padding(6, 10)
			if v.page == i {
				button.Background(c.Theme().SurfacePressed)
			}
			if button.Clicked() {
				v.choosePage(i)
			}
			button.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
					status := page.Status
					if changedPage(page) && status == "unchanged" {
						status = "modified"
					}
					foreground, background := statusColors(c.Theme().Dark, status)
					ui.Box(c).Size(8, 8).Radius(4).Background(foreground).Shrink(0)
					ui.Text(c, tr("beforePage", "page", numberLabel(page.Before))).Width(140)
					ui.Text(c, "→").TextColor(c.Theme().TextMuted)
					ui.Text(c, tr("afterPage", "page", numberLabel(page.After))).Width(140)
					ui.Row(c).Grow(1)
					traits := pageTraits(page)
					if traits != "" {
						ui.Text(c, traits).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine()
					}
					if changedPage(page) {
						ui.Text(c, tr("changed")).FontSize(12).Bold().TextColor(foreground).
							Background(background).Padding(2, 8).Radius(6)
					}
				})
			})
		}).Grow(1).Height(height)
	})
}

func countChanged(pages []compare.PageChange) int {
	count := 0
	for _, page := range pages {
		if changedPage(page) {
			count++
		}
	}
	return count
}

func numberLabel(number int) string {
	if number == 0 {
		return "—"
	}
	return strconv.Itoa(number)
}

func pageTraits(page compare.PageChange) string {
	traits := make([]string, 0, 3)
	if page.TextChanged {
		traits = append(traits, tr("text"))
	}
	if page.SizeChanged {
		traits = append(traits, tr("dimensions"))
	}
	if page.Visual != nil && page.Visual.ChangedPixels > 0 {
		traits = append(traits, tr("visual"))
	}
	if page.PDFStructure != nil && !page.PDFStructure.Equal {
		traits = append(traits, tr("structureChanged"))
	}
	return strings.Join(traits, " · ")
}

func (v *nativeReport) drawMetadata(c *ui.Context) {
	report := v.report
	if len(report.Inputs) == 0 {
		return
	}
	hasMetadata := false
	for _, input := range report.Inputs {
		if len(input.Metadata) > 0 {
			hasMetadata = true
			break
		}
	}
	if !hasMetadata {
		return
	}
	reportSurfaceCard(c).Children(func() {
		disclosure(c, tr("metadata"), false, func() {
			for i, input := range report.Inputs {
				if len(input.Metadata) == 0 {
					continue
				}
				ui.Column(c).Key(i).Gap(8).Children(func() {
					ui.Text(c, input.Name).Bold()
					columns := []ui.TableColumn{
						{Title: tr("documentID"), Width: 140},
						{Title: tr("title")},
						{Title: tr("author"), Width: 140},
						{Title: tr("subject"), Width: 140},
						{Title: tr("creator"), Width: 140},
					}
					ui.Table(c, nil, columns, len(input.Metadata), func(row, col int) {
						meta := input.Metadata[row]
						text := []string{
							fmt.Sprintf("%d / %s", meta.Number, meta.ID),
							meta.Title,
							meta.Author,
							meta.Subject,
							meta.Creator,
						}[col]
						ui.Text(c, text).FontSize(13).Wrap()
					}).FillWidth().Height(float32(44 + min(len(input.Metadata), 8)*42))
				})
			}
		})
	})
}

func (v *nativeReport) drawEnvironment(c *ui.Context) {
	env := v.report.Environment
	if env == nil {
		return
	}
	reportSurfaceCard(c).Children(func() {
		disclosure(c, tr("environment"), false, func() {
			selectable(c, env.Platform+" · "+env.GoVersion)
			if env.BuildRevision != "" {
				selectable(c, tr("buildRevision", "revision", env.BuildRevision))
			}
			if env.BuildModified != nil {
				selectable(c, tr("buildModified", "value", yesNo(*env.BuildModified)))
			}
			for _, name := range slices.Sorted(maps.Keys(env.Renderers)) {
				selectable(c, name+": "+diagnostic(env.Renderers[name]))
			}
			for _, name := range slices.Sorted(maps.Keys(env.Tools)) {
				selectable(c, name+"："+env.Tools[name])
			}
			if v.report.Image != nil && v.report.Image.DocumentInput == 0 {
				return
			}
			selectable(c, diagnostic(env.Fonts.Note))
			selectable(c, tr("fontHash", "hash", env.Fonts.CatalogSHA256))
			if len(env.Fonts.Catalog) > 0 {
				disclosure(c, tr("fontCount", "count", len(env.Fonts.Catalog)), false, func() {
					columns := []ui.TableColumn{{Title: tr("fontFamily")}, {Title: tr("fontStyle"), Width: 180}}
					ui.Table(c, nil, columns, len(env.Fonts.Catalog), func(row, col int) {
						font := env.Fonts.Catalog[row]
						text := font.Family
						if col == 1 {
							text = font.Style
						}
						ui.Text(c, text).FontSize(13)
					}).FillWidth().Height(float32(min(260, 40+len(env.Fonts.Catalog)*30)))
				})
			}
		})
	})
}

func reportVerdict(report *compare.Report) string {
	result := report.Comparisons[0]
	if report.Text != nil {
		if result.Equal {
			return tr("textsEqual")
		}
		return tr("textsDifferent")
	}
	if report.Image != nil {
		if result.Equal {
			return tr("imagesEqual")
		}
		return tr("imagesDifferent")
	}
	if report.PDF != nil {
		structureEqual := result.PDFStructure != nil && result.PDFStructure.Equal
		if result.Equal && structureEqual && report.Options.Visual {
			text := tr("identicalPages", "count", len(result.Pages))
			if result.PDFStructure.CreationDateOnly != nil {
				text += tr("creationDateOnly")
			}
			return text
		}
		if !result.Equal || (result.PDFStructure != nil && !structureEqual) {
			return tr("pageDifferences")
		}
		return tr("selectedPagesEqual")
	}
	if !result.PagesEqual {
		return tr("pageDifferences")
	}
	if !result.Equal {
		return tr("packageChanged")
	}
	if report.CrossFormat || report.PageSelection != nil {
		return tr("selectedPagesEqual")
	}
	return tr("packageEqual")
}

func (v *nativeReport) drawPage(c *ui.Context) {
	pages := v.comparison().Pages
	if v.page < 0 || v.page >= len(pages) {
		reportMuted(c, tr("noReviewPages"))
		return
	}
	page := &pages[v.page]
	if v.report.Image != nil {
		v.drawReportStage(c, func() {
			reportSurfaceCard(c).Children(func() {
				if compactReport(c) {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
						ui.Text(c, tr("imageReview")).Bold()
						ui.Text(c, imageDimensions(v.report.Inputs[0])+" → "+imageDimensions(v.report.Inputs[1])).
							SingleLine().TextColor(c.Theme().TextMuted)
					})
					return
				}
				reportSectionTitle(c, tr("imageReview"), "")
				for _, input := range v.report.Inputs {
					ui.Text(c, input.Name+" · "+imageDimensions(input)).Wrap()
				}
			})
			v.picture.draw(c, v.report, page)
		})
		return
	}
	v.drawReportStage(c, func() {
		if compactReport(c) {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Padding(6, 10).
				Background(c.Theme().Surface).Border(1, c.Theme().Border).Radius(8).Children(func() {
				ui.Text(c, tr("pagePair", "before", numberLabel(page.Before), "after", numberLabel(page.After))).
					Bold().Tooltip(tr("matchReason", "reason", matchLabel(*page)))
				pageStatusBadge(c, *page)
				if page.Moved {
					statusBadge(c, "moved", tr("pageMoved"))
				}
				ui.Row(c).Grow(1)
				v.drawPageTabs(c)
			})
		} else {
			reportSurfaceCard(c).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
					ui.Text(c, tr("pagePair", "before", numberLabel(page.Before), "after", numberLabel(page.After))).
						FontSize(22).Bold().Wrap()
					pageStatusBadge(c, *page)
					if page.Moved {
						statusBadge(c, "moved", tr("pageMoved"))
					}
					ui.Row(c).Grow(1)
					traits := pageTraits(*page)
					if traits != "" {
						ui.Text(c, traits).TextColor(c.Theme().TextMuted)
					}
				})
				details := make([]string, 0, 3)
				details = append(details, tr("matchReason", "reason", matchLabel(*page)))
				if page.TextChanged {
					details = append(details, tr("textChanged"))
				}
				if page.SizeChanged {
					details = append(details, tr("dimensionsChanged"))
				}
				ui.Text(c, strings.Join(details, " · ")).Wrap().TextColor(c.Theme().TextMuted)
				ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
					v.drawPageTabs(c)
					ui.Row(c).Grow(1)
					if visual := page.Visual; visual != nil && visual.ChangedPixels > 0 && v.tab == 0 {
						ui.Text(c, tr("changedPixelsRegions", "pixels", visual.ChangedPixels, "regions", visual.RegionCount)).
							TextColor(c.Theme().TextMuted)
					}
				})
			})
		}
		ui.Column(c).Grow(1).MinHeight(0).Children(func() {
			switch v.tab {
			case 0:
				v.picture.draw(c, v.report, page)
			case 1:
				v.drawText(c, page)
			default:
				v.drawStructure(c, page)
			}
		})
	})
}

func imageDimensions(input compare.Input) string {
	for _, page := range input.Pages {
		if !page.Selected {
			continue
		}
		size := fmt.Sprintf("%d × %d px", page.PixelWidth, page.PixelHeight)
		if input.Format == "ofd" || input.Format == "pdf" {
			return tr("renderedPageDimensions", "page", page.Number, "size", size)
		}
		return size
	}
	return "—"
}

func (v *nativeReport) drawImageInputs(c *ui.Context) {
	columns := []ui.TableColumn{
		{Title: tr("file")}, {Title: tr("size"), Width: 100},
		{Title: tr("type"), Width: 80}, {Title: tr("dimensions"), Width: 160},
	}
	reportSurfaceCard(c).Children(func() {
		reportSectionTitle(c, tr("inputImages"), "")
		ui.Table(c, nil, columns, len(v.report.Inputs), func(row, col int) {
			input := v.report.Inputs[row]
			values := []string{input.Name, fmt.Sprintf("%d B", input.Size), strings.ToUpper(input.Format), imageDimensions(input)}
			ui.Text(c, values[col]).FontSize(13).SingleLine()
		}).FillWidth().Height(float32(44 + len(v.report.Inputs)*46))
		note := "imageComparisonNote"
		if v.report.Image.DocumentInput != 0 {
			note = "imageDocumentComparisonNote"
		}
		reportMuted(c, tr(note))
	})
}

func (v *nativeReport) drawPageTabs(c *ui.Context) {
	tab := v.tab
	if ui.Segmented(c, &tab, tr("visual"), tr("text"), tr("structure")).Label(tr("pageView")).Changed() {
		v.tab = tab
	}
}

func matchLabel(page compare.PageChange) string {
	switch page.Match.Method {
	case "manual":
		return tr("manualMatch")
	case "content":
		return tr("contentMatch")
	case "text":
		return tr("textMatch")
	case "text_similarity":
		return tr("similarityMatch", "similarity", fmt.Sprintf("%.0f", page.Match.TextSimilarity*100))
	case "sequence":
		return tr("sequenceMatch")
	case "number":
		return tr("explicitNumberMatch")
	case "unmatched":
		return tr("unmatched")
	default:
		return tr("autoMatch")
	}
}

// pageText 返回某一侧页面的提取文字。
func (v *nativeReport) pageText(page *compare.PageChange, side int) string {
	inputIndex, number := v.report.Baseline-1, page.Before
	if side == 1 {
		inputIndex, number = v.comparison().Target-1, page.After
	}
	if inputIndex < 0 || inputIndex >= len(v.report.Inputs) {
		return ""
	}
	input := v.report.Inputs[inputIndex]
	if number <= 0 || number > len(input.Pages) {
		return ""
	}
	return input.Pages[number-1].Text
}

func diffSpans(c *ui.Context, spans []compare.TextSpan, side int) []ui.Span {
	t := c.Theme()
	deleteText, deleteFill, insertText, insertFill := diffColors(t.Dark)
	out := make([]ui.Span, 0, len(spans)+1)
	for _, span := range spans {
		if span.Text == "" {
			continue
		}
		switch {
		case span.Kind == "delete" && side == 0:
			out = append(out, ui.Span{Text: span.Text, Color: deleteText, Background: deleteFill, Strikethrough: true})
		case span.Kind == "insert" && side == 1:
			out = append(out, ui.Span{Text: span.Text, Color: insertText, Background: insertFill, Underline: true})
		case span.Kind == "equal":
			out = append(out, ui.Span{Text: span.Text, Color: t.Text})
		}
	}
	return out
}

func (v *nativeReport) drawText(c *ui.Context, page *compare.PageChange) {
	t := c.Theme()
	before, after := v.pageText(page, 0), v.pageText(page, 1)
	if before == "" && after == "" {
		reportMuted(c, tr("noText"))
		return
	}
	if v.textSplit < 20 || v.textSplit > 80 {
		v.textSplit = 50
	}
	note := tr("textHelp")
	if compactReport(c) {
		note = tr("textHelpCompact")
	}
	if page.TextDiffCoarse {
		note = tr("textCoarse")
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, note).Wrap().TextColor(t.TextMuted).Grow(1)
		if page.TextChanged {
			statusBadge(c, "modified", tr("textChanged"))
		} else {
			statusBadge(c, "unchanged", tr("textUnchanged"))
		}
	})
	ui.SplitPercent(c, &v.textSplit, func() {
		v.drawTextPane(c, tr("baseline"), page.Before, before, page.TextDiff, 0, page.TextDiffCoarse)
	}, func() {
		v.drawTextPane(c, tr("target"), page.After, after, page.TextDiff, 1, page.TextDiffCoarse)
	}).Grow(1).MinHeight(0).SplitGap(12).SplitLimits(ui.SplitLimits{FirstMin: 220, SecondMin: 220})
}

func (v *nativeReport) drawTextPane(c *ui.Context, title string, number int, plain string, spans []compare.TextSpan, side int, coarse bool) {
	t := c.Theme()
	ui.Column(c).Label(tr("textPane", "side", title)).FillHeight().MinWidth(0).MinHeight(0).Background(t.Surface).
		Border(1, t.Border).Radius(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Padding(10, 14).
			Background(reportSurfaceAlt(t.Dark)).Children(func() {
			ui.Text(c, title).Bold()
			ui.Text(c, tr("pageNumber", "page", numberLabel(number))).TextColor(t.TextMuted).FontSize(12)
			ui.Row(c).Grow(1)
			ui.Text(c, tr("characterCount", "count", len([]rune(plain)))).FontSize(12).TextColor(t.TextMuted)
		})
		ui.Divider(c)
		scroll := ui.Scroll(c).Grow(1).Padding(14)
		scroll.Selectable()
		scroll.Children(func() {
			if plain == "" {
				ui.Text(c, tr("noSideText")).TextColor(t.TextMuted)
				return
			}
			if coarse || len(spans) == 0 {
				span := ui.Span{Text: plain, Color: t.Text}
				if coarse {
					deleted, deleteFill, inserted, insertFill := diffColors(t.Dark)
					span.Color, span.Background = deleted, deleteFill
					if side == 1 {
						span.Color, span.Background = inserted, insertFill
					}
				}
				ui.RichText(c, span).LineHeight(1.75).Wrap()
				return
			}
			ui.RichText(c, diffSpans(c, spans, side)...).LineHeight(1.75).Wrap()
		})
	})
}
