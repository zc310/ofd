//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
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
	textExpanded *ui.Signal[bool]
	textBlock    *ui.Signal[int]
	textRaw      *ui.Signal[bool]
	report       *compare.Report
	section      *ui.Signal[int]
	page         *ui.Signal[int]
	tab          *ui.Signal[int] // 0 画面，1 文字，2 结构。
	changedOnly  *ui.Signal[bool]
	textSplit    *ui.Signal[float32]
	picture      pagePicture
	file         *ui.Signal[int]
	fileReveal   bool
	fileQuery    *ui.Signal[string]
	fileChanged  *ui.Signal[bool]
	fileStatus   *ui.Signal[string]
	fileRows     []reportFile
	// 长列表的元素，处理器里用它滚动到指定行。
	textList     *ui.ListElement[int, int]
	pageList     *ui.ListElement[int, int]
	fileList     *ui.ListElement[int, int]
	textRawLists [2]*ui.ListElement[int, int]
	compact      bool
	// rev 在整份报告替换时递增，让捕获报告数据的区域重建。
	rev *ui.Signal[uint64]
}

// init 建立审阅位置的信号；重复调用保留已有信号。
func (v *nativeReport) init() {
	if v.section != nil {
		return
	}
	v.section = ui.NewSignal(reportOverview)
	v.page = ui.NewSignal(-1)
	v.tab = ui.NewSignal(0)
	v.changedOnly = ui.NewSignal(false)
	v.textSplit = ui.NewSignal(float32(50))
	v.textExpanded = ui.NewSignal(false)
	v.textBlock = ui.NewSignal(-1)
	v.textRaw = ui.NewSignal(false)
	v.file = ui.NewSignal(-1)
	v.fileQuery = ui.NewSignal("")
	v.fileChanged = ui.NewSignal(false)
	v.fileStatus = ui.NewSignal("")
	v.rev = ui.NewSignal(uint64(0))
}

func (v *nativeReport) setReport(report *compare.Report, preserve bool) {
	v.init()
	oldReport := v.report
	oldSection, oldPage, oldTab := v.section.Peek(), v.page.Peek(), v.tab.Peek()
	oldChanged := v.changedOnly.Peek()
	oldExpanded, oldBlock, oldRaw := v.textExpanded.Peek(), v.textBlock.Peek(), v.textRaw.Peek()
	v.report = report
	v.textRows = nil
	v.fileRows = nil
	v.fileReveal = false
	v.picture = pagePicture{}
	v.section.Set(reportOverview)
	v.page.Set(-1)
	v.tab.Set(0)
	v.changedOnly.Set(false)
	v.textSplit.Set(50)
	v.textExpanded.Set(false)
	v.textBlock.Set(-1)
	v.textRaw.Set(false)
	v.file.Set(-1)
	v.fileQuery.Set("")
	v.fileChanged.Set(false)
	v.fileStatus.Set("")
	v.rev.Update(func(n uint64) uint64 { return n + 1 })
	if report.Text != nil {
		if preserve && oldReport != nil && oldReport.Text != nil {
			v.textExpanded.Set(oldExpanded)
			v.textBlock.Set(oldBlock)
			v.textRaw.Set(oldRaw)
			if v.textBlock.Peek() >= len(v.comparison().Text.Blocks) {
				v.textBlock.Set(-1)
			}
		}
		v.rebuildTextRows()
		return
	}
	if !preserve || oldReport == nil {
		return
	}
	v.tab.Set(oldTab)
	v.changedOnly.Set(oldChanged)
	v.section.Set(oldSection)
	if oldPage >= 0 && oldPage < len(oldReport.Comparisons[0].Pages) {
		previous := oldReport.Comparisons[0].Pages[oldPage]
		for i, page := range v.comparison().Pages {
			if page.Before == previous.Before && page.After == previous.After {
				v.page.Set(i)
				break
			}
		}
	}
	if v.section.Peek() == reportPages && v.page.Peek() < 0 {
		v.section.Set(reportOverview)
	}
	if v.section.Peek() == reportFiles && !v.report.HasPackageComparison() {
		v.section.Set(reportOverview)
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
	v.init()
	switch {
	case page == -2:
		v.section.Set(reportFiles)
		v.page.Set(-1)
		return
	case page < 0:
		v.section.Set(reportOverview)
		v.page.Set(-1)
		return
	}
	if v.page.Peek() != page {
		v.page.Set(page)
		v.picture = pagePicture{}
	}
	v.section.Set(reportPages)
}

// step 同时遍历页面与页内变化区域；结构变化页也参与导航。
func (v *nativeReport) step(direction int) {
	v.init()
	if v.report.Text != nil {
		v.stepText(direction)
		return
	}
	pages := v.comparison().Pages
	if len(pages) == 0 {
		return
	}
	v.picture.init()
	page := v.page.Peek()
	if page >= 0 && page < len(pages) && v.tab.Peek() == 0 {
		if visual := pages[page].Visual; visual != nil && len(visual.Regions) > 0 {
			region := v.picture.region.Peek()
			next := region + direction
			if region < 0 {
				next = 0
				if direction < 0 {
					next = len(visual.Regions) - 1
				}
			}
			if next >= 0 && next < len(visual.Regions) {
				v.picture.focus(visual, next)
				v.section.Set(reportPages)
				return
			}
		}
	}
	start := page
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
		if visual := pages[i].Visual; visual != nil && len(visual.Regions) > 0 && v.tab.Peek() == 0 {
			region := 0
			if direction < 0 {
				region = len(visual.Regions) - 1
			}
			v.picture.focus(visual, region)
		}
		row := i
		if v.changedOnly.Peek() {
			row = 0
			for _, page := range pages[:i] {
				if changedPage(page) {
					row++
				}
			}
		}
		if v.pageList != nil {
			v.pageList.ScrollTo(row, s.Center)
		}
		return
	}
}

func (v *nativeReport) draw() {
	if v.report == nil {
		return
	}
	v.init()
	responsive(func(compact bool) {
		v.compact = compact
		// 新报告替换时重建，页内导航由更细的信号区域处理。
		ui.DynamicOn(v.rev.Get, func(uint64) {
			if v.report.Text != nil {
				v.drawPlainText()
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0)).Children(func() {
				v.drawNavigation()
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Background(s.Palette.Background)).Children(func() {
					type reportKey struct{ section, page, tab int }
					ui.DynamicOn(func() reportKey {
						return reportKey{v.section.Get(), v.page.Get(), v.tab.Get()}
					}, func(key reportKey) {
						switch key.section {
						case reportFiles:
							v.drawFiles()
						case reportOverview:
							v.drawOverview()
						default:
							v.drawPage()
						}
					})
				})
			})
		})
	})
}

func reportSurfaceCard() ui.Element {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	padding, gap := float32(20), float32(12)
	if compactReport() {
		padding, gap = 12, 8
	}
	return ui.Column().Style(s.Width(s.Fill), s.Padding(padding), s.Gap(gap), s.Background(s.Palette.
		Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
		Border), s.Radius(10), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: reportShadow(t.Dark)}))
}

func reportSectionTitle(title, detail string) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(title).Style(s.FontSize(18), s.FontWeight(s.Bold))
		if detail != "" {
			ui.Text(detail).Style(s.TextColor(s.Palette.TextMuted))
		}
	})
}

func reportMuted(text string) {
	ui.Text(text).Style(s.TextColor(s.Palette.TextMuted))
}

func selectable(text string) {
	ui.Text(text).Selectable()
}

func disclosure(title string, expanded bool, draw func()) {
	open := ui.NewSignal(expanded)
	ui.Collapsible(title, open, draw)
}

func statusBadge(status, label string) {
	c := ui.Current()
	foreground, background := statusColors(ui.Untrack(c.Theme).Dark, status)
	ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Bold), s.SingleLine(true), s.TextColor(foreground), s.Background(background), s.Padding(2, 8), s.Radius(6))
}

func pageStatusBadge(page compare.PageChange) {
	label := tr("unchangedContent")
	status := "unchanged"
	if changedPage(page) {
		label, status = tr("foundChanges"), "modified"
	}
	statusBadge(status, label)
}

func (v *nativeReport) drawNavigation() {
	pages := v.comparison().Pages
	changed := 0
	for _, page := range pages {
		if changedPage(page) {
			changed++
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(10, 16), s.Gap(8), s.Background(s.Palette.
		Surface), s.BorderColor(s.Palette.
		Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			sections := []string{tr("overview"), tr("pageReview")}
			if v.report.Image != nil {
				sections[1] = tr("imageReview")
			}
			if v.report.HasPackageComparison() {
				sections = append(sections, tr("internalFiles"))
			}
			ui.DynamicOn(v.section.Get, func(section int) {
				selected := ui.NewSignal(section)
				ui.Segmented(selected, sections...).OnChange(func() {
					v.switchSection(selected.Peek())
				})
			})
			ui.Row().Style(s.Grow(1))
			ui.Button(tr("previousDifference")).Disabled(changed == 0).OnClick(func() {
				v.step(-1)
			})
			ui.Button(tr("nextDifference")).Disabled(changed == 0).OnClick(func() {
				v.step(1)
			})
			if changed > 0 {
				label := tr("changedPagesCount", "count", changed)
				if v.report.Image != nil {
					label = tr("imagesDifferent")
				}
				ui.Text(label).Style(s.TextColor(s.Palette.Warning), s.FontWeight(s.Bold))
			}
		})
		ui.Show(func() bool {
			return v.section.Get() == reportPages && v.report.Image == nil
		}, func() {
			v.drawPageBar(pages)
		})
	})
}

func (v *nativeReport) switchSection(section int) {
	if section == v.section.Peek() {
		return
	}
	switch section {
	case reportOverview:
		v.section.Set(reportOverview)
		v.page.Set(-1)
	case reportFiles:
		v.choosePage(-2)
	case reportPages:
		v.section.Set(reportPages)
		if page := v.page.Peek(); page < 0 || page >= len(v.comparison().Pages) {
			v.page.Set(v.firstChanged())
			if v.page.Peek() < 0 && len(v.comparison().Pages) > 0 {
				v.page.Set(0)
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

// pageIndices 返回页选择器显示的页序号，按「只看变化」筛选。
func (v *nativeReport) pageIndices(pages []compare.PageChange, changedOnly bool) []int {
	indices := make([]int, 0, len(pages))
	for i, page := range pages {
		if changedOnly && !changedPage(page) {
			continue
		}
		indices = append(indices, i)
	}
	return indices
}

// pageBarKey 是页选择器重建所依据的页与筛选状态。
type pageBarKey struct {
	page        int
	changedOnly bool
}

func (v *nativeReport) drawPageBar(pages []compare.PageChange) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		ui.Checkbox(v.changedOnly, tr("changedOnly")).OnChange(func() {
			page := v.page.Peek()
			if v.changedOnly.Peek() && page >= 0 && page < len(pages) && !changedPage(pages[page]) {
				if first := v.firstChanged(); first >= 0 {
					v.choosePage(first)
				}
			}
		})
		ui.DynamicOn(func() pageBarKey {
			return pageBarKey{v.page.Get(), v.changedOnly.Get()}
		}, func(key pageBarKey) {
			options := make([]string, 0, len(pages))
			indices := make([]int, 0, len(pages))
			choice := 0
			for _, i := range v.pageIndices(pages, key.changedOnly) {
				page := pages[i]
				if i == key.page {
					choice = len(options)
				}
				indices = append(indices, i)
				options = append(options, fmt.Sprintf("%d. %s", len(options)+1, pageLabel(page)))
			}
			position := tr("noPageSelected")
			if key.page >= 0 && key.page < len(pages) {
				position = tr("pagePosition", "page", key.page+1, "pages", len(pages))
				if key.changedOnly && changedPage(pages[key.page]) {
					position = tr("changedPagePosition", "page", choice+1, "pages", len(options))
				} else if key.changedOnly {
					position = tr("currentPageUnchanged")
				}
			}
			if len(options) == 0 {
				ui.Text(tr("noChangedPages")).Style(s.TextColor(s.Palette.TextMuted))
			} else {
				selected := ""
				if key.page >= 0 {
					selected = options[choice]
				}
				choice := ui.NewSignal(selected)
				ui.Select(choice, options).Style(s.Width(220)).Label(tr("jumpToPage")).OnChange(func() {
					for i, option := range options {
						if option == choice.Peek() {
							v.choosePage(indices[i])
							break
						}
					}
				})
			}
			ui.Text(position).Style(s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (v *nativeReport) drawReportScroll(draw func()) {
	padding, gap := float32(20), float32(16)
	if v.compact {
		padding, gap = 8, 10
	}
	ui.ScrollView().Label(tr("reportBody")).Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Label(tr("reportContent")).Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(padding), s.Gap(gap)).Children(draw)
	})
}

func (v *nativeReport) drawReportStage(draw func()) {
	padding, gap := float32(16), float32(12)
	if v.compact {
		padding, gap = 8, 6
	}
	ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Padding(padding), s.Gap(gap)).Children(draw)
}

func (v *nativeReport) drawOverview() {
	result := v.comparison()
	v.drawReportScroll(func() {
		v.drawVerdict()
		v.drawMetrics()
		v.drawInputs()
		v.drawDirectories()
		v.drawConditions()
		if v.report.Image == nil {
			v.drawPageDirectory()
		}
		v.drawMetadata()
		v.drawEnvironment()
		if structure := result.PDFStructure; structure != nil {
			reportCareNote(tr("structureSummary", "bytes", yesNo(structure.FileBytesEqual),
				"structure", yesNo(structure.Equal), "pages", structure.ChangedPages))
			v.drawFontList(structure)
		}
		for _, warning := range result.CoverageWarnings {
			ui.Text(diagnostic(warning)).Style(s.TextColor(s.Palette.Warning), s.Background(s.RGBA(188, 130, 21, 0.12)), s.Padding(10, 12), s.Radius(6))
		}
	})
}

func reportCareNote(text string) {
	ui.Text(text).Style(s.TextColor(s.Palette.TextMuted), s.Background(s.Palette.SurfaceHover), s.Padding(8, 10), s.Radius(6))
}

func (v *nativeReport) drawVerdict() {
	result := v.comparison()
	report := v.report
	changed := reportHasChanges(report)
	status, statusLabel := "unchanged", tr("unchangedContent")
	if changed {
		status, statusLabel = "modified", tr("differences")
	}
	reportSurfaceCard().Style(s.Padding(24)).Children(func() {
		if report.PageSelection != nil {
			reportCareNote(tr("documentSelectionNote"))
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(12)).Children(func() {
			ui.Text(reportVerdict(report)).Style(s.FontSize(28), s.FontWeight(s.Bold), s.Balance(true))
			ui.Row().Style(s.Grow(1))
			statusBadge(status, statusLabel)
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(report.Inputs[report.Baseline-1].Name).Style(s.FontWeight(s.Bold))
			ui.Text("→").Style(s.TextColor(s.Palette.TextMuted))
			ui.Text(report.Inputs[result.Target-1].Name).Style(s.FontWeight(s.Bold))
			ui.Row().Style(s.Grow(1))
			first := v.firstChanged()
			label := tr("firstDifference")
			if first < 0 && len(result.Pages) > 0 {
				first, label = 0, tr("viewPage")
			}
			if report.Image != nil {
				label = tr("viewImage")
			}
			if first >= 0 {
				ui.PrimaryButton(label).OnClick(func() {
					v.choosePage(first)
					if visual := result.Pages[first].Visual; visual != nil && len(visual.Regions) > 0 {
						v.picture.focus(visual, 0)
					}
				})
			}
			if report.HasPackageComparison() {
				ui.Button(tr("viewInternalFiles")).OnClick(func() {
					v.choosePage(-2)
				})
			}
		})
		if result.PDFStructure != nil && result.PDFStructure.CreationDateOnly != nil {
			drawValueChanges([]compare.ValueChange{*result.PDFStructure.CreationDateOnly})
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

func (v *nativeReport) drawMetrics() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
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
	ui.Box().Style(s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(12)).Children(func() {
		for i, metric := range metrics {
			ui.Column().Key(i).Style(s.Padding(16), s.Gap(2), s.Background(reportSurfaceAlt(t.Dark)), s.BorderWidth(1), s.BorderColor(s.Palette.
				Border), s.Radius(8)).Children(func() {
				ui.Text(metric.value).Style(s.FontSize(28), s.FontWeight(s.Bold), s.TextColor(reportAccentText(t.Dark)))
				ui.Text(metric.label).Style(s.TextColor(s.Palette.TextMuted))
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

// rowIndices 返回 0 到 n-1，供以序号为键的表格和列表使用。
func rowIndices(n int) []int {
	return slices.Collect(func(yield func(int) bool) {
		for i := range n {
			if !yield(i) {
				return
			}
		}
	})
}

func (v *nativeReport) drawInputs() {
	if v.report.Image != nil {
		v.drawImageInputs()
		return
	}

	report := v.report
	columns := []ui.TableColumn{
		{Title: tr("file")},
		{Title: tr("size"), Width: 92, Align: s.End},
		{Title: tr("documents"), Width: 92, Align: s.End},
		{Title: tr("pagesSelected"), Width: 130, Align: s.End},
		{Title: tr("summary"), Width: 170},
	}
	height := float32(44 + len(report.Inputs)*46)
	reportSurfaceCard().Children(func() {
		reportSectionTitle(tr("inputDocuments"), tr("inputCount", "count", len(report.Inputs)))
		ui.Table(rowIndices(len(report.Inputs)), func(i int) int { return i }, columns, func(row, col int) {
			input := report.Inputs[row]
			switch col {
			case 0:
				ui.Column().Style(s.Gap(1)).Children(func() {
					ui.Text(input.Name).Style(s.FontWeight(s.Bold), s.SingleLine(true))
					if input.SHA256 != "" {
						ui.Text("SHA-256 "+shortHash(input.SHA256)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
				})
			case 1:
				ui.Textf("%d B", input.Size).Style(s.FontSize(13))
			case 2:
				ui.Text(strconv.Itoa(input.Documents)).Style(s.FontSize(13))
			case 3:
				ui.Textf("%d / %d", len(input.Pages), selectedPages(input)).Style(s.FontSize(13))
			case 4:
				text := tr("packageFileCount", "count", len(input.Files))
				if report.PDF != nil || report.PageSelection != nil {
					text = shortHash(input.SHA256)
				} else if report.CrossFormat {
					text = tr("crossFormat")
				}
				ui.Text(text).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			}
		}).Style(s.Width(s.Fill), s.Height(height))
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

func (v *nativeReport) drawDirectories() {
	c := ui.Current()
	if !v.report.HasPackageComparison() {
		return
	}
	baseline := v.report.Inputs[v.report.Baseline-1].Directories
	target := v.report.Inputs[v.comparison().Target-1].Directories
	if len(baseline) == 0 && len(target) == 0 {
		return
	}
	t := ui.Untrack(c.Theme)
	reportSurfaceCard().Children(func() {
		disclosure(tr("directories"), false, func() {
			columns := []struct {
				title string
				items []string
			}{{tr("beforeDirectories"), baseline}, {tr("afterDirectories"), target}}
			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(12)).Children(func() {
				for i, column := range columns {
					ui.Column().Key(i).Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(6)).Children(func() {
						ui.Text(column.title).Style(s.FontWeight(s.Bold))
						if len(column.items) == 0 {
							ui.Text(tr("noDirectories")).Style(s.TextColor(s.Palette.TextMuted))
							return
						}
						ui.ScrollView().Style(s.Height(180), s.Padding(8), s.Background(reportSurfaceAlt(t.Dark)), s.Radius(6)).Children(func() {
							ui.Text(strings.Join(column.items, "\n")).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.
								TextMuted)).Selectable()
						})
					})
				}
			})
			for _, item := range v.comparison().DirectoriesAdded {
				statusBadge("added", tr("added")+" "+item+"/")
			}
			for _, item := range v.comparison().DirectoriesRemoved {
				statusBadge("removed", tr("removed")+" "+item+"/")
			}
		})
	})
}

func (v *nativeReport) drawConditions() {
	report := v.report
	reportSurfaceCard().Children(func() {
		reportSectionTitle(tr("conditions"), "")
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
			ui.Row().Key(i).Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
				ui.Text(row[0]).Style(s.Width(160), s.TextColor(s.Palette.TextMuted))
				ui.Text(row[1]).Selectable().Style(s.Grow(1))
			})
		}
	})
}

func (v *nativeReport) drawPageDirectory() {
	c := ui.Current()
	pages := v.comparison().Pages
	reportSurfaceCard().Children(func() {
		reportSectionTitle(tr("pageDirectory"), tr("pagePairCount", "count", len(pages), "changed", countChanged(pages)))
		ui.Checkbox(v.changedOnly, tr("changedOnly"))
		indices := func() []int {
			return v.pageIndices(pages, v.changedOnly.Get())
		}
		ui.Show(func() bool { return len(indices()) == 0 }, func() {
			reportMuted(tr("noMatchingPages"))
		})
		ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			page := pages[i]
			label := tr("openPage", "page", pageLabel(page))
			button := ui.Button("").Label(label).Style(s.Width(s.Fill), s.Padding(6, 10), s.Dynamic(func() s.Attr {
				if v.page.Get() == i {
					return s.Background(s.Palette.SurfacePressed)
				}
				return s.Attr{}
			}))
			button.OnClick(func() {
				v.choosePage(i)
			})
			button.Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
					status := page.Status
					if changedPage(page) && status == "unchanged" {
						status = "modified"
					}
					foreground, background := statusColors(ui.Untrack(c.Theme).Dark, status)
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(foreground), s.NoShrink(true))
					ui.Text(tr("beforePage", "page", numberLabel(page.Before))).Style(s.Width(140))
					ui.Text("→").Style(s.TextColor(s.Palette.TextMuted))
					ui.Text(tr("afterPage", "page", numberLabel(page.After))).Style(s.Width(140))
					ui.Row().Style(s.Grow(1))
					traits := pageTraits(page)
					if traits != "" {
						ui.Text(traits).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
					}
					if changedPage(page) {
						ui.Text(tr("changed")).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(foreground), s.Background(background), s.Padding(2, 8), s.Radius(6))
					}
				})
			})
		}).Style(s.Grow(1), s.Height(func() float32 {
			return float32(min(len(indices()), 9) * 48)
		}))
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

func (v *nativeReport) drawMetadata() {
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
	reportSurfaceCard().Children(func() {
		disclosure(tr("metadata"), false, func() {
			for i, input := range report.Inputs {
				if len(input.Metadata) == 0 {
					continue
				}
				ui.Column().Key(i).Style(s.Gap(8)).Children(func() {
					ui.Text(input.Name).Style(s.FontWeight(s.Bold))
					columns := []ui.TableColumn{
						{Title: tr("documentID"), Width: 140},
						{Title: tr("title")},
						{Title: tr("author"), Width: 140},
						{Title: tr("subject"), Width: 140},
						{Title: tr("creator"), Width: 140},
					}
					ui.Table(rowIndices(len(input.Metadata)), func(i int) int { return i }, columns, func(row, col int) {
						meta := input.Metadata[row]
						text := []string{
							fmt.Sprintf("%d / %s", meta.Number, meta.ID),
							meta.Title,
							meta.Author,
							meta.Subject,
							meta.Creator,
						}[col]
						ui.Text(text).Style(s.FontSize(13))
					}).Style(s.Width(s.Fill), s.Height(float32(44+min(len(input.Metadata), 8)*42)))
				})
			}
		})
	})
}

// environmentGroup 是渲染环境卡片中的分组标题。
func environmentGroup(title string) {
	ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.Padding(0, 0, 2))
}

// environmentRow 显示渲染环境的一项，标签列对齐。
func environmentRow(label, value string) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
		ui.Text(label).Style(s.Width(90), s.NoShrink(true), s.TextColor(s.Palette.TextMuted))
		ui.Text(value).Selectable().Style(s.Grow(1), s.MinWidth(0))
	})
}

func (v *nativeReport) drawEnvironment() {
	env := v.report.Environment
	if env == nil {
		return
	}
	reportSurfaceCard().Children(func() {
		disclosure(tr("environment"), false, func() {
			platform := env.Platform + " · Go " + env.GoVersion
			if env.OSVersion != "" {
				platform = env.OSVersion + " · " + platform
			}
			environmentRow(tr("platform"), platform)
			if env.BuildRevision != "" {
				environmentRow(tr("programBuildRevision"), env.BuildRevision)
			}
			if env.BuildModified != nil {
				environmentRow(tr("programBuildModified"), yesNo(*env.BuildModified))
			}
			if len(env.Renderers) > 0 {
				environmentGroup(tr("renderer"))
				for _, name := range slices.Sorted(maps.Keys(env.Renderers)) {
					environmentRow(name, diagnostic(env.Renderers[name]))
				}
			}
			if len(env.Tools) > 0 {
				environmentGroup(tr("tool"))
				for _, name := range slices.Sorted(maps.Keys(env.Tools)) {
					environmentRow(name, env.Tools[name])
				}
			}
			if v.report.Image != nil && v.report.Image.DocumentInput == 0 {
				return
			}
			environmentGroup(tr("fontEnvironment"))
			status := tr("fontsUnavailable")
			if env.Fonts.Status == "available" {
				status = tr("availableFonts", "count", len(env.Fonts.Catalog))
			}
			environmentRow(tr("fontSource"), env.Fonts.Source+" · "+status)
			if env.Fonts.CatalogSHA256 != "" {
				environmentRow(tr("fontListHash"), env.Fonts.CatalogSHA256)
			}
			ui.Text(diagnostic(env.Fonts.Note)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			if len(env.Fonts.Catalog) > 0 {
				disclosure(tr("fontCount", "count", len(env.Fonts.Catalog)), false, func() {
					columns := []ui.TableColumn{{Title: tr("fontFamily")}, {Title: tr("fontStyle"), Width: 180}}
					ui.Table(rowIndices(len(env.Fonts.Catalog)), func(i int) int { return i }, columns, func(row, col int) {
						font := env.Fonts.Catalog[row]
						text := font.Family
						if col == 1 {
							text = font.Style
						}
						ui.Text(text).Style(s.FontSize(13))
					}).Style(s.Width(s.Fill), s.Height(float32(min(260, 40+len(env.Fonts.Catalog)*30))))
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

func (v *nativeReport) drawPage() {
	pages := v.comparison().Pages
	pageIndex := v.page.Peek()
	if pageIndex < 0 || pageIndex >= len(pages) {
		reportMuted(tr("noReviewPages"))
		return
	}
	page := &pages[pageIndex]
	if v.report.Image != nil {
		v.drawReportStage(func() {
			reportSurfaceCard().Children(func() {
				if v.compact {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12)).Children(func() {
						ui.Text(tr("imageReview")).Style(s.FontWeight(s.Bold))
						ui.Text(imageDimensions(v.report.Inputs[0])+" → "+imageDimensions(v.report.Inputs[1])).
							Style(s.SingleLine(true), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				reportSectionTitle(tr("imageReview"), "")
				for _, input := range v.report.Inputs {
					ui.Text(input.Name + " · " + imageDimensions(input))
				}
			})
			v.picture.draw(v.report, page, v.compact)
		})
		return
	}
	v.drawReportStage(func() {
		if v.compact {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10), s.Padding(6, 10), s.Background(s.Palette.
				Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
				Border), s.Radius(8)).Children(func() {
				ui.Text(tr("pagePair", "before", numberLabel(page.Before), "after", numberLabel(page.After))).
					Style(s.FontWeight(s.Bold)).Tooltip(tr("matchReason", "reason", matchLabel(*page)))
				pageStatusBadge(*page)
				if page.Moved {
					statusBadge("moved", tr("pageMoved"))
				}
				ui.Row().Style(s.Grow(1))
				v.drawPageTabs()
			})
		} else {
			reportSurfaceCard().Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10)).Children(func() {
					ui.Text(tr("pagePair", "before", numberLabel(page.Before), "after", numberLabel(page.After))).
						Style(s.FontSize(22), s.FontWeight(s.Bold))
					pageStatusBadge(*page)
					if page.Moved {
						statusBadge("moved", tr("pageMoved"))
					}
					ui.Row().Style(s.Grow(1))
					traits := pageTraits(*page)
					if traits != "" {
						ui.Text(traits).Style(s.TextColor(s.Palette.TextMuted))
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
				ui.Text(strings.Join(details, " · ")).Style(s.TextColor(s.Palette.TextMuted))
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10)).Children(func() {
					v.drawPageTabs()
					ui.Row().Style(s.Grow(1))
					if visual := page.Visual; visual != nil && visual.ChangedPixels > 0 && v.tab.Peek() == 0 {
						ui.Text(tr("changedPixelsRegions", "pixels", visual.ChangedPixels, "regions", visual.RegionCount)).
							Style(s.TextColor(s.Palette.TextMuted))
					}
				})
			})
		}
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			switch v.tab.Peek() {
			case 0:
				v.picture.draw(v.report, page, v.compact)
			case 1:
				v.drawText(page)
			default:
				v.drawStructure(page)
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

func (v *nativeReport) drawImageInputs() {
	columns := []ui.TableColumn{
		{Title: tr("file")}, {Title: tr("size"), Width: 100},
		{Title: tr("type"), Width: 80}, {Title: tr("dimensions"), Width: 160},
	}
	reportSurfaceCard().Children(func() {
		reportSectionTitle(tr("inputImages"), "")
		ui.Table(rowIndices(len(v.report.Inputs)), func(i int) int { return i }, columns, func(row, col int) {
			input := v.report.Inputs[row]
			values := []string{input.Name, fmt.Sprintf("%d B", input.Size), strings.ToUpper(input.Format), imageDimensions(input)}
			ui.Text(values[col]).Style(s.FontSize(13), s.SingleLine(true))
		}).Style(s.Width(s.Fill), s.Height(float32(44+len(v.report.Inputs)*46)))
		note := "imageComparisonNote"
		if v.report.Image.DocumentInput != 0 {
			note = "imageDocumentComparisonNote"
		}
		reportMuted(tr(note))
	})
}

func (v *nativeReport) drawPageTabs() {
	ui.Segmented(v.tab, tr("visual"), tr("text"), tr("structure")).Label(tr("pageView"))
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

func diffSpans(spans []compare.TextSpan, side int) []ui.Span {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	deleteText, deleteFill, insertText, insertFill := diffColors(t.Dark)
	out := make([]ui.Span, 0, len(spans)+1)
	for _, span := range spans {
		if span.Text == "" {
			continue
		}
		switch {
		case span.Kind == "delete" && side == 0:
			out = append(out, ui.Span{Text: span.Text, Style: s.Of(s.TextColor(deleteText), s.Background(deleteFill), s.Strikethrough(true))})
		case span.Kind == "insert" && side == 1:
			out = append(out, ui.Span{Text: span.Text, Style: s.Of(s.TextColor(insertText), s.Background(insertFill), s.Underline(true))})
		case span.Kind == "equal":
			out = append(out, ui.Span{Text: span.Text, Style: s.TextColor(s.Palette.Text)})
		}
	}
	return out
}

func (v *nativeReport) drawText(page *compare.PageChange) {
	before, after := v.pageText(page, 0), v.pageText(page, 1)
	if before == "" && after == "" {
		reportMuted(tr("noText"))
		return
	}
	note := tr("textHelp")
	if v.compact {
		note = tr("textHelpCompact")
	}
	if page.TextDiffCoarse {
		note = tr("textCoarse")
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(note).Style(s.TextColor(s.Palette.TextMuted), s.Grow(1))
		if page.TextChanged {
			statusBadge("modified", tr("textChanged"))
		} else {
			statusBadge("unchanged", tr("textUnchanged"))
		}
	})
	ui.SplitPercent(v.textSplit, func() {
		v.drawTextPane(tr("baseline"), page.Before, before, page.TextDiff, 0, page.TextDiffCoarse)
	}, func() {
		v.drawTextPane(tr("target"), page.After, after, page.TextDiff, 1, page.TextDiffCoarse)
	}).Gap(12).Limits(ui.SplitLimits{FirstMin: 220, SecondMin: 220}).Style(s.Grow(1), s.MinHeight(0))
}

func (v *nativeReport) drawTextPane(title string, number int, plain string, spans []compare.TextSpan, side int, coarse bool) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	ui.Column().Label(tr("textPane", "side", title)).Style(s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.
		Border), s.Radius(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(10, 14), s.Background(reportSurfaceAlt(t.Dark))).Children(func() {
			ui.Text(title).Style(s.FontWeight(s.Bold))
			ui.Text(tr("pageNumber", "page", numberLabel(number))).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
			ui.Row().Style(s.Grow(1))
			ui.Text(tr("characterCount", "count", len([]rune(plain)))).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Divider()
		scroll := ui.ScrollView().Style(s.Grow(1), s.Padding(14))
		scroll.Selectable()
		scroll.Children(func() {
			if plain == "" {
				ui.Text(tr("noSideText")).Style(s.TextColor(s.Palette.TextMuted))
				return
			}
			if coarse || len(spans) == 0 {
				color, fill := s.Palette.Text, s.Transparent
				if coarse {
					deleted, deleteFill, inserted, insertFill := diffColors(t.Dark)
					color, fill = deleted, deleteFill
					if side == 1 {
						color, fill = inserted, insertFill
					}
				}
				ui.Spans([]ui.Span{{Text: plain, Style: s.Of(s.TextColor(color), s.Background(fill))}}).
					Style(s.LineHeight(1.75), s.Wrap(true))
				return
			}
			ui.Spans(diffSpans(spans, side)).Style(s.LineHeight(1.75), s.Wrap(true))
		})
	})
}
