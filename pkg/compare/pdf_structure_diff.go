package compare

import (
	"context"
	"maps"
	"slices"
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
