package compare

import (
	"context"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func compareStructurePage(ctx context.Context, a, b *structurePage, pair PagePair, options Options, total *PDFStructureResult) (*PDFStructurePage, error) {
	addedOrRemoved := a == nil || b == nil
	if a == nil {
		a = &structurePage{}
	}
	if b == nil {
		b = &structurePage{}
	}
	result := &PDFStructurePage{Equal: !addedOrRemoved && maps.Equal(a.fields, b.fields)}
	if !result.Equal {
		total.Equal = false
		total.ChangedPages++
	}
	if total.DetailsHidden {
		return result, nil
	}
	slots := maps.Clone(a.labels)
	if slots == nil {
		slots = map[string]string{}
	}
	maps.Copy(slots, b.labels)
	for _, slot := range slices.Sorted(maps.Keys(slots)) {
		result.Bindings = append(result.Bindings, PDFResourceBinding{Slot: slot, Before: strings.TrimSpace(a.labels[slot] + " " + a.refs[slot]), After: strings.TrimSpace(b.labels[slot] + " " + b.refs[slot])})
	}
	result.BeforeSources = total.sourceUses("before", pair.Before, a.sources)
	result.AfterSources = total.sourceUses("after", pair.After, b.sources)
	if result.Equal {
		return result, nil
	}
	fields, truncated := fieldChanges(a.fields, b.fields, options.MaxChanges)
	result.Truncated = truncated
	for _, f := range fields {
		path := a.path(f.Path)
		if f.After != nil {
			path = b.path(f.Path)
		}
		if program, ok := strings.CutSuffix(f.Path, "/@operations"); ok {
			blocks, coarse, err := alignXMLLines(ctx, a.lines[program], b.lines[program])
			if err != nil {
				return nil, err
			}
			result.Programs = append(result.Programs, PDFProgramDiff{Path: strings.TrimSuffix(path, "/@operations"), BeforeSHA256: a.fields[f.Path], AfterSHA256: b.fields[f.Path], Blocks: blocks, Coarse: coarse, Truncated: a.truncated[program] || b.truncated[program]})
			continue
		}
		if id := total.resourceField(a, b, f, path, pair); id > 0 {
			result.ResourceChanges = append(result.ResourceChanges, id)
			continue
		}
		f.Path = path
		result.Fields = append(result.Fields, f)
	}
	return result, nil
}

func (t *PDFStructureResult) sourceUses(side string, page int, sources []PDFStreamSource) []PDFSourceUse {
	if t.sourceIDs == nil {
		t.sourceIDs = map[string]int{}
	}
	uses := make([]PDFSourceUse, 0, len(sources))
	for _, s := range sources {
		key := side + ":" + s.Reference
		if s.Reference == "" {
			key += ":" + strconv.Itoa(page) + s.Path
		}
		id := t.sourceIDs[key]
		if id == 0 {
			id = len(t.Sources) + 1
			t.sourceIDs[key] = id
			s.Side = side
			t.Sources = append(t.Sources, s)
		}
		entry := &t.Sources[id-1]
		if len(entry.Pages) == 0 || entry.Pages[len(entry.Pages)-1] != page {
			entry.Pages = append(entry.Pages, page)
		}
		uses = append(uses, PDFSourceUse{Path: s.Path, ID: id})
	}
	return uses
}

func (t *PDFStructureResult) resourceField(a, b *structurePage, f ValueChange, path string, pair PagePair) int {
	for pos := len(f.Path); pos > 0; pos = strings.LastIndexByte(f.Path[:pos], '/') {
		root := f.Path[:pos]
		left, right := a.refs[root], b.refs[root]
		if left == "" && right == "" {
			continue
		}
		key := resourceChangeKey{beforeRef: left, afterRef: right, path: f.Path[pos:], added: f.Before == nil, removed: f.After == nil}
		if f.Before != nil {
			key.before = *f.Before
		}
		if f.After != nil {
			key.after = *f.After
		}
		if t.changeIDs == nil {
			t.changeIDs = map[resourceChangeKey]int{}
		}
		id := t.changeIDs[key]
		if id == 0 {
			id = len(t.ResourceChanges) + 1
			t.changeIDs[key] = id
			f.Path = path
			t.ResourceChanges = append(t.ResourceChanges, PDFResourceChange{ValueChange: f, BeforeRef: left, AfterRef: right})
		}
		change := &t.ResourceChanges[id-1]
		if len(change.Pages) == 0 || change.Pages[len(change.Pages)-1] != pair {
			change.Pages = append(change.Pages, pair)
		}
		return id
	}
	return 0
}

// maxFontDiffs 限制报告中保留的字体条目数，其余用 FontsTruncated 标记。
const maxFontDiffs = 200

// comparePDFFonts 配对两侧字体。内嵌程序摘要相同的同名或改名、改子集前缀字体
// 先按摘要配对；其余按规范化名分组配对。返回差异列表、修改/新增/删除数量以及是否截断。
func comparePDFFonts(before, after []PDFFont) ([]PDFFontDiff, int, bool) {
	usedBefore := make([]bool, len(before))
	usedAfter := make([]bool, len(after))
	diffs := []PDFFontDiff{}
	changed := 0
	// 内嵌程序字节相同即可确认是同一字体，即使 BaseFont 或子集前缀变化。
	// 先配对同名同程序字体，再允许改名，避免多个字体共享程序时抢占同名条目。
	for pass := range 2 {
		for i := range before {
			if usedBefore[i] || before[i].FileSHA256 == "" {
				continue
			}
			for j := range after {
				if usedAfter[j] || after[j].FileSHA256 != before[i].FileSHA256 {
					continue
				}
				if pass == 0 && before[i].Name != after[j].Name {
					continue
				}
				usedBefore[i], usedAfter[j] = true, true
				diff, modified := newFontDiff(before[i], after[j])
				diffs = append(diffs, diff)
				if modified {
					changed++
				}
				break
			}
		}
	}
	beforeGroups, afterGroups := map[string][]int{}, map[string][]int{}
	for i, font := range before {
		if !usedBefore[i] {
			beforeGroups[font.Name] = append(beforeGroups[font.Name], i)
		}
	}
	for i, font := range after {
		if !usedAfter[i] {
			afterGroups[font.Name] = append(afterGroups[font.Name], i)
		}
	}
	names := map[string]bool{}
	for name := range beforeGroups {
		names[name] = true
	}
	for name := range afterGroups {
		names[name] = true
	}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		pairs, leftBefore, leftAfter := pairFonts(before, after, beforeGroups[name], afterGroups[name])
		for _, pair := range pairs {
			diff, modified := newFontDiff(before[pair[0]], after[pair[1]])
			diffs = append(diffs, diff)
			if modified {
				changed++
			}
		}
		for _, index := range leftBefore {
			font := before[index]
			changed++
			diffs = append(diffs, PDFFontDiff{Status: "removed", Before: &font})
		}
		for _, index := range leftAfter {
			font := after[index]
			changed++
			diffs = append(diffs, PDFFontDiff{Status: "added", After: &font})
		}
	}
	sort.SliceStable(diffs, func(i, j int) bool {
		if rank, other := fontStatusRank(diffs[i].Status), fontStatusRank(diffs[j].Status); rank != other {
			return rank < other
		}
		left, right := fontSortName(diffs[i]), fontSortName(diffs[j])
		if left != right {
			return left < right
		}
		return fontSortTag(diffs[i]) < fontSortTag(diffs[j])
	})
	truncated := len(diffs) > maxFontDiffs
	if truncated {
		diffs = diffs[:maxFontDiffs]
	}
	return diffs, changed, truncated
}

// newFontDiff 生成一份配对字体的差异；modified 表示是否存在字段变化。
func newFontDiff(before, after PDFFont) (PDFFontDiff, bool) {
	changes := fontChanges(before, after)
	if len(changes) == 0 {
		return PDFFontDiff{Status: "unchanged", Before: &before, After: &after}, false
	}
	return PDFFontDiff{Status: "modified", Before: &before, After: &after, Changes: changes}, true
}

// Side 返回差异中实际存在的一侧，用于展示名称与内嵌信息。
func (d PDFFontDiff) Side() *PDFFont {
	if d.After != nil {
		return d.After
	}
	return d.Before
}

// pairFonts 先按内嵌程序配对，剩余按出现顺序兜底。
func pairFonts(before, after []PDFFont, beforeIndexes, afterIndexes []int) ([][2]int, []int, []int) {
	var pairs [][2]int
	leftBefore, leftAfter := []int{}, []int{}
	used := make([]bool, len(afterIndexes))
	for _, i := range beforeIndexes {
		matched := -1
		for position, j := range afterIndexes {
			if used[position] || !sameFontProgram(before[i], after[j]) {
				continue
			}
			matched = position
			break
		}
		if matched >= 0 {
			used[matched] = true
			pairs = append(pairs, [2]int{i, afterIndexes[matched]})
		} else {
			leftBefore = append(leftBefore, i)
		}
	}
	for position, j := range afterIndexes {
		if !used[position] {
			leftAfter = append(leftAfter, j)
		}
	}
	for len(leftBefore) > 0 && len(leftAfter) > 0 {
		pairs = append(pairs, [2]int{leftBefore[0], leftAfter[0]})
		leftBefore, leftAfter = leftBefore[1:], leftAfter[1:]
	}
	return pairs, leftBefore, leftAfter
}

func sameFontProgram(before, after PDFFont) bool {
	return before.Embedded == after.Embedded &&
		before.FileKind == after.FileKind &&
		before.FileBytes == after.FileBytes &&
		before.FileSHA256 == after.FileSHA256 &&
		before.Type == after.Type
}

func fontChanges(before, after PDFFont) []ValueChange {
	changes, _ := fieldChanges(fontFields(before), fontFields(after), maxFontDiffs)
	return changes
}

func fontFields(font PDFFont) map[string]string {
	fields := map[string]string{
		"/Name":     font.Name,
		"/Type":     font.Type,
		"/Embedded": strconv.FormatBool(font.Embedded),
	}
	if font.SubsetTag != "" {
		fields["/SubsetTag"] = font.SubsetTag
	}
	if font.FileKind != "" {
		fields["/FileKind"] = font.FileKind
	}
	if font.FileBytes > 0 {
		fields["/FileBytes"] = strconv.Itoa(font.FileBytes)
	}
	if font.FileSHA256 != "" {
		fields["/FileSHA256"] = font.FileSHA256
	}
	if font.FileError != "" {
		fields["/FileError"] = font.FileError
	}
	return fields
}

// fontStatusKey 把字体差异状态映射到通用状态消息键。
func fontStatusKey(status string) string {
	switch status {
	case "added":
		return "added"
	case "removed":
		return "removed"
	case "modified":
		return "modified"
	default:
		return "unchanged"
	}
}

func fontStatusRank(status string) int {
	switch status {
	case "modified":
		return 0
	case "added":
		return 1
	case "removed":
		return 2
	default:
		return 3
	}
}

func fontSortName(diff PDFFontDiff) string {
	if diff.After != nil {
		return diff.After.Name
	}
	if diff.Before != nil {
		return diff.Before.Name
	}
	return ""
}

func fontSortTag(diff PDFFontDiff) string {
	if diff.After != nil {
		return diff.After.SubsetTag
	}
	if diff.Before != nil {
		return diff.Before.SubsetTag
	}
	return ""
}
