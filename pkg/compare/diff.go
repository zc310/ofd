package compare

import (
	"context"
	"math"
	"sort"
)

func compareSnapshots(ctx context.Context, base, target *snapshot, options Options, remaining *int64) (Comparison, error) {
	c := Comparison{Equal: true, PagesEqual: true, Files: []FileChange{}, Pages: []PageChange{}, DirectoriesAdded: []string{}, DirectoriesRemoved: []string{}}
	if base.pdf != nil && base.pdf.structure != nil {
		c.PDFStructure = &PDFStructureResult{Equal: true, FileBytesEqual: base.input.SHA256 == target.input.SHA256, DetailsHidden: len(base.pdf.options.IgnoreRegions) > 0}
	}
	var pairs []pagePairMatch
	var err error
	if options.documentSelection == nil {
		pairs, err = matchPages(ctx, selectedPages(base.input.Pages, options.Pages), selectedPages(target.input.Pages, options.Pages), options)
	} else {
		var plan DocumentPagePlan
		plan, err = PlanDocumentPages([2]int{len(base.input.Pages), len(target.input.Pages)}, options.documentSelection)
		pairs = make([]pagePairMatch, 0, len(plan.Pairs))
		for _, pair := range plan.Pairs {
			method := "number"
			if options.documentSelection.Mode == "pairs" {
				method = "manual"
			}
			if pair.Before == 0 || pair.After == 0 {
				method = "unmatched"
			}
			pairs = append(pairs, pagePairMatch{Before: pair.Before, After: pair.After, Info: PageMatchInfo{Method: method}})
		}
	}
	if err != nil {
		return c, err
	}
	c.DirectoriesAdded = difference(target.input.Directories, base.input.Directories)
	c.DirectoriesRemoved = difference(base.input.Directories, target.input.Directories)
	var removed []*File
	var added []*File
	for i := range base.input.Files {
		before := &base.input.Files[i]
		after := target.files[before.Path]
		if after == nil {
			removed = append(removed, before)
			continue
		}
		if before.SHA256 == after.SHA256 {
			continue
		}
		change := FileChange{Status: "modified", Before: before, After: after}
		c.Files = append(c.Files, change)
		c.Summary.FilesModified++
	}
	for i := range target.input.Files {
		f := &target.input.Files[i]
		if base.files[f.Path] == nil {
			added = append(added, f)
		}
	}
	byHash := map[string][]*File{}
	for _, f := range added {
		byHash[f.SHA256] = append(byHash[f.SHA256], f)
	}
	used := map[string]bool{}
	for _, f := range removed {
		matches := byHash[f.SHA256]
		if len(matches) > 0 {
			after := matches[0]
			byHash[f.SHA256] = matches[1:]
			used[after.Path] = true
			c.Files = append(c.Files, FileChange{Status: "moved", Before: f, After: after})
			c.Summary.FilesMoved++
		} else {
			c.Files = append(c.Files, FileChange{Status: "removed", Before: f})
			c.Summary.FilesRemoved++
		}
	}
	for _, f := range added {
		if !used[f.Path] {
			c.Files = append(c.Files, FileChange{Status: "added", After: f})
			c.Summary.FilesAdded++
		}
	}
	sort.Slice(c.Files, func(i, j int) bool { return changePath(c.Files[i]) < changePath(c.Files[j]) })
	for i := range c.Files {
		if err := ctx.Err(); err != nil {
			return c, err
		}
		change := &c.Files[i]
		if err := compareXMLChange(ctx, base, target, change, options); err != nil {
			return c, err
		}
		if change.Before != nil && change.Before.Kind == "image" {
			var err error
			change.BeforePreview, err = resourcePreview(ctx, base, change.Before, options)
			if err != nil {
				return c, err
			}
		}
		if change.After != nil && change.After.Kind == "image" {
			var err error
			change.AfterPreview, err = resourcePreview(ctx, target, change.After, options)
			if err != nil {
				return c, err
			}
		}
		if err := reserveData(options, change); err != nil {
			return c, err
		}
	}
	for _, pair := range pairs {
		if err := ctx.Err(); err != nil {
			return c, err
		}
		p := PageChange{Before: pair.Before, After: pair.After, Status: "unchanged", Match: pair.Info}
		if target.pdf != nil {
			if p.After > 0 {
				target.pdf.progress("compare", p.After)
			} else if base.pdf != nil {
				base.pdf.progress("compare", p.Before)
			}
		}
		switch {
		case p.Before == 0:
			p.Status = "added"
			c.Summary.PagesAdded++
		case p.After == 0:
			p.Status = "removed"
			c.Summary.PagesRemoved++
		default:
			a, b := base.input.Pages[p.Before-1], target.input.Pages[p.After-1]
			p.Moved = p.Before != p.After && options.documentSelection == nil
			p.TextChanged = a.Text != b.Text
			p.SizeChanged = a.Width != b.Width || a.Height != b.Height || a.Rotation != b.Rotation
			if base.image != nil && target.image != nil {
				p.SizeChanged = a.PixelWidth != b.PixelWidth || a.PixelHeight != b.PixelHeight
			}
			if options.pagesOnly {
				// PDF 点与毫米互换会引入舍入差异，跨格式比较可见尺寸到 0.001 mm。
				p.SizeChanged = math.Abs(a.Width-b.Width) > 0.001 || math.Abs(a.Height-b.Height) > 0.001
			}
			if (!options.pagesOnly && a.ContentSHA256 != b.ContentSHA256) || p.TextChanged || p.SizeChanged {
				p.Status = "modified"
			}
			if p.Moved {
				c.Summary.PagesMoved++
			}
		}
		beforeText, afterText := pageText(base.input, p.Before), pageText(target.input, p.After)
		if beforeText != afterText {
			p.TextChanged = true
			var err error
			p.TextDiff, p.TextDiffCoarse, err = textDifferences(ctx, beforeText, afterText)
			if err != nil {
				return c, err
			}
			if base.pdf != nil && target.pdf != nil {
				p.TextRegions = pdfTextRegions(base, target, p)
			}
		}
		if options.Visual {
			var err error
			visualOptions := options
			visualOptions.previews = (base.pdf != nil || options.previewUnchanged) && p.TextChanged
			p.Visual, err = compareVisual(ctx, base, target, p.Before, p.After, visualOptions, remaining)
			if err != nil {
				return c, err
			}
			if p.Visual.ChangedPixels > 0 {
				c.Summary.VisualPagesChanged++
				if p.Status == "unchanged" {
					p.Status = "modified"
				}
			}
		}
		if p.Status == "modified" {
			c.Summary.PagesModified++
		}
		if p.Status != "unchanged" || p.Moved {
			c.Equal = false
			c.PagesEqual = false
		}
		if c.PDFStructure != nil {
			p.PDFStructure, err = compareStructurePage(ctx, base.pdf.structure[p.Before], target.pdf.structure[p.After], PagePair{p.Before, p.After}, options, c.PDFStructure)
			if err != nil {
				return c, err
			}
		}
		if err := reserveData(options, p); err != nil {
			return c, err
		}
		c.Pages = append(c.Pages, p)
	}
	if len(c.Files) > 0 || len(c.DirectoriesAdded) > 0 || len(c.DirectoriesRemoved) > 0 || (!options.pagesOnly && base.input.Documents != target.input.Documents) {
		c.Equal = false
	}
	if c.PDFStructure != nil {
		fonts, changes, truncated := comparePDFFonts(base.pdf.fonts, target.pdf.fonts)
		c.PDFStructure.FontChanges = changes
		if c.PDFStructure.DetailsHidden {
			// 忽略区域隐藏结构明细时，字体清单同样不写入报告；结论仍按字体变化判定。
			c.PDFStructure.Fonts = nil
			c.PDFStructure.FontsTruncated = false
		} else {
			c.PDFStructure.Fonts = fonts
			c.PDFStructure.FontsTruncated = truncated
		}
		if changes > 0 {
			c.PDFStructure.Equal = false
		}
		c.PDFStructure.sourceIDs = nil
		c.PDFStructure.changeIDs = nil
		c.AllChecksEqual = new(c.Equal && c.PDFStructure.Equal)
		if err := reserveData(options, c.PDFStructure); err != nil {
			return c, err
		}
	}
	return c, nil
}

func compareXMLChange(ctx context.Context, base, target *snapshot, change *FileChange, options Options) error {
	// 内容完全相同的移动文件只改变路径，不需要重新分析 XML。
	if change.Status == "moved" {
		return nil
	}
	var before, after map[string]string
	var beforeData, afterData []byte
	var err error
	if change.Before != nil && change.Before.Kind == "xml" {
		before, beforeData, err = base.xmlFields(ctx, change.Before, options)
		if err != nil {
			return err
		}
	}
	if change.After != nil && change.After.Kind == "xml" {
		after, afterData, err = target.xmlFields(ctx, change.After, options)
		if err != nil {
			return err
		}
	}
	if before != nil && after != nil {
		change.XMLChanges, change.XMLTruncated = fieldChanges(before, after, options.MaxChanges)
	}
	change.XMLView, err = buildXMLView(ctx, *change, before, after, beforeData, afterData)
	return err
}

func changePath(c FileChange) string {
	if c.After != nil {
		return c.After.Path
	}
	return c.Before.Path
}

func difference(a, b []string) []string {
	set := map[string]bool{}
	for _, s := range b {
		set[s] = true
	}
	var out []string
	for _, s := range a {
		if !set[s] {
			out = append(out, s)
		}
	}
	return out
}
