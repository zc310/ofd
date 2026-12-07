//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/zc310/ofd/pkg/compare"
)

func drawValueChanges(c *ui.Context, changes []compare.ValueChange) {
	t := c.Theme()
	value := func(text *string) string {
		if text == nil {
			return tr("missing")
		}
		return *text
	}
	for i, change := range changes {
		ui.Column(c).Key(fmt.Sprintf("value:%d", i)).FillWidth().Gap(8).Padding(10).
			Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
			ui.Text(c, change.Path).Font("monospace").FontSize(12).TextColor(t.TextMuted).
				Wrap().Selectable()
			ui.Grid(c).Columns(2).Gap(10).Children(func() {
				ui.Column(c).Gap(3).Padding(8).Background(t.Surface).Radius(6).Children(func() {
					ui.Text(c, tr("before")).FontSize(12).Bold().TextColor(t.TextMuted)
					ui.Text(c, value(change.Before)).Wrap().Selectable().TextColor(t.Danger)
				})
				ui.Column(c).Gap(3).Padding(8).Background(t.Surface).Radius(6).Children(func() {
					ui.Text(c, tr("after")).FontSize(12).Bold().TextColor(t.TextMuted)
					ui.Text(c, value(change.After)).Wrap().Selectable().TextColor(t.Success)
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
func drawXMLBlocks(c *ui.Context, blocks []compare.XMLViewBlock, height float32, kind string) {
	oldText, newText := structureTexts(blocks)
	if oldText == "" && newText == "" {
		return
	}
	type diffCache struct {
		before, after string
		view          *editor.DiffState
	}
	container := ui.Column(c.Key("structure-diff")).FillWidth()
	cache := ui.Local(container, "diff", func() diffCache { return diffCache{} })
	if cache.view == nil || cache.before != oldText || cache.after != newText {
		*cache = diffCache{before: oldText, after: newText, view: &editor.DiffState{
			Old: editor.NewBuffer(oldText), New: editor.NewBuffer(newText),
			Wrap: true, Editable: false,
		}}
	}
	container.Children(func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("beforeStructure", "kind", kind)).Grow(1).Bold().TextColor(c.Theme().TextMuted)
			ui.Text(c, tr("afterStructure", "kind", kind)).Grow(1).Bold().TextColor(c.Theme().TextMuted)
		})
		editor.DiffView(c, cache.view).FillWidth().Height(height).Border(1, c.Theme().Border).Radius(8)
	})
}

func (v *nativeReport) drawStructure(c *ui.Context, page *compare.PageChange) {
	t := c.Theme()
	v.drawReportScroll(c, func() {
		structure := page.PDFStructure
		if structure == nil {
			reportSurfaceCard(c).Children(func() {
				reportSectionTitle(c, tr("structureDetails"), "")
				switch {
				case v.report.PageSelection != nil:
					reportMuted(c, tr("documentSelectionNote"))
				case v.report.CrossFormat:
					reportMuted(c, tr("crossStructureNote"))
				case v.report.PDF == nil:
					reportMuted(c, tr("ofdStructureNote"))
				default:
					reportMuted(c, tr("noStructure"))
				}
			})
			return
		}
		reportSurfaceCard(c).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
				ui.Text(c, tr("pdfStructure")).FontSize(18).Bold()
				ui.Row(c).Grow(1)
				if structure.Equal {
					statusBadge(c, "unchanged", tr("structureEqual"))
				} else {
					statusBadge(c, "modified", tr("structureDifferent"))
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
			ui.Text(c, strings.Join(details, "　·　")).Wrap().TextColor(t.TextMuted)
			if page.Match.SearchLimited {
				ui.Text(c, tr("similarityLimited")).TextColor(t.Warning)
			}
			disclosure(c, tr("pageProcessing"), false, func() {
				for _, row := range [][2]string{
					{tr("textChange"), yesNo(page.TextChanged)},
					{tr("dimensionChange"), yesNo(page.SizeChanged)},
					{tr("pageMovement"), yesNo(page.Moved)},
				} {
					ui.Row(c).FillWidth().Wrap().Gap(12).Children(func() {
						ui.Text(c, row[0]).Width(150).TextColor(t.TextMuted)
						ui.Text(c, row[1]).Wrap()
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
						selectable(c, tr("pageHash", "side", role, "rotation", p.Rotation, "hash", shortHash(p.ContentSHA256)))
					}
				}
			})
		})
		if len(structure.Fields) > 0 {
			reportSurfaceCard(c).Children(func() {
				reportSectionTitle(c, tr("fieldChanges"), tr("itemCount", "count", len(structure.Fields)))
				drawValueChanges(c, structure.Fields)
			})
		}
		for i, program := range structure.Programs {
			reportSurfaceCard(c).Key(fmt.Sprintf("program:%d", i)).Children(func() {
				ui.Text(c, program.Path).Bold().Wrap().Selectable()
				reportMuted(c, tr("sideHashes", "before", shortHash(program.BeforeSHA256), "after", shortHash(program.AfterSHA256)))
				if program.Coarse {
					reportMuted(c, tr("drawingCoarse"))
				}
				drawXMLBlocks(c, program.Blocks, 380, tr("drawingInstructions"))
				if program.Truncated {
					ui.Text(c, tr("drawingTruncated")).TextColor(t.Warning)
				}
			})
		}
		if len(structure.Bindings) > 0 {
			reportSurfaceCard(c).Children(func() {
				disclosure(c, tr("resourceBindings", "count", len(structure.Bindings)), false, func() {
					for _, binding := range structure.Bindings {
						ui.Row(c).FillWidth().Wrap().Gap(10).Children(func() {
							ui.Text(c, binding.Slot).Width(80).Font("monospace")
							ui.Text(c, binding.Before+" → "+binding.After).Wrap().Selectable()
						})
					}
				})
			})
		}
		result := v.comparison().PDFStructure
		if result != nil && len(structure.ResourceChanges) > 0 {
			reportSurfaceCard(c).Children(func() {
				reportSectionTitle(c, tr("resourceChanges"), tr("itemCount", "count", len(structure.ResourceChanges)))
				for _, id := range structure.ResourceChanges {
					if id < 1 || id > len(result.ResourceChanges) {
						continue
					}
					change := result.ResourceChanges[id-1]
					ui.Column(c).Key(id).Gap(6).Padding(10).Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
						selectable(c, tr("resourceReference", "before", change.BeforeRef, "after", change.AfterRef))
						drawValueChanges(c, []compare.ValueChange{change.ValueChange})
					})
				}
			})
		}
		if result != nil && (len(structure.BeforeSources) > 0 || len(structure.AfterSources) > 0) {
			reportSurfaceCard(c).Children(func() {
				disclosure(c, tr("sourceStreams"), false, func() {
					for side, uses := range [][]compare.PDFSourceUse{structure.BeforeSources, structure.AfterSources} {
						ui.Column(c).Key(side).Gap(8).Children(func() {
							for _, use := range uses {
								if use.ID < 1 || use.ID > len(result.Sources) {
									continue
								}
								source := result.Sources[use.ID-1]
								ui.Column(c).Gap(4).Padding(10).Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
									selectable(c, fmt.Sprintf("%s · %s · %s", source.Side, use.Path, source.Reference))
									selectable(c, tr("streamInfo", "filters", strings.Join(source.Filters, ", "), "stored", source.StoredBytes, "decoded", source.PayloadBytes))
									selectable(c, "SHA-256："+source.StoredSHA256)
									if source.Preview != "" {
										ui.Text(c, source.Preview).Font("monospace").FontSize(12).Wrap().Selectable().TextColor(t.TextMuted)
									}
									if source.Truncated {
										ui.Text(c, tr("streamTruncated")).TextColor(t.Warning)
									}
								})
							}
						})
					}
				})
			})
		}
		if structure.Truncated {
			ui.Text(c, tr("structureTruncated")).TextColor(t.Warning)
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

func (v *nativeReport) drawFontChange(c *ui.Context, index int, font compare.PDFFontDiff) {
	t := c.Theme()
	side := font.Side()
	if side == nil {
		return
	}
	status, label := fontStatusLabel(font.Status)
	title := side.Name
	if side.SubsetTag != "" {
		title += " · " + side.SubsetTag
	}
	ui.Column(c).Key(fmt.Sprintf("font:%d", index)).Gap(4).Padding(10).
		Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
			statusBadge(c, status, label)
			ui.Text(c, title).Bold().Wrap()
			ui.Row(c).Grow(1)
			if side.Embedded {
				ui.Text(c, tr("fontFileInfo", "kind", side.FileKind, "bytes", side.FileBytes, "hash", shortHash(side.FileSHA256))).
					Font("monospace").FontSize(12).TextColor(t.TextMuted).Wrap()
			} else {
				ui.Text(c, tr("fontNotEmbedded")).Font("monospace").FontSize(12).TextColor(t.TextMuted)
			}
		})
		if len(side.Refs) > 0 || len(side.Pages) > 0 {
			refs := strings.Join(side.Refs, ", ")
			pages := make([]string, 0, len(side.Pages))
			for _, page := range side.Pages {
				pages = append(pages, strconv.Itoa(page))
			}
			selectable(c, tr("fontReferences", "refs", refs, "pages", strings.Join(pages, ", ")))
		}
		if len(font.Changes) > 0 {
			drawValueChanges(c, font.Changes)
		}
	})
}

// drawFontList 在概览中展示整份文档的字体清单；字体不随页变化，避免每页重复。
func (v *nativeReport) drawFontList(c *ui.Context, result *compare.PDFStructureResult) {
	if result == nil || len(result.Fonts) == 0 || result.DetailsHidden {
		return
	}
	reportSurfaceCard(c).Children(func() {
		disclosure(c, tr("pdfFontList")+" · "+tr("fontSummary", "total", len(result.Fonts), "changed", result.FontChanges), false, func() {
			for i, font := range result.Fonts {
				v.drawFontChange(c, i, font)
			}
			if result.FontsTruncated {
				ui.Text(c, tr("fontTruncated")).TextColor(c.Theme().Warning)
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
	status := v.fileStatus
	query := strings.ToLower(v.fileQuery)
	indices := make([]int, 0, len(v.fileRows))
	for i, row := range v.fileRows {
		if v.fileChanged && row.status == "unchanged" {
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

func (v *nativeReport) drawFiles(c *ui.Context) {
	t := c.Theme()
	indices := v.filteredFiles()
	v.drawReportScroll(c, func() {
		reportSurfaceCard(c).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
				ui.Text(c, tr("internalFilesResources")).FontSize(22).Bold()
				statusBadge(c, "unchanged", tr("itemCount", "count", len(v.fileRows)))
				ui.Row(c).Grow(1)
				ui.Text(c, tr("internalFilesDescription")).TextColor(t.TextMuted).Wrap()
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
				ui.SearchField(c.Key("file-search"), &v.fileQuery).Placeholder(tr("searchFiles")).Grow(1).MinWidth(220)
				ui.Checkbox(c, &v.fileChanged, tr("differentOnly"))
				keys := []string{"", "modified", "added", "removed", "moved", "unchanged"}
				options := []string{tr("allStatuses"), tr("modified"), tr("added"), tr("removed"), tr("moved"), tr("unchanged")}
				status := options[0]
				for i, key := range keys {
					if v.fileStatus == key {
						status = options[i]
					}
				}
				if ui.Select(c.Key("file-status"), &status, options).
					Width(150).Label(tr("status")).Changed() {
					for i, option := range options {
						if status == option {
							v.fileStatus = keys[i]
							break
						}
					}
				}
			})
		})

		reportSurfaceCard(c).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, tr("fileList")).FontSize(18).Bold()
				ui.Text(c, tr("filteredItemCount", "count", len(indices), "total", len(v.fileRows))).TextColor(t.TextMuted)
				ui.Row(c).Grow(1)
				ui.Text(c, tr("fileDetailsHint")).TextColor(t.TextMuted).FontSize(12)
			})
			if len(indices) == 0 {
				reportMuted(c, tr("noMatchingFiles"))
				return
			}
			listHeight := float32(min(len(indices), 8) * 52)
			ui.List(c, &v.fileList, len(indices), func(row int) {
				i := indices[row]
				file := v.fileRows[i]
				label := fileStatus(file.status) + " · " + filePath(file.before)
				if file.before == nil || file.after == nil || file.before.Path != file.after.Path {
					label += " → " + filePath(file.after)
				}
				button := ui.Button(c, "").Label(label).FillWidth().Padding(5, 10)
				if v.file == i {
					button.Background(t.SurfacePressed)
				}
				if button.Clicked() {
					v.file = i
					v.fileReveal = true
				}
				button.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
						foreground, background := statusColors(t.Dark, file.status)
						ui.Text(c, fileStatus(file.status)).FontSize(12).Bold().
							TextColor(foreground).Background(background).Padding(2, 8).Radius(6).MinWidth(48)
						ui.Text(c, filePath(file.before)).Grow(1).MinWidth(0).SingleLine()
						ui.Text(c, "→").TextColor(t.TextMuted)
						ui.Text(c, filePath(file.after)).Grow(1).MinWidth(0).SingleLine()
						ui.Text(c, fileKind(file)).FontSize(12).TextColor(t.TextMuted).Width(52)
					})
				})
			}).Height(listHeight)
		})

		if v.comparison().DirectoriesAdded != nil || v.comparison().DirectoriesRemoved != nil {
			reportSurfaceCard(c).Children(func() {
				disclosure(c, tr("directoryChanges"), false, func() {
					if len(v.comparison().DirectoriesAdded) > 0 {
						selectable(c, tr("added")+": "+strings.Join(v.comparison().DirectoriesAdded, ", "))
					}
					if len(v.comparison().DirectoriesRemoved) > 0 {
						selectable(c, tr("removed")+": "+strings.Join(v.comparison().DirectoriesRemoved, ", "))
					}
				})
			})
		}

		if v.file < 0 || !slices.Contains(indices, v.file) {
			return
		}
		v.drawFileDetail(c, v.fileRows[v.file])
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

func (v *nativeReport) drawFileDetail(c *ui.Context, row reportFile) {
	t := c.Theme()
	card := reportSurfaceCard(c).Key("file-detail")
	if v.fileReveal {
		v.fileReveal = false
		card.ScrollIntoView()
	}
	card.Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
			foreground, background := statusColors(t.Dark, row.status)
			ui.Text(c, fileStatus(row.status)).FontSize(12).Bold().
				TextColor(foreground).Background(background).Padding(2, 8).Radius(6)
			ui.Text(c, filePath(row.before)+" → "+filePath(row.after)).FontSize(18).Bold().Wrap()
			ui.Row(c).Grow(1)
			if ui.Button(c, tr("backToFileList")).Clicked() {
				v.file = -1
			}
		})
		ui.Grid(c).Columns(2).Gap(12).Children(func() {
			for side, file := range []*compare.File{row.before, row.after} {
				title := tr("baseline")
				if side == 1 {
					title = tr("target")
				}
				ui.Column(c).Key(side).FillWidth().Gap(6).Padding(12).
					Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
					ui.Text(c, title).Bold()
					if file == nil {
						ui.Text(c, tr("missing")).TextColor(t.TextMuted)
						return
					}
					selectable(c, file.Path)
					ui.Text(c, fmt.Sprintf("%d B · %s", file.Size, file.Kind)).TextColor(t.TextMuted)
					selectable(c, "SHA-256："+file.SHA256)
					if file.XMLNote != "" {
						ui.Text(c, diagnostic(file.XMLNote)).Wrap().TextColor(t.TextMuted)
					}
				})
			}
		})
		change := row.change
		if change != nil && (change.BeforePreview != "" || change.AfterPreview != "") {
			disclosure(c, tr("resourcePreview"), false, func() {
				row := ui.Row(c).Gap(12)
				images := ui.Local(row, "images", func() [2]reportImage { return [2]reportImage{} })
				row.Children(func() {
					for i, uri := range []string{change.BeforePreview, change.AfterPreview} {
						if uri == "" {
							continue
						}
						images[i].load(uri)
						if images[i].bitmap != nil {
							ui.Image(c.Key(i), images[i].bitmap).Grow(1).MinWidth(0).Height(260).
								Fit(ui.Contain).Border(1, t.Border).Radius(8)
						} else {
							selectable(c, images[i].err())
						}
					}
				})
			})
		}
		if change != nil {
			if view := change.XMLView; view != nil {
				ui.Text(c, "XML："+xmlKindLabel(view.Kind)).Bold()
				if view.Note != "" {
					reportMuted(c, diagnostic(view.Note))
				}
				if view.Coarse {
					reportMuted(c, tr("xmlCoarse"))
				}
				drawXMLBlocks(c, view.Blocks, 420, " XML")
			}
			if len(change.XMLChanges) > 0 {
				ui.Text(c, tr("xmlFields")).FontSize(16).Bold()
				drawValueChanges(c, change.XMLChanges)
			}
			if change.XMLTruncated {
				ui.Text(c, tr("xmlTruncated")).TextColor(t.Warning)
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
