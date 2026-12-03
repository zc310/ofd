//go:build (linux && !android) || darwin || windows

package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/zc310/ofd/pkg/compare"
)

func drawValueChanges(c *ui.Context, changes []compare.ValueChange) {
	t := c.Theme()
	value := func(text *string) string {
		if text == nil {
			return "（不存在）"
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
					ui.Text(c, "基准").FontSize(12).Bold().TextColor(t.TextMuted)
					ui.Text(c, value(change.Before)).Wrap().Selectable().TextColor(t.Danger)
				})
				ui.Column(c).Gap(3).Padding(8).Background(t.Surface).Radius(6).Children(func() {
					ui.Text(c, "当前").FontSize(12).Bold().TextColor(t.TextMuted)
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
			ui.Text(c, "基准"+kind).Grow(1).Bold().TextColor(c.Theme().TextMuted)
			ui.Text(c, "对比"+kind).Grow(1).Bold().TextColor(c.Theme().TextMuted)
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
				reportSectionTitle(c, "结构明细", "")
				switch {
				case v.report.CrossFormat:
					reportMuted(c, "跨格式只比较可见页面和提取文字。")
				case v.report.PDF == nil:
					reportMuted(c, "OFD 包内文件、资源与 XML 差异见「内部文件」。")
				default:
					reportMuted(c, "本页没有结构差异明细。")
				}
			})
			return
		}
		reportSurfaceCard(c).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
				ui.Text(c, "PDF 结构").FontSize(18).Bold()
				ui.Row(c).Grow(1)
				if structure.Equal {
					statusBadge(c, "unchanged", "结构相同")
				} else {
					statusBadge(c, "modified", "结构有变化")
				}
			})
			sizes := make([]string, 0, 2)
			for side, number := range []int{page.Before, page.After} {
				input := v.report.Inputs[v.report.Baseline-1]
				role := "基准"
				if side == 1 {
					input, role = v.report.Inputs[v.comparison().Target-1], "当前"
				}
				if number > 0 && number <= len(input.Pages) {
					p := input.Pages[number-1]
					sizes = append(sizes, fmt.Sprintf("%s %.2f × %.2f mm", role, p.Width, p.Height))
				}
			}
			details := make([]string, 0, 1+len(sizes))
			details = append(details, "配对依据："+matchLabel(*page))
			details = append(details, sizes...)
			ui.Text(c, strings.Join(details, "　·　")).Wrap().TextColor(t.TextMuted)
			if page.Match.SearchLimited {
				ui.Text(c, "页面相似度搜索达到工作量上限。").TextColor(t.Warning)
			}
			disclosure(c, "页面处理信息", false, func() {
				for _, row := range [][2]string{
					{"文字变化", yesNo(page.TextChanged)},
					{"尺寸变化", yesNo(page.SizeChanged)},
					{"页面移动", yesNo(page.Moved)},
				} {
					ui.Row(c).FillWidth().Wrap().Gap(12).Children(func() {
						ui.Text(c, row[0]).Width(100).TextColor(t.TextMuted)
						ui.Text(c, row[1]).Wrap()
					})
				}
				for side, number := range []int{page.Before, page.After} {
					input := v.report.Inputs[v.report.Baseline-1]
					role := "基准"
					if side == 1 {
						input, role = v.report.Inputs[v.comparison().Target-1], "当前"
					}
					if number > 0 && number <= len(input.Pages) {
						p := input.Pages[number-1]
						selectable(c, fmt.Sprintf("%s：旋转 %d° · 内容 SHA-256 %s",
							role, p.Rotation, shortHash(p.ContentSHA256)))
					}
				}
			})
		})
		if len(structure.Fields) > 0 {
			reportSurfaceCard(c).Children(func() {
				reportSectionTitle(c, "字段差异", fmt.Sprintf("%d 项", len(structure.Fields)))
				drawValueChanges(c, structure.Fields)
			})
		}
		for i, program := range structure.Programs {
			reportSurfaceCard(c).Key(fmt.Sprintf("program:%d", i)).Children(func() {
				ui.Text(c, program.Path).Bold().Wrap().Selectable()
				reportMuted(c, fmt.Sprintf("基准 SHA-256 %s · 当前 SHA-256 %s", shortHash(program.BeforeSHA256), shortHash(program.AfterSHA256)))
				if program.Coarse {
					reportMuted(c, "绘图指令变化较多，显示完整变化段落。")
				}
				drawXMLBlocks(c, program.Blocks, 380, "绘图指令")
				if program.Truncated {
					ui.Text(c, "绘图指令明细达到上限，其余明细省略。").TextColor(t.Warning)
				}
			})
		}
		if len(structure.Bindings) > 0 {
			reportSurfaceCard(c).Children(func() {
				disclosure(c, fmt.Sprintf("指令引用的资源（%d 项）", len(structure.Bindings)), false, func() {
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
				reportSectionTitle(c, "资源引用变化", fmt.Sprintf("%d 项", len(structure.ResourceChanges)))
				for _, id := range structure.ResourceChanges {
					if id < 1 || id > len(result.ResourceChanges) {
						continue
					}
					change := result.ResourceChanges[id-1]
					ui.Column(c).Key(id).Gap(6).Padding(10).Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
						selectable(c, "资源引用："+change.BeforeRef+" → "+change.AfterRef)
						drawValueChanges(c, []compare.ValueChange{change.ValueChange})
					})
				}
			})
		}
		if result != nil && (len(structure.BeforeSources) > 0 || len(structure.AfterSources) > 0) {
			reportSurfaceCard(c).Children(func() {
				disclosure(c, "原始绘图流", false, func() {
					for side, uses := range [][]compare.PDFSourceUse{structure.BeforeSources, structure.AfterSources} {
						ui.Column(c).Key(side).Gap(8).Children(func() {
							for _, use := range uses {
								if use.ID < 1 || use.ID > len(result.Sources) {
									continue
								}
								source := result.Sources[use.ID-1]
								ui.Column(c).Gap(4).Padding(10).Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
									selectable(c, fmt.Sprintf("%s · %s · %s", source.Side, use.Path, source.Reference))
									selectable(c, fmt.Sprintf("过滤器：%s · 存储 %d B · 解码 %d B", strings.Join(source.Filters, ", "), source.StoredBytes, source.PayloadBytes))
									selectable(c, "SHA-256："+source.StoredSHA256)
									if source.Preview != "" {
										ui.Text(c, source.Preview).Font("monospace").FontSize(12).Wrap().Selectable().TextColor(t.TextMuted)
									}
									if source.Truncated {
										ui.Text(c, "原始绘图流预览达到上限。").TextColor(t.Warning)
									}
								})
							}
						})
					}
				})
			})
		}
		if structure.Truncated {
			ui.Text(c, "结构差异明细达到上限，其余明细省略。").TextColor(t.Warning)
		}
	})
}

func yesNo(value bool) string {
	if value {
		return "有"
	}
	return "无"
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
	status := fileStatusKey(v.fileStatus)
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

func fileStatusKey(label string) string {
	switch label {
	case "修改":
		return "modified"
	case "新增":
		return "added"
	case "删除":
		return "removed"
	case "移动":
		return "moved"
	case "相同":
		return "unchanged"
	default:
		return ""
	}
}

func (v *nativeReport) drawFiles(c *ui.Context) {
	t := c.Theme()
	indices := v.filteredFiles()
	v.drawReportScroll(c, func() {
		reportSurfaceCard(c).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
				ui.Text(c, "内部文件与资源").FontSize(22).Bold()
				statusBadge(c, "unchanged", fmt.Sprintf("%d 项", len(v.fileRows)))
				ui.Row(c).Grow(1)
				ui.Text(c, "比较解压后的文件内容和结构化 XML。").TextColor(t.TextMuted).Wrap()
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
				ui.SearchField(c, &v.fileQuery).Placeholder("搜索内部文件路径").Grow(1).MinWidth(220)
				ui.Checkbox(c, &v.fileChanged, "只看不同")
				status := v.fileStatus
				if status == "" {
					status = "全部状态"
				}
				if ui.Select(c, &status, []string{"全部状态", "修改", "新增", "删除", "移动", "相同"}).
					Width(130).Label("状态").Changed() {
					v.fileStatus = status
				}
			})
		})

		reportSurfaceCard(c).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "文件清单").FontSize(18).Bold()
				ui.Text(c, fmt.Sprintf("%d / %d 项", len(indices), len(v.fileRows))).TextColor(t.TextMuted)
				ui.Row(c).Grow(1)
				ui.Text(c, "点击文件查看差异").TextColor(t.TextMuted).FontSize(12)
			})
			if len(indices) == 0 {
				reportMuted(c, "没有符合筛选条件的文件。")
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
							TextColor(foreground).Background(background).Padding(2, 8).Radius(6).Width(48)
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
				disclosure(c, "目录变化", false, func() {
					if len(v.comparison().DirectoriesAdded) > 0 {
						selectable(c, "新增："+strings.Join(v.comparison().DirectoriesAdded, "、"))
					}
					if len(v.comparison().DirectoriesRemoved) > 0 {
						selectable(c, "删除："+strings.Join(v.comparison().DirectoriesRemoved, "、"))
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
			if ui.Button(c, "返回文件清单").Clicked() {
				v.file = -1
			}
		})
		ui.Grid(c).Columns(2).Gap(12).Children(func() {
			for side, file := range []*compare.File{row.before, row.after} {
				title := "基准版"
				if side == 1 {
					title = "对比版"
				}
				ui.Column(c).Key(side).FillWidth().Gap(6).Padding(12).
					Background(reportSurfaceAlt(t.Dark)).Radius(8).Children(func() {
					ui.Text(c, title).Bold()
					if file == nil {
						ui.Text(c, "（不存在）").TextColor(t.TextMuted)
						return
					}
					selectable(c, file.Path)
					ui.Text(c, fmt.Sprintf("%d B · %s", file.Size, file.Kind)).TextColor(t.TextMuted)
					selectable(c, "SHA-256："+file.SHA256)
					if file.XMLNote != "" {
						ui.Text(c, file.XMLNote).Wrap().TextColor(t.TextMuted)
					}
				})
			}
		})
		change := row.change
		if change != nil && (change.BeforePreview != "" || change.AfterPreview != "") {
			disclosure(c, "资源图片预览", false, func() {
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
							selectable(c, images[i].err)
						}
					}
				})
			})
		}
		if change != nil {
			if view := change.XMLView; view != nil {
				ui.Text(c, "XML："+xmlKindLabel(view.Kind)).Bold()
				if view.Note != "" {
					reportMuted(c, view.Note)
				}
				if view.Coarse {
					reportMuted(c, "XML 行修改较多，显示完整变化段落。")
				}
				drawXMLBlocks(c, view.Blocks, 420, " XML")
			}
			if len(change.XMLChanges) > 0 {
				ui.Text(c, "XML 字段差异").FontSize(16).Bold()
				drawValueChanges(c, change.XMLChanges)
			}
			if change.XMLTruncated {
				ui.Text(c, "XML 差异明细达到上限，其余明细省略。").TextColor(t.Warning)
			}
		}
	})
}

func xmlKindLabel(kind string) string {
	switch kind {
	case "format":
		return "仅格式变化"
	case "structure":
		return "结构变化"
	case "added":
		return "新增文件"
	case "removed":
		return "删除文件"
	case "unavailable":
		return "无法解析"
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
		return "修改"
	case "added":
		return "新增"
	case "removed":
		return "删除"
	case "moved":
		return "移动"
	default:
		return "相同"
	}
}
