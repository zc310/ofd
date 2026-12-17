package compare

import (
	_ "embed"
	"encoding/base64"
	stdjson "encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/goccy/go-json/jsontext"
	"github.com/goccy/go-json/v2"
	comparelocalization "github.com/zc310/ofd/internal/localization/compare"
)

//go:embed templates/report.html
var reportHTML string

//go:embed templates/report.css
var reportCSS string

//go:embed templates/report.js
var reportJS string

//go:embed templates/pdf-ignore.js
var pdfIgnoreJS string

// HTMLReportOptions 设置 HTML 报告的导出来源。
type HTMLReportOptions struct {
	// GeneratorName 是导出程序名称；为空时不显示来源。
	GeneratorName string
	// GeneratorVersion 是可选的显示版本，包含所需的版本前缀。
	GeneratorVersion string
	// GeneratorURL 是可选的项目链接。
	GeneratorURL string
}

// WriteReport 以 text、markdown、json 或 html 格式输出报告。
// HTML 默认内嵌预览图；使用 ImageWriter 生成的报告保留外部图片相对引用。
// 需要在 HTML 页脚标明导出程序时，使用 WriteHTMLReport。
func WriteReport(w io.Writer, report *Report, format string) error {
	return writeReport(w, report, format, HTMLReportOptions{})
}

// WriteHTMLReport 输出 HTML 报告，并按需在页脚显示导出程序。
// 导出选项不修改 report，也不写入其他格式。
func WriteHTMLReport(w io.Writer, report *Report, options HTMLReportOptions) error {
	return writeReport(w, report, "html", options)
}

func writeReport(w io.Writer, report *Report, format string, htmlOptions HTMLReportOptions) error {
	if report == nil {
		return errors.New("对比报告为空")
	}
	if report.Baseline < 1 || report.Baseline > len(report.Inputs) {
		return errors.New("报告的基准文件序号无效")
	}
	for _, c := range report.Comparisons {
		if c.Target < 1 || c.Target > len(report.Inputs) {
			return errors.New("报告的目标文件序号无效")
		}
		for _, f := range c.Files {
			if f.Before == nil && f.After == nil {
				return errors.New("文件差异没有前后文件信息")
			}
		}
		for _, p := range c.Pages {
			if p.PDFStructure == nil {
				continue
			}
			if c.PDFStructure == nil {
				return fmt.Errorf("%w: 缺少结构汇总", errPDFInput)
			}
			for _, id := range p.PDFStructure.ResourceChanges {
				if id < 1 || id > len(c.PDFStructure.ResourceChanges) {
					return fmt.Errorf("%w: 资源差异编号越界", errPDFInput)
				}
			}
		}
	}
	if report.Text != nil {
		if err := validatePlainTextReport(report); err != nil {
			return err
		}
	}
	limit := report.Options.MaxReportBytes
	if limit == 0 {
		limit = 256 << 20
	}
	if limit < 0 {
		return errors.New("报告字节限制必须为正数")
	}
	w = budgetWriter{w, &byteBudget{remaining: limit, label: "报告输出"}}
	format = strings.ToLower(strings.TrimSpace(format))
	view := reportView{report: report, htmlOptions: htmlOptions}
	switch format {
	case "json":
		enc := jsontext.NewEncoder(w, jsontext.WithIndent("  "))
		return json.MarshalEncode(enc, report)
	case "html":
		localizer, err := comparelocalization.New(report.Options.Language)
		if err != nil {
			return err
		}
		view.localizer = localizer
		return view.writeHTML(w)
	case "text", "markdown":
		view.markdown = format == "markdown"
		localizer, err := comparelocalization.New(report.Options.Language)
		if err != nil {
			return err
		}
		view.localizer = localizer
		return view.writeText(w)
	default:
		return fmt.Errorf("不支持的报告格式 %q", format)
	}
}

type reportView struct {
	report      *Report
	markdown    bool
	localizer   *comparelocalization.Localizer
	htmlOptions HTMLReportOptions
}

func (v reportView) htmlGenerator() *htmlReportGenerator {
	name := strings.TrimSpace(v.htmlOptions.GeneratorName)
	if name == "" {
		return nil
	}
	if version := strings.TrimSpace(v.htmlOptions.GeneratorVersion); version != "" {
		name += " " + version
	}
	return &htmlReportGenerator{Name: name, URL: v.htmlOptions.GeneratorURL}
}

type htmlReportGenerator struct {
	Name string
	URL  string
}

func (v reportView) writeText(w io.Writer) error {
	if v.report.Text != nil {
		return v.writePlainText(w)
	}
	r := v.report
	output := &reportTextWriter{w: w}
	b := reportTextWriter{w: output}
	title := reportTitle(r)
	if v.markdown {
		fmt.Fprintf(output, "# %s\n\n<pre>", title)
		b.w = escapedReportWriter{output}
	} else {
		fmt.Fprintf(&b, "%s\n", title)
	}
	matching := r.Options.PageMatch
	if r.PageSelection != nil && r.PageSelection.Mode == "pairs" {
		matching = v.localizer.Message("documentPairs", nil)
	}
	fmt.Fprintf(&b, "基准：%d · %s\n视觉对比：%v；页面匹配：%s\n", r.Baseline, r.Inputs[r.Baseline-1].Name, r.Options.Visual, matching)
	if r.Options.Visual {
		fmt.Fprintln(&b, v.localizer.Message("regionDisplaySettings", map[string]string{
			"pixels": strconv.Itoa(r.Options.MinRegionPixels), "density": fmt.Sprintf("%g%%", r.Options.MinRegionDensity*100),
		}))
	}
	if r.PDF != nil {
		fmt.Fprintf(&b, "PDF 后端：%s\n", r.PDF.Backend)
	}
	switch {
	case r.PageSelection != nil:
		fmt.Fprintln(&b, v.localizer.Message("documentSelectionNote", nil))
		if r.PageSelection.Mode == "pairs" {
			fmt.Fprintf(&b, "指定页对：%s\n", r.PageSelection.Pairs)
		} else {
			fmt.Fprintf(&b, "基准页范围：%s；对比页范围：%s\n", pageScope(r.PageSelection.Pages[0]), pageScope(r.PageSelection.Pages[1]))
		}
		fmt.Fprintf(&b, "渲染：%g DPI\n", r.Options.DPI)
	case r.Image != nil:
		fmt.Fprintln(&b, "按原始像素、左上角对齐、白底合成后比较尺寸与画面；不缩放、不提取文字或比较结构。")
		if r.Image.DocumentInput != 0 {
			fmt.Fprintf(&b, "文档输入：%d；原始页码：%d；渲染 DPI：%g（仅用于文档，图片不缩放）\n",
				r.Image.DocumentInput, r.Image.DocumentPage, r.Options.DPI)
		}
	case r.CrossFormat:
		fmt.Fprintf(&b, "跨格式按页序比较文字、可见尺寸和 %g DPI 画面。\n", r.Options.DPI)
	case r.PDF == nil:
		fmt.Fprintf(&b, "页面范围：%s（分别应用于各输入；包内文件仍按整包比较）\n", pageScope(r.Options.Pages))
	default:
		fmt.Fprintf(&b, "页面范围：%s（分别应用于各输入）\n模式：%s；文字规则：%s；平台：%s\n", pageScope(r.Options.Pages), r.PDF.Profile, r.PDF.TextNormalization, r.PDF.Platform)
		fmt.Fprintf(&b, "渲染：%g DPI；通道容差：%d\n", r.Options.DPI, r.Options.PixelTolerance)
		if r.Environment == nil {
			for _, tool := range slices.Sorted(maps.Keys(r.PDF.Tools)) {
				fmt.Fprintf(&b, "工具 %s：%s\n", tool, r.PDF.Tools[tool])
			}
			fmt.Fprintf(&b, "字体列表 SHA-256：%s；%s\n", r.PDF.FontCatalogSHA256, r.PDF.FontNote)
		}
		for _, region := range r.PDF.IgnoreRegions {
			fmt.Fprintf(&b, "忽略区域：页 %d，位置 (%g,%g)，宽高 %g×%g mm\n", region.Page, region.X, region.Y, region.Width, region.Height)
		}
		for _, warning := range r.PDF.Warnings {
			fmt.Fprintf(&b, "工具诊断：%s\n", warning)
		}
	}
	if env := r.Environment; env != nil {
		fmt.Fprintf(&b, "\n渲染环境\n平台：%s", env.Platform)
		if env.OSVersion != "" {
			fmt.Fprintf(&b, "（%s）", env.OSVersion)
		}
		fmt.Fprintf(&b, "；Go：%s\n", env.GoVersion)
		if env.BuildRevision != "" {
			fmt.Fprintf(&b, "程序构建提交：%s\n", env.BuildRevision)
		}
		if env.BuildModified != nil {
			fmt.Fprintf(&b, "程序构建含未提交修改：%v\n", *env.BuildModified)
		}
		if len(env.Renderers) > 0 {
			fmt.Fprintln(&b, "渲染器：")
			for _, format := range slices.Sorted(maps.Keys(env.Renderers)) {
				fmt.Fprintf(&b, "  %s：%s\n", format, env.Renderers[format])
			}
		}
		if !r.Options.Visual {
			fmt.Fprintln(&b, "未启用画面渲染。")
		}
		if len(env.Tools) > 0 {
			fmt.Fprintln(&b, "工具：")
			for _, tool := range slices.Sorted(maps.Keys(env.Tools)) {
				fmt.Fprintf(&b, "  %s：%s\n", tool, env.Tools[tool])
			}
		}
		if r.Image == nil || r.Image.DocumentInput != 0 {
			fmt.Fprintf(&b, "字体来源：%s；状态：%s；可用字体：%d\n", env.Fonts.Source, env.Fonts.Status, len(env.Fonts.Catalog))
			fmt.Fprintf(&b, "字体列表 SHA-256：%s\n%s\n", env.Fonts.CatalogSHA256, env.Fonts.Note)
			for _, face := range env.Fonts.Catalog {
				fmt.Fprintf(&b, "  %s\t%s\n", face.Family, face.Style)
			}
		}
	}
	if r.Options.PageMap != "" {
		fmt.Fprintf(&b, "手工页映射：%s\n", r.Options.PageMap)
	}
	for i, input := range r.Inputs {
		if output.err != nil {
			return output.err
		}
		if r.Image != nil {
			fmt.Fprintf(&b, "输入 %d：%s；%d B；%s\n", i+1, input.Name, input.Size, input.Format)
			for _, page := range input.Pages {
				if page.Selected {
					fmt.Fprintf(&b, "  原始页码 %d：%d × %d px\n", page.Number, page.PixelWidth, page.PixelHeight)
				}
			}
		} else {
			fmt.Fprintf(&b, "输入 %d：%s；%d B；%d 个文档体；%d 页\n", i+1, input.Name, input.Size, input.Documents, len(input.Pages))
			fmt.Fprintf(&b, "  参与比较：%d 页\n", selectedPageCount(input))
		}
		if input.SHA256 != "" {
			fmt.Fprintf(&b, "  SHA-256：%s\n", input.SHA256)
		}
		for _, meta := range input.Metadata {
			fmt.Fprintf(&b, "  文档体 %d：标题=%q 作者=%q 主题=%q 生成软件=%q\n", meta.Number, meta.Title, meta.Author, meta.Subject, meta.Creator)
		}
	}
	for _, c := range r.Comparisons {
		if output.err != nil {
			return output.err
		}
		fmt.Fprintf(&b, "\n对比：%s\n整体相同：%v\n", r.Inputs[c.Target-1].Name, c.Equal)
		for _, warning := range c.CoverageWarnings {
			fmt.Fprintf(&b, "比较范围提示：%s\n", warning)
		}
		localizer := v.localizer
		if v := c.PDFStructure; v != nil {
			fmt.Fprintf(&b, "PDF 结构相同：%v，结构变化 %d 页，文件字节相同：%v，全部检查相同：%v\n", v.Equal, v.ChangedPages, v.FileBytesEqual, c.Equal && v.Equal)
			if f := v.CreationDateOnly; f != nil {
				fmt.Fprintf(&b, "仅创建时间变化 %s　%s → %s\n", f.Path, quoted(f.Before), quoted(f.After))
			}
			if v.DetailsHidden {
				fmt.Fprintln(&b, "结构按整页比较，可能包含框内差异。已隐藏结构明细。")
			}
			if len(v.Fonts) > 0 && !v.DetailsHidden {
				fmt.Fprintf(&b, "%s：%s\n", localizer.Message("pdfFontList", nil),
					localizer.Message("fontSummary", map[string]string{"total": strconv.Itoa(len(v.Fonts)), "changed": strconv.Itoa(v.FontChanges)}))
				for _, font := range v.Fonts {
					side := font.Side()
					if side == nil {
						continue
					}
					name := side.Name
					if side.SubsetTag != "" {
						name += " · " + side.SubsetTag
					}
					fmt.Fprintf(&b, "  [%s] %s", localizer.Message(fontStatusKey(font.Status), nil), name)
					if side.Embedded {
						fmt.Fprintf(&b, " %s", localizer.Message("fontFileInfo", map[string]string{
							"kind":  side.FileKind,
							"bytes": strconv.Itoa(side.FileBytes),
							"hash":  side.FileSHA256,
						}))
					} else {
						fmt.Fprintf(&b, " %s", localizer.Message("fontNotEmbedded", nil))
					}
					fmt.Fprintln(&b)
					for _, change := range font.Changes {
						fmt.Fprintf(&b, "    %s: %s → %s\n", change.Path, quoted(change.Before), quoted(change.After))
					}
				}
				if v.FontsTruncated {
					fmt.Fprintln(&b, localizer.Message("fontTruncated", nil))
				}
			}
		}
		if r.HasPackageComparison() {
			fmt.Fprintf(&b, "文件：新增 %d，删除 %d，修改 %d，移动 %d\n", c.Summary.FilesAdded, c.Summary.FilesRemoved, c.Summary.FilesModified, c.Summary.FilesMoved)
		}
		fmt.Fprintf(&b, "页面：新增 %d，删除 %d，修改 %d，页码变化 %d，画面变化 %d\n", c.Summary.PagesAdded, c.Summary.PagesRemoved, c.Summary.PagesModified, c.Summary.PagesMoved, c.Summary.VisualPagesChanged)
		fmt.Fprintf(&b, "所选页面相同：%v\n", c.PagesEqual)
		for _, d := range c.DirectoriesAdded {
			fmt.Fprintf(&b, "  + 目录 %s/\n", d)
		}
		for _, d := range c.DirectoriesRemoved {
			fmt.Fprintf(&b, "  - 目录 %s/\n", d)
		}
		for _, f := range c.Files {
			if output.err != nil {
				return output.err
			}
			before, after := "", ""
			if f.Before != nil {
				before = f.Before.Path
			}
			if f.After != nil {
				after = f.After.Path
			}
			fmt.Fprintf(&b, "  [%s] %s → %s\n", f.Status, before, after)
			if f.XMLView == nil && f.Before != nil && f.After != nil && f.Before.XMLSHA256 != "" && f.Before.XMLSHA256 == f.After.XMLSHA256 {
				b.WriteString("    XML 结构相同，原始文件字节不同\n")
			}
			if f.XMLView != nil {
				fmt.Fprintf(&b, "    XML 比较：%s\n", xmlViewKind(f.XMLView.Kind))
				if f.XMLView.Note != "" {
					fmt.Fprintf(&b, "    %s\n", f.XMLView.Note)
				}
				if f.XMLView.Coarse {
					b.WriteString("    XML 行修改较多，已回退为完整变化段落对照\n")
				}
			}
			for _, side := range []*File{f.Before, f.After} {
				if side != nil && side.XMLNote != "" {
					fmt.Fprintf(&b, "    %s: %s\n", side.Path, side.XMLNote)
				}
			}
			for _, v := range f.XMLChanges {
				fmt.Fprintf(&b, "    %s: %s → %s\n", v.Path, quoted(v.Before), quoted(v.After))
			}
			if f.XMLTruncated {
				b.WriteString("    XML 差异明细达到条数上限，其余明细省略\n")
			}
		}
		for _, p := range c.Pages {
			if output.err != nil {
				return output.err
			}
			if p.Match.Method != "" {
				fmt.Fprintf(&b, "  %s %d → %d：%s\n", v.localizer.Message("compare.page_match.heading", nil), p.Before, p.After, v.pageMatchDescription(p.Match))
				if p.Match.Method == "sequence" {
					b.WriteString("    按顺序兜底配对，请核对页面对应关系；必要时使用手工页映射。\n")
				}
			}
			if v := p.PDFStructure; v != nil {
				fmt.Fprintf(&b, "  页 %d → %d PDF 结构相同：%v\n", p.Before, p.After, v.Equal)
				for _, f := range v.Fields {
					fmt.Fprintf(&b, "    %s: %s → %s\n", f.Path, quoted(f.Before), quoted(f.After))
				}
				for _, id := range v.ResourceChanges {
					f := c.PDFStructure.ResourceChanges[id-1]
					fmt.Fprintf(&b, "    %s (%s → %s): %s → %s\n", f.Path, f.BeforeRef, f.AfterRef, quoted(f.Before), quoted(f.After))
				}
				for _, prog := range v.Programs {
					fmt.Fprintf(&b, "    %s\n", prog.Path)
					for _, block := range prog.Blocks {
						if !block.Equal {
							for _, line := range block.Lines {
								if line.BeforeNumber > 0 {
									fmt.Fprintf(&b, "      - %s\n", line.Before)
								}
								if line.AfterNumber > 0 {
									fmt.Fprintf(&b, "      + %s\n", line.After)
								}
							}
						}
					}
					if prog.Truncated {
						fmt.Fprintln(&b, "    指令预览已截断")
					}
				}
				if v.Truncated {
					fmt.Fprintln(&b, "    字段明细已截断")
				}
			}
			if p.Status == "unchanged" && !p.Moved {
				continue
			}
			if r.Image != nil {
				fmt.Fprintf(&b, "  图片 [%s] 尺寸变化=%v\n", p.Status, p.SizeChanged)
			} else {
				fmt.Fprintf(&b, "  页面 %d → %d [%s] 页码变化=%v 文字变化=%v 尺寸变化=%v\n", p.Before, p.After, p.Status, p.Moved, p.TextChanged, p.SizeChanged)
			}
			if p.TextChanged || p.Before == 0 || p.After == 0 {
				before, after := pageText(r.Inputs[r.Baseline-1], p.Before), pageText(r.Inputs[c.Target-1], p.After)
				fmt.Fprintf(&b, "    原文: %q\n    新文: %q\n", before, after)
				for _, span := range p.TextDiff {
					switch span.Kind {
					case "delete":
						fmt.Fprintf(&b, "    - %q\n", span.Text)
					case "insert":
						fmt.Fprintf(&b, "    + %q\n", span.Text)
					}
				}
				if p.TextDiffCoarse {
					b.WriteString("    文字修改较多，已回退为完整变化段落对照\n")
				}
			}
			if p.Visual != nil {
				fmt.Fprintf(&b, "    变化像素 %d/%d (%.4f%%)，范围 %v\n", p.Visual.ChangedPixels, p.Visual.TotalPixels, p.Visual.Ratio*100, p.Visual.Bounds)
				for i, region := range p.Visual.Regions {
					fmt.Fprintf(&b, "    区域 %d: %v，变化像素 %d\n", i+1, region.Bounds, region.ChangedPixels)
				}
				if p.Visual.IgnoredRegionPixels > 0 {
					fmt.Fprintf(&b, "    未形成差异区域的像素：%d（区域过小或密度不足，原始变化统计保留）\n", p.Visual.IgnoredRegionPixels)
				}
				if p.Visual.RegionsTruncated {
					fmt.Fprintf(&b, "    共 %d 个区域，仅展示变化像素最多的 %d 个\n", p.Visual.RegionCount, len(p.Visual.Regions))
				}
			}
			for _, region := range p.TextRegions {
				fmt.Fprintf(&b, "    文字位置 %s: %v mm\n", region.Side, region.Bounds)
			}
		}
	}
	if v.markdown {
		// 明细按原文展示，避免文件名、XML 或文字被解释为 Markdown 标记。
		output.WriteString("</pre>\n")
	}
	return output.err
}

// 文本报告直接流式写入预算检查器，不额外积累整份报告或转义副本。
type reportTextWriter struct {
	w   io.Writer
	err error
}

func (w *reportTextWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := w.w.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

func (w *reportTextWriter) WriteString(value string) (int, error) { return w.Write([]byte(value)) }

type escapedReportWriter struct{ w *reportTextWriter }

func (w escapedReportWriter) Write(p []byte) (int, error) {
	template.HTMLEscape(w.w, p)
	if w.w.err != nil {
		return 0, w.w.err
	}
	return len(p), nil
}

func quoted(s *string) string {
	if s == nil {
		return "∅"
	}
	return strconv.Quote(*s)
}
func pageText(input Input, n int) string {
	if n <= 0 || n > len(input.Pages) {
		return ""
	}
	return input.Pages[n-1].Text
}

func pageScope(spec string) string {
	if strings.TrimSpace(spec) == "" {
		return "全部"
	}
	return spec
}

func selectedPageCount(input Input) int {
	count := 0
	for _, p := range input.Pages {
		if p.Selected {
			count++
		}
	}
	return count
}

type fileListRow struct {
	FileChange

	DetailID string
}

// 完整清单按路径对齐，并复用已识别的移动关系，确保每侧文件只出现一次。
func fileListRows(base, target Input, comparison Comparison) []fileListRow {
	afterByPath := make(map[string]*File, len(target.Files))
	for i := range target.Files {
		f := &target.Files[i]
		afterByPath[f.Path] = f
	}
	moves := map[string]string{}
	details := map[string]string{}
	for i, change := range comparison.Files {
		details[changePath(change)] = fmt.Sprintf("file-%d-%d", comparison.Target, i)
		if change.Status == "moved" && change.Before != nil && change.After != nil {
			moves[change.Before.Path] = change.After.Path
		}
	}
	used := map[string]bool{}
	rows := make([]fileListRow, 0, len(base.Files)+len(target.Files))
	appendRow := func(change FileChange) {
		row := fileListRow{FileChange: change}
		if change.Status != "unchanged" {
			row.DetailID = details[changePath(change)]
		}
		rows = append(rows, row)
	}
	for i := range base.Files {
		before := &base.Files[i]
		after := afterByPath[before.Path]
		status := "unchanged"
		if after == nil {
			after = afterByPath[moves[before.Path]]
			if after == nil {
				status = "removed"
			} else {
				status = "moved"
			}
		} else if before.SHA256 != after.SHA256 {
			status = "modified"
		}
		if after != nil {
			used[after.Path] = true
		}
		appendRow(FileChange{Status: status, Before: before, After: after})
	}
	for i := range target.Files {
		after := &target.Files[i]
		if !used[after.Path] {
			appendRow(FileChange{Status: "added", After: after})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return changePath(rows[i].FileChange) < changePath(rows[j].FileChange) })
	return rows
}

func (v reportView) writeHTML(w io.Writer) error {
	if v.report.Text != nil {
		return v.writePlainTextHTML(w)
	}
	r := v.report
	message := func(id string, args ...any) string {
		return comparelocalization.Text(v.localizer.Language(), id, args...)
	}
	scriptMessages, err := stdjson.Marshal(comparelocalization.ScriptMessages(v.localizer.Language()))
	if err != nil {
		return err
	}
	t, err := template.New("compare").Funcs(template.FuncMap{
		"msg":              message,
		"generator":        v.htmlGenerator,
		"diagnostic":       func(text string) string { return comparelocalization.Diagnostic(v.localizer.Language(), text) },
		"coverageWarnings": v.coverageWarnings,
		"language":         func() string { return v.localizer.Language() },
		"title": func() string {
			id := "ofdReportTitle"
			switch {
			case r.Image != nil:
				id = "imageReportTitle"
				if r.Image.DocumentInput != 0 {
					id = "imageDocumentReportTitle"
				}
			case r.CrossFormat:
				id = "crossReportTitle"
			case r.PDF != nil:
				id = "pdfReportTitle"
			}
			return message(id)
		},
		"boolValue": func(value *bool) bool { return value != nil && *value },
		"page": func(input Input, number int) Page {
			if number < 1 || number > len(input.Pages) {
				return Page{}
			}
			return input.Pages[number-1]
		},
		"textRegions": func(change PageChange, side string) []TextRegion {
			var regions []TextRegion
			for _, region := range change.TextRegions {
				if region.Side == side {
					regions = append(regions, region)
				}
			}
			return regions
		},
		"subFloat": func(a, b float64) float64 { return a - b },
		"input": func(n int) Input {
			if n <= 0 || n > len(r.Inputs) {
				return Input{}
			}
			return r.Inputs[n-1]
		},
		"text": pageText,
		"scope": func(scope string) string {
			if strings.TrimSpace(scope) == "" {
				return message("allPages")
			}
			return scope
		},
		"selectedCount": selectedPageCount,
		"fileRows":      fileListRows,
		"xmlViewKind": func(kind string) string {
			id := map[string]string{"format": "xmlFormatOnly", "structure": "xmlStructureChanged", "added": "xmlAdded", "removed": "xmlRemoved"}[kind]
			if id == "" {
				id = "xmlUnavailable"
			}
			return message(id)
		},
		"fontSide": func(diff PDFFontDiff) *PDFFont { return diff.Side() },
		"fontStatus": func(status string) string {
			switch status {
			case "added":
				return message("added")
			case "removed":
				return message("removed")
			case "modified":
				return message("modified")
			default:
				return message("unchanged")
			}
		},
		"matchDescription": v.pageMatchDescription,
		"selectedNumbers": func(input Input) string {
			numbers := make([]string, 0, len(input.Pages))
			for _, p := range input.Pages {
				if p.Selected {
					numbers = append(numbers, strconv.Itoa(p.Number))
				}
			}
			return strings.Join(numbers, ",")
		},
		"fileKind": func(f *File) string {
			if f == nil {
				return ""
			}
			if f.Kind != "" {
				return f.Kind
			}
			return fileKind(f.Path)
		},
		"inc": func(v int) int { return v + 1 },
		"sub": func(a, b int) int { return a - b },
		// 样式与脚本来自随程序嵌入的源码，不包含输入文档中的字符串。
		"style": func() template.CSS { return template.CSS(reportCSS) },
		"script": func() template.JS {
			// JSON 编码会转义 HTML 特殊字符；只内嵌翻译资源，不拼接文档文字。
			script := "const reportMessages = " + string(scriptMessages) + ";\n" + reportJS
			if r.PDF != nil && !r.CrossFormat {
				script += "\n" + pdfIgnoreJS
			}
			return template.JS(script)
		},
		"value":   quoted,
		"path":    changePath,
		"percent": func(v float64) string { return fmt.Sprintf("%.3f%%", v*100) },
		"imageURL": func(uri string) template.URL {
			if relativeImageURL(uri) {
				return template.URL(uri)
			}
			if !strings.HasPrefix(uri, "data:image/png;base64,") {
				return ""
			}
			if _, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(strings.TrimPrefix(uri, "data:image/png;base64,")))); err != nil {
				return ""
			}
			return template.URL(uri)
		},
		"status": func(s string) string {
			switch s {
			case "added":
				return message("added")
			case "removed":
				return message("removed")
			case "modified":
				return message("modified")
			case "moved":
				return message("moved")
			default:
				return message("unchanged")
			}
		},
	}).Parse(reportHTML)
	if err != nil {
		return err
	}
	return t.Execute(w, r)
}

// coverageWarnings 从结构化页信息翻译已知提示，不解析或改写用户文件名。
func (v reportView) coverageWarnings(comparison Comparison) []string {
	language := v.localizer.Language()
	warnings := make([]string, len(comparison.CoverageWarnings))
	for i, warning := range comparison.CoverageWarnings {
		warnings[i] = comparelocalization.Diagnostic(language, warning)
	}
	if v.report.PDF == nil || v.report.Options.Visual {
		return warnings
	}
	for side, number := range []int{v.report.Baseline, comparison.Target} {
		input := v.report.Inputs[number-1]
		pages := make([]string, 0)
		for _, page := range input.Pages {
			if page.Selected && strings.TrimSpace(page.Text) == "" {
				pages = append(pages, strconv.Itoa(page.Number))
			}
		}
		if len(pages) == 0 {
			continue
		}
		role := "coverageBaseline"
		if side == 1 {
			role = "coverageTarget"
		}
		args := []any{"side", comparelocalization.Text("zh-Hans", role), "file", strconv.Quote(input.Name), "pages", strings.Join(pages, ",")}
		original := comparelocalization.Text("zh-Hans", "noComparableText", args...)
		args[1] = comparelocalization.Text(language, role)
		for i, warning := range comparison.CoverageWarnings {
			if warning == original {
				warnings[i] = comparelocalization.Text(language, "noComparableText", args...)
			}
		}
	}
	return warnings
}

func reportTitle(report *Report) string {
	if report.Text != nil {
		return "文本对比报告"
	}
	if report.Image != nil {
		if report.Image.DocumentInput != 0 {
			return "图片与文档画面对比报告"
		}
		return "图片对比报告"
	}
	if report.CrossFormat {
		return "OFD / PDF 跨格式对比报告"
	}
	if report.PDF != nil {
		return "PDF 对比报告"
	}
	return "OFD 对比报告"
}

func (v reportView) pageMatchDescription(info PageMatchInfo) string {
	id := "compare.page_match.unknown"
	switch info.Method {
	case "manual":
		id = "compare.page_match.manual"
	case "content":
		id = "compare.page_match.content"
	case "text":
		id = "compare.page_match.text"
	case "text_similarity":
		id = "compare.page_match.text_similarity"
	case "sequence":
		id = "compare.page_match.sequence"
	case "number":
		id = "compare.page_match.number"
	case "unmatched":
		id = "compare.page_match.unmatched"
	}
	label := v.localizer.Message(id, map[string]string{"Similarity": fmt.Sprintf("%.1f", info.TextSimilarity*100)})
	if info.SearchLimited {
		label += v.localizer.Message("compare.page_match.limited", nil)
	}
	return label
}

func xmlViewKind(kind string) string {
	switch kind {
	case "format":
		return "仅格式变化（XML 结构相同）"
	case "structure":
		return "XML 结构或内容变化"
	case "added":
		return "新增 XML"
	case "removed":
		return "删除 XML"
	default:
		return "XML 结构分析不可用"
	}
}
