package parser

import (
	"errors"
	"maps"
	"os"
	"testing"

	"github.com/zc310/ofd/pkg/spec"
)

func TestAnnotationsLoadOnDemand(t *testing.T) {
	doc := &Document{
		annotations:         make(map[spec.StID]*spec.PageAnnot),
		annotationLocations: make(map[spec.StID]spec.StLoc),
	}
	if got := doc.GetAnnotation(1); got != nil {
		t.Fatalf("未登记注解页面返回 = %+v", got)
	}
	if len(doc.annotations) != 0 {
		t.Fatalf("未加载注解缓存 = %d, want 0", len(doc.annotations))
	}
}

// annotationsPackage 构造声明了 Annotations 的最小 OFD 包，extra 里的条目会覆盖默认值。
func annotationsPackage(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	document := `<?xml version="1.0" encoding="UTF-8"?><ofd:Document xmlns:ofd="http://www.ofdspec.org/2016">` +
		`<ofd:CommonData><ofd:MaxUnitID>5</ofd:MaxUnitID>` +
		`<ofd:PageArea><ofd:PhysicalBox>0 0 210 297</ofd:PhysicalBox></ofd:PageArea></ofd:CommonData>` +
		`<ofd:Pages><ofd:Page ID="1" BaseLoc="Pages/Page_0/Content.xml"/></ofd:Pages>` +
		`<ofd:Annotations>Annotations.xml</ofd:Annotations></ofd:Document>`
	ofd := `<?xml version="1.0" encoding="UTF-8"?><ofd:OFD xmlns:ofd="http://www.ofdspec.org/2016" Version="1.0" DocType="OFD">` +
		`<ofd:DocBody><ofd:DocInfo><ofd:DocID>t</ofd:DocID><ofd:Version>1.0</ofd:Version></ofd:DocInfo>` +
		`<ofd:DocRoot>Doc_0/Document.xml</ofd:DocRoot></ofd:DocBody></ofd:OFD>`
	page := `<?xml version="1.0" encoding="UTF-8"?><ofd:Page xmlns:ofd="http://www.ofdspec.org/2016">` +
		`<ofd:Area><ofd:PhysicalBox>0 0 210 297</ofd:PhysicalBox></ofd:Area>` +
		`<ofd:Content><ofd:Layer ID="4"/></ofd:Content></ofd:Page>`

	entries := map[string]string{
		"OFD.xml":                        ofd,
		"Doc_0/Document.xml":             document,
		"Doc_0/Pages/Page_0/Content.xml": page,
	}
	maps.Copy(entries, extra)
	return parserTestArchive(t, entries)
}

func TestMissingAnnotationsIndexIsTreatedAsNoAnnotations(t *testing.T) {
	parsed, err := NewOFD(annotationsPackage(t, nil))
	if err != nil {
		t.Fatalf("注解索引文件缺失时应能解析文档: %v", err)
	}
	defer parsed.Close()

	if len(parsed.Documents) != 1 {
		t.Fatalf("document count = %d, want 1", len(parsed.Documents))
	}
	doc := parsed.Documents[0]
	if doc.PageCount() != 1 {
		t.Fatalf("page count = %d, want 1", doc.PageCount())
	}
	if err := doc.Pages[0].EnsureLoaded(); err != nil {
		t.Fatal(err)
	}
	if got := doc.GetAnnotation(1); got != nil {
		t.Fatalf("无注解时 GetAnnotation 返回 = %+v", got)
	}
	if doc.AnnotationPageCount() != 0 {
		t.Fatalf("annotation page count = %d, want 0", doc.AnnotationPageCount())
	}
}

func TestBrokenAnnotationsIndexStillFails(t *testing.T) {
	_, err := NewOFD(annotationsPackage(t, map[string]string{
		"Doc_0/Annotations.xml": "<ofd:Annotations><ofd:Page PageID=",
	}))
	if err == nil {
		t.Fatal("注解索引文件存在但 XML 非法时应返回错误")
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Fatalf("错误不应是文件不存在: %v", err)
	}
}
