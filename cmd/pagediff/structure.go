//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/zc310/ofd/pkg/compare"
)

func drawValueChanges(changes []compare.ValueChange) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	value := func(text *string) string {
		if text == nil {
			return tr("missing")
		}
		return *text
	}
	for i, change := range changes {
		ui.Column().Key(fmt.Sprintf("value:%d", i)).Style(s.Width(s.Fill), s.Gap(8), s.Padding(10), s.Background(reportSurfaceAlt(t.Dark)), s.Radius(8)).Children(func() {
			ui.Text(change.Path).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted)).
				Selectable()
			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(10)).Children(func() {
				ui.Column().Style(s.Gap(3), s.Padding(8), s.Background(s.Palette.Surface), s.Radius(6)).Children(func() {
					ui.Text(tr("before")).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.Text(value(change.Before)).Selectable().Style(s.TextColor(s.Palette.Danger))
				})
				ui.Column().Style(s.Gap(3), s.Padding(8), s.Background(s.Palette.Surface), s.Radius(6)).Children(func() {
					ui.Text(tr("after")).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
					ui.Text(value(change.After)).Selectable().Style(s.TextColor(s.Palette.Success))
				})
			})
		})
	}
}

// structureTexts 从对齐行还原两侧文本，不把缺失行当作空行。
func structureTexts(blocks []compare.XMLViewBlock) (string, string) {
	var before, after strings.Builder
	for _, block := range blocks {
		for _, line := range block.Lines {
			if line.BeforeNumber > 0 {
				before.WriteString(line.Before)
				before.WriteByte('\n')
			}
			if line.AfterNumber > 0 {
				after.WriteString(line.After)
				after.WriteByte('\n')
			}
		}
	}
	return before.String(), after.String()
}

// drawXMLBlocks 用只读左右对照显示规范化 XML 或 PDF 绘图指令。
func drawXMLBlocks(blocks []compare.XMLViewBlock, height float32, kind string) {
	oldText, newText := structureTexts(blocks)
	if oldText == "" && newText == "" {
		return
	}
	view := &editor.DiffState{
		Old: editor.NewBuffer(oldText), New: editor.NewBuffer(newText),
		Wrap: true, Editable: false,
	}
	ui.Column().Key("structure-diff").Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Text(tr("beforeStructure", "kind", kind)).Style(s.Grow(1), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			ui.Text(tr("afterStructure", "kind", kind)).Style(s.Grow(1), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
		})
		editor.DiffView(view).Style(s.Width(s.Fill), s.Height(height), s.BorderWidth(1),
			s.BorderColor(s.Palette.Border), s.Radius(8))
	})
}

func (v *nativeReport) drawStructure(page *compare.PageChange) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	v.drawReportScroll(func() {
		structure := page.PDFStructure
		if structure == nil {
			reportSurfaceCard().Children(func() {
				reportSectionTitle(tr("structureDetails"), "")
				switch {
				case v.report.PageSelection != nil:
					reportMuted(tr("documentSelectionNote"))
				case v.report.CrossFormat:
					reportMuted(tr("crossStructureNote"))
				case v.report.PDF == nil:
					reportMuted(tr("ofdStructureNote"))
				default:
					reportMuted(tr("noStructure"))
				}
			})
			return
		}
		reportSurfaceCard().Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10)).Children(func() {
				ui.Text(tr("pdfStructure")).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Row().Style(s.Grow(1))
				if structure.Equal {
					statusBadge("unchanged", tr("structureEqual"))
				} else {
					statusBadge("modified", tr("structureDifferent"))
				}
			})
			sizes := make([]string, 0, 2)
			for side, number := range []int{page.Before, page.After} {
				input := v.report.Inputs[v.report.Baseline-1]
				role := tr("before")
				if side == 1 {
					input, role = v.report.Inputs[v.comparison().Target-1], tr("after")
				}
				if number > 0 && number <= len(input.Pages) {
					p := input.Pages[number-1]
					sizes = append(sizes, fmt.Sprintf("%s %.2f × %.2f mm", role, p.Width, p.Height))
				}
			}
			details := make([]string, 0, 1+len(sizes))
			details = append(details, tr("matchReason", "reason", matchLabel(*page)))
			details = append(details, sizes...)
			ui.Text(strings.Join(details, "　·　")).Style(s.TextColor(s.Palette.TextMuted))
			if page.Match.SearchLimited {
				ui.Text(tr("similarityLimited")).Style(s.TextColor(s.Palette.Warning))
			}
			disclosure(tr("pageProcessing"), false, func() {
				for _, row := range [][2]string{
					{tr("textChange"), yesNo(page.TextChanged)},
					{tr("dimensionChange"), yesNo(page.SizeChanged)},
					{tr("pageMovement"), yesNo(page.Moved)},
				} {
					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
						ui.Text(row[0]).Style(s.Width(150), s.TextColor(s.Palette.TextMuted))
						ui.Text(row[1])
					})
				}
				for side, number := range []int{page.Before, page.After} {
					input := v.report.Inputs[v.report.Baseline-1]
					role := tr("before")
					if side == 1 {
						input, role = v.report.Inputs[v.comparison().Target-1], tr("after")
					}
					if number > 0 && number <= len(input.Pages) {
						p := input.Pages[number-1]
						selectable(tr("pageHash", "side", role, "rotation", p.Rotation, "hash", shortHash(p.ContentSHA256)))
					}
				}
			})
		})
		if len(structure.Fields) > 0 {
			reportSurfaceCard().Children(func() {
				reportSectionTitle(tr("fieldChanges"), tr("itemCount", "count", len(structure.Fields)))
				drawValueChanges(structure.Fields)
			})
		}
		for i, program := range structure.Programs {
			reportSurfaceCard().Key(fmt.Sprintf("program:%d", i)).Children(func() {
				ui.Text(program.Path).Style(s.FontWeight(s.Bold)).Selectable()
				reportMuted(tr("sideHashes", "before", shortHash(program.BeforeSHA256), "after", shortHash(program.AfterSHA256)))
				if program.Coarse {
					reportMuted(tr("drawingCoarse"))
				}
				drawXMLBlocks(program.Blocks, 380, tr("drawingInstructions"))
				if program.Truncated {
					ui.Text(tr("drawingTruncated")).Style(s.TextColor(s.Palette.Warning))
				}
			})
		}
		if len(structure.Bindings) > 0 {
			reportSurfaceCard().Children(func() {
				disclosure(tr("resourceBindings", "count", len(structure.Bindings)), false, func() {
					for _, binding := range structure.Bindings {
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(10)).Children(func() {
							ui.Text(binding.Slot).Style(s.Width(80), s.Font("monospace"))
							ui.Text(binding.Before + " → " + binding.After).Selectable()
						})
					}
				})
			})
		}
		result := v.comparison().PDFStructure
		if result != nil && len(structure.ResourceChanges) > 0 {
			reportSurfaceCard().Children(func() {
				reportSectionTitle(tr("resourceChanges"), tr("itemCount", "count", len(structure.ResourceChanges)))
				for _, id := range structure.ResourceChanges {
					if id < 1 || id > len(result.ResourceChanges) {
						continue
					}
					change := result.ResourceChanges[id-1]
					ui.Column().Key(id).Style(s.Gap(6), s.Padding(10), s.Background(reportSurfaceAlt(t.Dark)), s.Radius(8)).Children(func() {
						selectable(tr("resourceReference", "before", change.BeforeRef, "after", change.AfterRef))
						drawValueChanges([]compare.ValueChange{change.ValueChange})
					})
				}
			})
		}
		if result != nil && (len(structure.BeforeSources) > 0 || len(structure.AfterSources) > 0) {
			reportSurfaceCard().Children(func() {
				disclosure(tr("sourceStreams"), false, func() {
					for side, uses := range [][]compare.PDFSourceUse{structure.BeforeSources, structure.AfterSources} {
						ui.Column().Key(side).Style(s.Gap(8)).Children(func() {
							for _, use := range uses {
								if use.ID < 1 || use.ID > len(result.Sources) {
									continue
								}
								source := result.Sources[use.ID-1]
								ui.Column().Style(s.Gap(4), s.Padding(10), s.Background(reportSurfaceAlt(t.Dark)), s.Radius(8)).Children(func() {
									selectable(fmt.Sprintf("%s · %s · %s", source.Side, use.Path, source.Reference))
									selectable(tr("streamInfo", "filters", strings.Join(source.Filters, ", "), "stored", source.StoredBytes, "decoded", source.PayloadBytes))
									selectable("SHA-256：" + source.StoredSHA256)
									if source.Preview != "" {
										ui.Text(source.Preview).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted)).Selectable()
									}
									if source.Truncated {
										ui.Text(tr("streamTruncated")).Style(s.TextColor(s.Palette.Warning))
									}
								})
							}
						})
					}
				})
			})
		}
		if structure.Truncated {
			ui.Text(tr("structureTruncated")).Style(s.TextColor(s.Palette.Warning))
		}
	})
}

// fontStatusLabel 返回字体差异状态徽章用的状态值和文字。
func fontStatusLabel(status string) (string, string) {
	switch status {
	case "added":
		return status, tr("added")
	case "removed":
		return status, tr("removed")
	case "modified":
		return status, tr("modified")
	default:
		return "unchanged", tr("unchanged")
	}
}

func (v *nativeReport) drawFontChange(index int, font compare.PDFFontDiff) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	side := font.Side()
	if side == nil {
		return
	}
	status, label := fontStatusLabel(font.Status)
	title := side.Name
	if side.SubsetTag != "" {
		title += " · " + side.SubsetTag
	}
	ui.Column().Key(fmt.Sprintf("font:%d", index)).Style(s.Gap(4), s.Padding(10), s.Background(reportSurfaceAlt(t.Dark)), s.Radius(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10)).Children(func() {
			statusBadge(status, label)
			ui.Text(title).Style(s.FontWeight(s.Bold))
			ui.Row().Style(s.Grow(1))
			if side.Embedded {
				ui.Text(tr("fontFileInfo", "kind", side.FileKind, "bytes", side.FileBytes, "hash", shortHash(side.FileSHA256))).
					Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			} else {
				ui.Text(tr("fontNotEmbedded")).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			}
		})
		if len(side.Refs) > 0 || len(side.Pages) > 0 {
			refs := strings.Join(side.Refs, ", ")
			pages := make([]string, 0, len(side.Pages))
			for _, page := range side.Pages {
				pages = append(pages, strconv.Itoa(page))
			}
			selectable(tr("fontReferences", "refs", refs, "pages", strings.Join(pages, ", ")))
		}
		if len(font.Changes) > 0 {
			drawValueChanges(font.Changes)
		}
	})
}

// drawFontList 在概览中展示整份文档的字体清单；字体不随页变化，避免每页重复。
func (v *nativeReport) drawFontList(result *compare.PDFStructureResult) {
	if result == nil || len(result.Fonts) == 0 || result.DetailsHidden {
		return
	}
	reportSurfaceCard().Children(func() {
		disclosure(tr("pdfFontList")+" · "+tr("fontSummary", "total", len(result.Fonts), "changed", result.FontChanges), false, func() {
			for i, font := range result.Fonts {
				v.drawFontChange(i, font)
			}
			if result.FontsTruncated {
				ui.Text(tr("fontTruncated")).Style(s.TextColor(s.Palette.Warning))
			}
		})
	})
}

func yesNo(value bool) string {
	if value {
		return tr("yes")
	}
	return tr("no")
}

type reportFile struct {
	before, after *compare.File
	change        *compare.FileChange
	status        string
}

func (v *nativeReport) files() []reportFile {
	before := v.report.Inputs[v.report.Baseline-1].Files
	after := v.report.Inputs[v.comparison().Target-1].Files
	changes := v.comparison().Files
	oldChanges, newChanges := map[string]*compare.FileChange{}, map[string]*compare.FileChange{}
	byPath := make(map[string]*compare.File, len(after))
	for i := range after {
		byPath[after[i].Path] = &after[i]
	}
	for i := range changes {
		change := &changes[i]
		if change.Before != nil {
			oldChanges[change.Before.Path] = change
		}
		if change.After != nil {
			newChanges[change.After.Path] = change
		}
	}
	rows := make([]reportFile, 0, len(before)+len(after))
	for i := range before {
		file := &before[i]
		if change := oldChanges[file.Path]; change != nil {
			rows = append(rows, reportFile{before: change.Before, after: change.After, change: change, status: change.Status})
		} else {
			rows = append(rows, reportFile{before: file, after: byPath[file.Path], status: "unchanged"})
		}
	}
	for i := range after {
		if change := newChanges[after[i].Path]; change != nil && change.Before == nil {
			rows = append(rows, reportFile{after: change.After, change: change, status: change.Status})
		}
	}
	return rows
}

func (v *nativeReport) filteredFiles() []int {
	if v.fileRows == nil {
		v.fileRows = v.files()
	}
	status := v.fileStatus.Peek()
	query := strings.ToLower(v.fileQuery.Peek())
	changedOnly := v.fileChanged.Peek()
	indices := make([]int, 0, len(v.fileRows))
	for i, row := range v.fileRows {
		if changedOnly && row.status == "unchanged" {
			continue
		}
		if status != "" && row.status != status {
			continue
		}
		path := strings.ToLower(filePath(row.before) + " " + filePath(row.after))
		if query != "" && !strings.Contains(path, query) {
			continue
		}
		indices = append(indices, i)
	}
	return indices
}

// filteredFilesTracked 在绑定中读取筛选信号并返回筛选后的文件序号。
func (v *nativeReport) filteredFilesTracked() []int {
	v.fileQuery.Get()
	v.fileChanged.Get()
	v.fileStatus.Get()
	return v.filteredFiles()
}

func (v *nativeReport) drawFiles() {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	v.drawReportScroll(func() {
		reportSurfaceCard().Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10)).Children(func() {
				ui.Text(tr("internalFilesResources")).Style(s.FontSize(22), s.FontWeight(s.Bold))
				statusBadge("unchanged", tr("itemCount", "count", len(v.fileRows)))
				ui.Row().Style(s.Grow(1))
				ui.Text(tr("internalFilesDescription")).Style(s.TextColor(s.Palette.TextMuted))
			})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10)).Children(func() {
				ui.SearchField(v.fileQuery).Placeholder(tr("searchFiles")).Label(tr("searchFiles")).Key("file-search").Style(s.Grow(1), s.MinWidth(220))
				ui.Checkbox(v.fileChanged, tr("differentOnly"))
				keys := []string{"", "modified", "added", "removed", "moved", "unchanged"}
				options := []string{tr("allStatuses"), tr("modified"), tr("added"), tr("removed"), tr("moved"), tr("unchanged")}
				ui.DynamicOn(v.fileStatus.Get, func(current string) {
					status := ui.NewSignal(current)
					ui.Select(status, options).Key("file-status").
						Style(s.Width(150)).Label(tr("status")).OnChange(func() {
						for i, option := range options {
							if status.Peek() == option {
								v.fileStatus.Set(keys[i])
								break
							}
						}
					})
				})
			})
		})

		reportSurfaceCard().Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(tr("fileList")).Style(s.FontSize(18), s.FontWeight(s.Bold))
				ui.Text(func() string {
					return tr("filteredItemCount", "count", len(v.filteredFilesTracked()), "total", len(v.fileRows))
				}).Style(s.TextColor(s.Palette.TextMuted))
				ui.Row().Style(s.Grow(1))
				ui.Text(tr("fileDetailsHint")).Style(s.TextColor(s.Palette.TextMuted), s.FontSize(12))
			})
			ui.Show(func() bool { return len(v.filteredFilesTracked()) == 0 }, func() {
				reportMuted(tr("noMatchingFiles"))
			})
			list := ui.List(v.filteredFilesTracked, func(i int) int { return i }, func(i int, _ ui.ListRow) {
				file := v.fileRows[i]
				label := fileStatus(file.status) + " · " + filePath(file.before)
				if file.before == nil || file.after == nil || file.before.Path != file.after.Path {
					label += " → " + filePath(file.after)
				}
				button := ui.Button("").Label(label).Style(s.Width(s.Fill), s.Padding(5, 10), s.Dynamic(func() s.Attr {
					if v.file.Get() == i {
						return s.Background(s.Palette.SurfacePressed)
					}
					return s.Attr{}
				}))
				button.OnClick(func() {
					v.file.Set(i)
					v.fileReveal = true
				})
				button.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
						foreground, background := statusColors(t.Dark, file.status)
						ui.Text(fileStatus(file.status)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(foreground), s.Background(background), s.Padding(2, 8), s.Radius(6), s.MinWidth(48))
						ui.Text(filePath(file.before)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						ui.Text("→").Style(s.TextColor(s.Palette.TextMuted))
						ui.Text(filePath(file.after)).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
						ui.Text(fileKind(file)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Width(52))
					})
				})
			}).Style(s.Height(func() float32 { return float32(min(len(v.filteredFilesTracked()), 8) * 52) }))
			v.fileList = list
		})

		if v.comparison().DirectoriesAdded != nil || v.comparison().DirectoriesRemoved != nil {
			reportSurfaceCard().Children(func() {
				disclosure(tr("directoryChanges"), false, func() {
					if len(v.comparison().DirectoriesAdded) > 0 {
						selectable(tr("added") + ": " + strings.Join(v.comparison().DirectoriesAdded, ", "))
					}
					if len(v.comparison().DirectoriesRemoved) > 0 {
						selectable(tr("removed") + ": " + strings.Join(v.comparison().DirectoriesRemoved, ", "))
					}
				})
			})
		}

		ui.DynamicOn(v.file.Get, func(file int) {
			if file < 0 || !slices.Contains(v.filteredFiles(), file) {
				return
			}
			v.drawFileDetail(v.fileRows[file])
		})
	})
}

func fileKind(file reportFile) string {
	if file.after != nil {
		return file.after.Kind
	}
	if file.before != nil {
		return file.before.Kind
	}
	return ""
}

func (v *nativeReport) drawFileDetail(row reportFile) {
	c := ui.Current()
	t := ui.Untrack(c.Theme)
	card := reportSurfaceCard().Key("file-detail")
	if v.fileReveal {
		v.fileReveal = false
		card.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
	card.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(10)).Children(func() {
			foreground, background := statusColors(t.Dark, row.status)
			ui.Text(fileStatus(row.status)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(foreground), s.Background(background), s.Padding(2, 8), s.Radius(6))
			ui.Text(filePath(row.before)+" → "+filePath(row.after)).Style(s.FontSize(18), s.FontWeight(s.Bold))
			ui.Row().Style(s.Grow(1))
			ui.Button(tr("backToFileList")).OnClick(func() {
				v.file.Set(-1)
			})
		})
		ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1))), s.Gap(12)).Children(func() {
			for side, file := range []*compare.File{row.before, row.after} {
				title := tr("baseline")
				if side == 1 {
					title = tr("target")
				}
				ui.Column().Key(side).Style(s.Width(s.Fill), s.Gap(6), s.Padding(12), s.Background(reportSurfaceAlt(t.Dark)), s.Radius(8)).Children(func() {
					ui.Text(title).Style(s.FontWeight(s.Bold))
					if file == nil {
						ui.Text(tr("missing")).Style(s.TextColor(s.Palette.TextMuted))
						return
					}
					selectable(file.Path)
					ui.Textf("%d B · %s", file.Size, file.Kind).Style(s.TextColor(s.Palette.TextMuted))
					selectable("SHA-256：" + file.SHA256)
					if file.XMLNote != "" {
						ui.Text(diagnostic(file.XMLNote)).Style(s.TextColor(s.Palette.TextMuted))
					}
				})
			}
		})
		change := row.change
		if change != nil && (change.BeforePreview != "" || change.AfterPreview != "") {
			disclosure(tr("resourcePreview"), false, func() {
				var images [2]reportImage
				ui.Row().Style(s.Gap(12)).Children(func() {
					for i, uri := range []string{change.BeforePreview, change.AfterPreview} {
						if uri == "" {
							continue
						}
						images[i].load(uri)
						if images[i].bitmap != nil {
							ui.Image(images[i].bitmap).
								Fit(ui.Contain).Key(i).Style(s.Grow(1), s.MinWidth(0), s.Height(260), s.BorderWidth(1), s.BorderColor(s.Palette.
								Border), s.Radius(8))
						} else {
							selectable(images[i].err())
						}
					}
				})
			})
		}
		if change != nil {
			if view := change.XMLView; view != nil {
				ui.Text("XML：" + xmlKindLabel(view.Kind)).Style(s.FontWeight(s.Bold))
				if view.Note != "" {
					reportMuted(diagnostic(view.Note))
				}
				if view.Coarse {
					reportMuted(tr("xmlCoarse"))
				}
				drawXMLBlocks(view.Blocks, 420, " XML")
			}
			if len(change.XMLChanges) > 0 {
				ui.Text(tr("xmlFields")).Style(s.FontSize(16), s.FontWeight(s.Bold))
				drawValueChanges(change.XMLChanges)
			}
			if change.XMLTruncated {
				ui.Text(tr("xmlTruncated")).Style(s.TextColor(s.Palette.Warning))
			}
		}
	})
}

func xmlKindLabel(kind string) string {
	switch kind {
	case "format":
		return tr("formatOnly")
	case "structure":
		return tr("structureChanged")
	case "added":
		return tr("addedFile")
	case "removed":
		return tr("removedFile")
	case "unavailable":
		return tr("cannotParse")
	default:
		return kind
	}
}

func filePath(file *compare.File) string {
	if file == nil {
		return "—"
	}
	return file.Path
}

func fileStatus(status string) string {
	switch status {
	case "modified":
		return tr("modified")
	case "added":
		return tr("added")
	case "removed":
		return tr("removed")
	case "moved":
		return tr("moved")
	default:
		return tr("unchanged")
	}
}
