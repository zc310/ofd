package compare

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/zc310/ofd/internal/pdf2ofd"
)

// PDFStructureResult 描述选中页面的结构比较与整份文件的字节比较。
type PDFStructureResult struct {
	// CreationDateOnly 仅在核实文件其余字节完全相同时提供。
	CreationDateOnly *ValueChange      `json:"creation_date_only,omitempty"`
	Sources          []PDFStreamSource `json:"sources,omitempty"`
	sourceIDs        map[string]int
	ResourceChanges  []PDFResourceChange `json:"resource_changes,omitempty"`
	changeIDs        map[resourceChangeKey]int
	Equal            bool `json:"equal"`
	FileBytesEqual   bool `json:"file_bytes_equal"`
	ChangedPages     int  `json:"changed_pages"`
	DetailsHidden    bool `json:"details_hidden,omitempty"`
}

// PDFStructurePage 的字段路径以页或 Form 的有效资源作用域为起点。
type PDFStructurePage struct {
	Bindings        []PDFResourceBinding `json:"bindings,omitempty"`
	Equal           bool                 `json:"equal"`
	Fields          []ValueChange        `json:"fields,omitempty"`
	Programs        []PDFProgramDiff     `json:"programs,omitempty"`
	BeforeSources   []PDFSourceUse       `json:"before_sources,omitempty"`
	AfterSources    []PDFSourceUse       `json:"after_sources,omitempty"`
	ResourceChanges []int                `json:"resource_changes,omitempty"`
	Truncated       bool                 `json:"truncated,omitempty"`
}

// PDFResourceBinding 将规范化指令中的资源编号映射到两个输入的原始名称和对象引用。
type PDFResourceBinding struct {
	Slot   string `json:"slot"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

// PDFSourceUse 指向本目标报告中从 1 开始的流编号。
type PDFSourceUse struct {
	Path string `json:"path"`
	ID   int    `json:"id"`
}

// PDFResourceChange 将同一对资源中的同一字段差异关联到各引用页。
type PDFResourceChange struct {
	ValueChange

	BeforeRef string     `json:"before_ref,omitempty"`
	AfterRef  string     `json:"after_ref,omitempty"`
	Pages     []PagePair `json:"pages"`
}

type resourceChangeKey struct {
	beforeRef, afterRef, path, before, after string
	added, removed                           bool
}

type PDFProgramDiff struct {
	Path         string         `json:"path"`
	BeforeSHA256 string         `json:"before_sha256,omitempty"`
	AfterSHA256  string         `json:"after_sha256,omitempty"`
	Blocks       []XMLViewBlock `json:"blocks,omitempty"`
	Coarse       bool           `json:"coarse,omitempty"`
	Truncated    bool           `json:"truncated,omitempty"`
}

// PDFStreamSource 记录存储信息。绘图流额外保留带字节转义的有界原文。
type PDFStreamSource struct {
	Path         string   `json:"path"`
	Reference    string   `json:"reference,omitempty"`
	Filters      []string `json:"filters,omitempty"`
	StoredBytes  int      `json:"stored_bytes"`
	StoredSHA256 string   `json:"stored_sha256"`
	PayloadBytes int      `json:"payload_bytes"`
	Preview      string   `json:"preview,omitempty"`
	Truncated    bool     `json:"truncated,omitempty"`
	Pages        []int    `json:"pages,omitempty"`
	Side         string   `json:"side,omitempty"`
}

type structurePage struct {
	fields    map[string]string
	labels    map[string]string
	lines     map[string][]string
	truncated map[string]bool
	sources   []PDFStreamSource
	refs      map[string]string
}

type structureReader struct {
	ctx      context.Context //nolint:containedctx // 仅在本次同步遍历期间与解析预算共同传递。
	doc      *model.Context
	page     *structurePage
	hide     bool
	active   map[types.IndirectRef]bool
	nodes    int
	budget   byteBudget
	payloads map[types.IndirectRef]structurePayload
}

// 流摘要按原对象复用，Form 的指令仍在每次引用的资源作用域中解释。
type structurePayload struct {
	source  PDFStreamSource
	digest  string
	content []byte
}

func readPDFStructure(ctx context.Context, s *snapshot) (map[int]*structurePage, error) {
	file, err := os.Open(s.pdf.filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	conf, err := pdfStructureConfiguration(s.pdf.options)
	if err != nil {
		return nil, err
	}
	doc, err := api.ReadContext(ctx, file, conf)
	if err != nil {
		return nil, err
	}
	if err := doc.EnsurePageCount(); err != nil {
		return nil, err
	}
	if doc.PageCount != s.pdf.pageCount {
		return nil, fmt.Errorf("%w: PDF 文档检查与结构分析的页数不一致", errPDFInput)
	}
	if len(s.pdf.options.IgnoreRegions) == 0 {
		s.pdf.creationDate = locateCreationDate(file, doc)
	}
	r := structureReader{ctx: ctx, doc: doc, active: map[types.IndirectRef]bool{}, payloads: map[types.IndirectRef]structurePayload{}, hide: len(s.pdf.options.IgnoreRegions) > 0, budget: byteBudget{remaining: 512 << 20, label: "PDF 结构分析"}}
	pages := map[int]*structurePage{}
	for _, p := range s.input.Pages {
		if !p.Selected {
			continue
		}
		s.pdf.progress("structure", p.Number)
		page, err := r.readPage(p.Number)
		if err != nil {
			return nil, fmt.Errorf("第 %d 页: %w", p.Number, err)
		}
		pages[p.Number] = page
	}
	return pages, ctx.Err()
}

func pdfStructureConfiguration(options PDFOptions) (*model.Configuration, error) {
	conf, err := api.LoadConfiguration(api.ConfigurationOptions{Mode: api.ConfigurationModeStateless})
	if err != nil {
		return nil, err
	}
	conf.Limits.MaxInputBytes = options.MaxInputBytes
	conf.Limits.MaxDecodeBytes = 32 << 20
	conf.Limits.MaxStreamBytes = min(options.MaxInputBytes, 32<<20)
	conf.Limits.MaxObjectCount = 1_000_000
	conf.Limits.MaxXRefEntries = 1_000_000
	conf.Limits.MaxRecursionDepth = 64
	return conf, nil
}

func (r *structureReader) readPage(n int) (*structurePage, error) {
	d, _, attrs, err := r.doc.PageDict(r.ctx, n, false)
	if err != nil {
		return nil, err
	}
	if attrs.MediaBox == nil {
		return nil, fmt.Errorf("%w: 缺少 MediaBox", errPDFInput)
	}
	crop := attrs.CropBox
	if crop == nil {
		crop = attrs.MediaBox
	}
	r.page = &structurePage{fields: map[string]string{}, labels: map[string]string{}, refs: map[string]string{}, lines: map[string][]string{}, truncated: map[string]bool{}}
	unit := d["UserUnit"]
	if unit == nil {
		unit = types.Integer(1)
	}
	for k, v := range map[string]types.Object{"/MediaBox": attrs.MediaBox.Array(), "/CropBox": crop.Array(), "/Rotate": types.Integer(attrs.Rotate), "/UserUnit": unit} {
		if err := r.object(k, v, attrs.Resources, 0); err != nil {
			return nil, err
		}
	}
	obj, err := r.doc.Dereference(d["Contents"])
	if err != nil {
		return nil, err
	}
	var parts []types.Object
	if a, ok := obj.(types.Array); ok {
		parts = a
	} else if obj != nil {
		parts = []types.Object{d["Contents"]}
	}
	var content []byte
	for i, obj := range parts {
		sd, _, err := r.doc.DereferenceStreamDict(obj)
		if err != nil {
			return nil, err
		}
		if sd == nil {
			return nil, fmt.Errorf("%w: 无效的页面内容流引用", errPDFInput)
		}
		payload, err := r.readStream(fmt.Sprintf("/Contents[%d]", i+1), obj, sd, true)
		if err != nil {
			return nil, err
		}
		if len(payload.content) > 32<<20-len(content) {
			return nil, fmt.Errorf("%w: 页面合并内容流超过 32 MiB", errPDFLimit)
		}
		content = append(content, payload.content...)
	}
	err = r.program("", content, attrs.Resources, 0)
	return r.page, err
}

func (r *structureReader) payload(sd *types.StreamDict) ([]byte, error) {
	if err := r.ctx.Err(); err != nil {
		return nil, err
	}
	if err := r.doc.DecodeStream(sd); err != nil {
		return nil, err
	}
	if len(sd.Content) > 32<<20 {
		return nil, fmt.Errorf("%w: 单流载荷超过 32 MiB", errPDFLimit)
	}
	if err := r.budget.take(int64(len(sd.Content)) + int64(len(sd.Raw))); err != nil {
		return nil, err
	}
	return sd.Content, nil
}

func (r *structureReader) readStream(path string, obj types.Object, sd *types.StreamDict, program bool) (structurePayload, error) {
	if err := r.budget.take(int64(len(path)) + 128); err != nil {
		return structurePayload{}, err
	}
	ref, indirect := obj.(types.IndirectRef)
	p, found := r.payloads[ref]
	if !found || program && p.content == nil {
		data, err := r.payload(sd)
		if err != nil {
			return p, err
		}
		p.digest = fmt.Sprintf("%x", sha256.Sum256(data))
		p.source = PDFStreamSource{StoredBytes: len(sd.Raw), PayloadBytes: len(data)}
		if program {
			p.content = data
		}
		if !r.hide {
			p.source.StoredSHA256 = fmt.Sprintf("%x", sha256.Sum256(sd.Raw))
			if indirect {
				p.source.Reference = ref.PDFString()
			}
			for _, f := range sd.FilterPipeline {
				p.source.Filters = append(p.source.Filters, f.Name)
			}
			if program {
				n := min(4096, len(data))
				p.source.Preview = strconv.QuoteToASCII(string(data[:n]))
				p.source.Truncated = n < len(data)
			}
		}
		if indirect {
			r.payloads[ref] = p
		}
	}
	if !r.hide {
		source := p.source
		source.Path = r.page.path(path)
		r.page.sources = append(r.page.sources, source)
	}
	return p, nil
}

func (p *structurePage) path(path string) string {
	for pos := len(path); pos > 0; {
		if label, ok := p.labels[path[:pos]]; ok {
			return label + path[pos:]
		}
		pos = strings.LastIndexByte(path[:pos], '/')
	}
	return path
}

func (r *structureReader) object(path string, obj types.Object, res types.Dict, depth int) error {
	r.nodes++
	if r.nodes > 1_000_000 || depth > 64 {
		return fmt.Errorf("%w: PDF 结构对象数或深度超过上限", errPDFLimit)
	}
	if err := r.budget.take(int64(len(path)) + 64); err != nil {
		return err
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if ref, ok := obj.(types.IndirectRef); ok {
		if r.active[ref] {
			return fmt.Errorf("%w: PDF 资源循环引用 %s", errPDFInput, path)
		}
		r.active[ref] = true
		defer delete(r.active, ref)
	}
	v, err := r.doc.Dereference(obj)
	if err != nil {
		return err
	}
	if _, indirect := obj.(types.IndirectRef); indirect && v == nil {
		return fmt.Errorf("%w: 无效引用 %s", errPDFInput, path)
	}
	switch x := v.(type) {
	case types.StreamDict:
		return r.stream(path, obj, &x, res, depth)
	case types.Dict:
		r.page.fields[path] = "<< >>"
		return r.dictionary(path, x, res, depth)
	case types.Array:
		parts := make([]string, 0, min(len(x), 32))
		simple := len(x) <= 32
		for _, el := range x {
			switch el.(type) {
			case types.Float, types.Integer, types.Boolean, types.Name:
			default:
				simple = false
			}
			if !simple {
				break
			}
			parts = append(parts, scalarSyntax(el))
		}
		if simple {
			r.page.fields[path] = "[" + strings.Join(parts, " ") + "]"
			return nil
		}
		r.page.fields[path] = fmt.Sprintf("array[%d]", len(x))
		for i, el := range x {
			if err := r.object(fmt.Sprintf("%s[%d]", path, i), el, res, depth+1); err != nil {
				return err
			}
		}
	case types.StringLiteral, types.HexLiteral:
		var b []byte
		if s, ok := v.(types.StringLiteral); ok {
			b, err = types.Unescape(s.Value())
		} else if s, ok := v.(types.HexLiteral); ok {
			b, err = s.Bytes()
		}
		if err != nil {
			return err
		}
		if err := r.budget.take(int64(len(b)) * 2); err != nil {
			return err
		}
		r.page.fields[path] = fmt.Sprintf("<%X>", b)
	default:
		r.page.fields[path] = scalarSyntax(v)
	}
	return nil
}

func scalarSyntax(obj types.Object) string {
	if obj == nil {
		return "null"
	}
	if f, ok := obj.(types.Float); ok {
		return strconv.FormatFloat(float64(f), 'f', -1, 64)
	}
	return obj.PDFString()
}

func (r *structureReader) dictionary(path string, d types.Dict, res types.Dict, depth int) error {
	for _, key := range slices.Sorted(maps.Keys(d)) {
		if err := r.object(path+"/"+key, d[key], res, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (r *structureReader) stream(path string, obj types.Object, sd *types.StreamDict, res types.Dict, depth int) error {
	d := maps.Clone(sd.Dict)
	delete(d, "Length")
	delete(d, "Filter")
	delete(d, "DecodeParms")
	form := d["Subtype"] == types.Name("Form")
	payload, err := r.readStream(path, obj, sd, form)
	if err != nil {
		return err
	}
	if form {
		if local := d["Resources"]; local != nil {
			res, err = r.doc.DereferenceDict(local)
			if err != nil {
				return err
			}
		}
		delete(d, "Resources")
		if err := r.program(path, payload.content, res, depth+1); err != nil {
			return err
		}
	} else {
		if d["Subtype"] == types.Name("Image") {
			if name, ok := d["ColorSpace"].(types.Name); ok {
				group, err := r.doc.DereferenceDict(res["ColorSpace"])
				if err != nil {
					return err
				}
				if space, found := group.Find(name.Value()); found {
					d["ColorSpace"] = space
				}
			}
		}
		basis := "decoded"
		for _, f := range sd.FilterPipeline {
			switch f.Name {
			case "DCTDecode", "JPXDecode", "JBIG2Decode":
				basis = f.Name
				if len(f.DecodeParms) > 0 {
					d["DecodeParms"] = f.DecodeParms
				}
			}
		}
		r.page.fields[path+"/@data"] = fmt.Sprintf("%s %d B sha256 %s", basis, payload.source.PayloadBytes, payload.digest)
	}
	return r.dictionary(path, d, res, depth)
}

func (r *structureReader) program(root string, data []byte, res types.Dict, depth int) error {
	path := root + "/Contents"
	// Device 颜色既可由操作符直接使用，也可由页面或 Form 的默认色空间重定义。
	// 默认空间可直接影响初始图形状态，按当前作用域记录三个有效重定义。
	spaces, err := r.doc.DereferenceDict(res["ColorSpace"])
	if err != nil {
		return err
	}
	for _, name := range []string{"DefaultGray", "DefaultRGB", "DefaultCMYK"} {
		if obj, ok := spaces.Find(name); ok {
			if err := r.object(root+"/Resources/ColorSpace/"+name, obj, res, depth+1); err != nil {
				return err
			}
		}
	}
	bindings := map[string]string{}
	counts := map[string]int{}
	bind := func(kind, name string) (string, error) {
		key := kind + "/" + types.EncodeName(name)
		if label, ok := bindings[key]; ok {
			return label, nil
		}
		group, err := r.doc.DereferenceDict(res[kind])
		if err != nil {
			return "", err
		}
		obj, ok := group.Find(name)
		if !ok {
			if kind == "ColorSpace" && slices.Contains([]string{"DeviceGray", "DeviceRGB", "DeviceCMYK", "Pattern"}, name) {
				return "/" + name, nil
			}
			return "", fmt.Errorf("%w: 找不到 PDF 资源 %s", errPDFInput, key)
		}
		counts[kind]++
		label := fmt.Sprintf("%s[%d]", kind, counts[kind])
		bindings[key] = label
		field := root + "/Resources/" + label
		r.page.labels[field] = r.page.path(root) + "/Resources/" + key
		if ref, ok := obj.(types.IndirectRef); ok {
			r.page.refs[field] = ref.PDFString()
		}
		return label, r.object(field, obj, res, depth+1)
	}
	inlineCount := 0
	inline := func(sd *types.StreamDict) (string, error) {
		inlineCount++
		field := fmt.Sprintf("%s/InlineImage[%d]", root, inlineCount)
		if n, ok := sd.Dict["ColorSpace"].(types.Name); ok {
			if spaces, err := r.doc.DereferenceDict(res["ColorSpace"]); err != nil {
				return "", err
			} else if value, ok := spaces.Find(n.Value()); ok {
				sd.Dict["ColorSpace"] = value
			}
		}
		return fmt.Sprintf("#%d", inlineCount), r.stream(field, nil, sd, res, depth+1)
	}
	hash := sha256.New()
	shown := 0
	err = pdf2ofd.InspectContent(r.ctx, r.doc, res, data, bind, inline, func(line string) error {
		if err := r.budget.take(int64(len(line)) + 32); err != nil {
			return err
		}
		fmt.Fprintf(hash, "%d:%s", len(line), line)
		if !r.hide && !r.page.truncated[path] {
			shown += len(line)
			if shown <= 256<<10 && len(r.page.lines[path]) < 4000 {
				r.page.lines[path] = append(r.page.lines[path], line)
			} else {
				r.page.truncated[path] = true
			}
		}
		return nil
	})
	r.page.fields[path+"/@operations"] = hex.EncodeToString(hash.Sum(nil))
	return err
}
