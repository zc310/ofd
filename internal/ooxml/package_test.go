package ooxml

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// TestPackageWritesContentTypesFirst 校验 [Content_Types].xml 是第一个部件，
// 并登记了 Default、Override 与包级关系。
func TestPackageWritesContentTypesFirst(t *testing.T) {
	var buf bytes.Buffer
	pkg := NewPackage(&buf)
	pkg.SetMainDocument("word/document.xml")
	pkg.AddOverride("/word/document.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml")
	pkg.SetCoreProperties(CoreProperties{Title: "标题", Creator: "作者"})
	pkg.AddImageDefaults()
	if err := pkg.WriteContentTypes(); err != nil {
		t.Fatalf("写出内容类型失败: %v", err)
	}
	if err := pkg.WriteRootRels(); err != nil {
		t.Fatalf("写出包级关系失败: %v", err)
	}
	if err := pkg.WriteRaw("word/document.xml", []byte("<document/>")); err != nil {
		t.Fatalf("写出文档部件失败: %v", err)
	}
	if err := pkg.Close(); err != nil {
		t.Fatalf("关闭包失败: %v", err)
	}

	names, parts := readPackage(t, buf.Bytes())
	if len(names) == 0 || names[0] != PartContentTypes {
		t.Fatalf("第一个部件 = %v，期望 %s", names, PartContentTypes)
	}
	for _, want := range []string{
		`Extension="rels"`,
		`Extension="xml"`,
		`Extension="png"`,
		`PartName="/word/document.xml"`,
		`PartName="/docProps/core.xml"`,
	} {
		if !strings.Contains(parts[PartContentTypes], want) {
			t.Errorf("%s 缺少 %s\n%s", PartContentTypes, want, parts[PartContentTypes])
		}
	}
	for _, want := range []string{
		RelOfficeDocument,
		RelCoreProperties,
		`Target="word/document.xml"`,
		`Target="docProps/core.xml"`,
	} {
		if !strings.Contains(parts[PartRootRels], want) {
			t.Errorf("%s 缺少 %s\n%s", PartRootRels, want, parts[PartRootRels])
		}
	}
}

// TestCorePropertiesAreOptional 校验未登记文档属性时不产出 core.xml，
// 也不声明对应的内容类型与包级关系。
func TestCorePropertiesAreOptional(t *testing.T) {
	var buf bytes.Buffer
	pkg := NewPackage(&buf)
	pkg.SetMainDocument("word/document.xml")
	if err := pkg.WriteContentTypes(); err != nil {
		t.Fatalf("写出内容类型失败: %v", err)
	}
	if err := pkg.WriteRootRels(); err != nil {
		t.Fatalf("写出包级关系失败: %v", err)
	}
	if err := pkg.Close(); err != nil {
		t.Fatalf("关闭包失败: %v", err)
	}

	_, parts := readPackage(t, buf.Bytes())
	if _, ok := parts[PartCoreProps]; ok {
		t.Errorf("未登记文档属性时不应写出 %s", PartCoreProps)
	}
	if strings.Contains(parts[PartContentTypes], corePropsPartName) {
		t.Errorf("%s 不应声明 %s", PartContentTypes, corePropsPartName)
	}
	if strings.Contains(parts[PartRootRels], RelCoreProperties) {
		t.Errorf("%s 不应包含文档属性关系", PartRootRels)
	}
}

// TestCorePropertiesTimestamps 校验时间戳写成 RFC 3339，并声明 dcterms 命名空间。
func TestCorePropertiesTimestamps(t *testing.T) {
	var buf bytes.Buffer
	pkg := NewPackage(&buf)
	pkg.SetMainDocument("ppt/presentation.xml")
	pkg.SetCoreProperties(CoreProperties{
		Title:    "标题",
		Created:  time.Date(2026, 12, 24, 8, 30, 0, 0, time.UTC),
		Modified: time.Date(2026, 12, 24, 9, 45, 0, 0, time.UTC),
	})
	if err := pkg.WriteContentTypes(); err != nil {
		t.Fatalf("写出内容类型失败: %v", err)
	}
	if err := pkg.WriteRootRels(); err != nil {
		t.Fatalf("写出包级关系失败: %v", err)
	}
	if err := pkg.WriteCoreProperties(); err != nil {
		t.Fatalf("写出文档属性失败: %v", err)
	}
	if err := pkg.Close(); err != nil {
		t.Fatalf("关闭包失败: %v", err)
	}

	_, parts := readPackage(t, buf.Bytes())
	core := parts[PartCoreProps]
	for _, want := range []string{
		`xmlns:dcterms="` + NamespaceDCTerms + `"`,
		`xmlns:xsi="` + NamespaceXSI + `"`,
		`<dc:title>标题</dc:title>`,
		`<dcterms:created xsi:type="dcterms:W3CDTF">2026-12-24T08:30:00Z</dcterms:created>`,
		`<dcterms:modified xsi:type="dcterms:W3CDTF">2026-12-24T09:45:00Z</dcterms:modified>`,
	} {
		if !strings.Contains(core, want) {
			t.Errorf("%s 缺少 %s\n%s", PartCoreProps, want, core)
		}
	}
}

// TestDuplicatePartIsRejected 校验同一部件名不能写入两次。
func TestDuplicatePartIsRejected(t *testing.T) {
	pkg := NewPackage(io.Discard)
	if err := pkg.WriteContentTypes(); err != nil {
		t.Fatalf("写出内容类型失败: %v", err)
	}
	if err := pkg.WriteContentTypes(); !errors.Is(err, errDuplicatePart) {
		t.Fatalf("重复写出 [Content_Types].xml 应失败，实际错误: %v", err)
	}
}

// TestCorePropertiesRequireContentTypesDeclaration 校验 WriteContentTypes 之后
// 才登记文档属性时，包级关系不会指向未声明的 core.xml，写出该部件会报错。
func TestCorePropertiesRequireContentTypesDeclaration(t *testing.T) {
	var buf bytes.Buffer
	pkg := NewPackage(&buf)
	pkg.SetMainDocument("word/document.xml")
	if err := pkg.WriteContentTypes(); err != nil {
		t.Fatalf("写出内容类型失败: %v", err)
	}
	pkg.SetCoreProperties(CoreProperties{Title: "标题"})
	if err := pkg.WriteRootRels(); err != nil {
		t.Fatalf("写出包级关系失败: %v", err)
	}
	if err := pkg.WriteCoreProperties(); !errors.Is(err, errCorePropertiesNotDeclared) {
		t.Fatalf("未声明内容类型时写出 core.xml 应失败，实际错误: %v", err)
	}
	if err := pkg.Close(); err != nil {
		t.Fatalf("关闭包失败: %v", err)
	}
	_, parts := readPackage(t, buf.Bytes())
	if strings.Contains(parts[PartContentTypes], corePropsPartName) {
		t.Errorf("%s 不应声明未登记的文档属性\n%s", PartContentTypes, parts[PartContentTypes])
	}
	if strings.Contains(parts[PartRootRels], RelCoreProperties) {
		t.Errorf("%s 不应包含未声明的文档属性关系\n%s", PartRootRels, parts[PartRootRels])
	}
}

// TestAddDefaultReplacesDuplicateExtension 校验重复登记同一扩展名时以后者为准，
// 避免 [Content_Types].xml 出现重复 Default。
func TestAddDefaultReplacesDuplicateExtension(t *testing.T) {
	var buf bytes.Buffer
	pkg := NewPackage(&buf)
	pkg.AddDefault("png", "image/png")
	pkg.AddDefault("png", "image/x-custom")
	if err := pkg.WriteContentTypes(); err != nil {
		t.Fatalf("写出内容类型失败: %v", err)
	}
	if err := pkg.Close(); err != nil {
		t.Fatalf("关闭包失败: %v", err)
	}
	_, parts := readPackage(t, buf.Bytes())
	contentTypes := parts[PartContentTypes]
	if got := strings.Count(contentTypes, `Extension="png"`); got != 1 {
		t.Errorf("png 的 Default 出现 %d 次，期望 1 次\n%s", got, contentTypes)
	}
	if !strings.Contains(contentTypes, `ContentType="image/x-custom"`) {
		t.Errorf("后登记的 png 内容类型未生效\n%s", contentTypes)
	}
}

// TestCreateRequiresContentTypes 校验 [Content_Types].xml 写出前不能写其它部件，
// 关闭后也不能再写。
func TestCreateRequiresContentTypes(t *testing.T) {
	pkg := NewPackage(io.Discard)
	if _, err := pkg.Create("word/document.xml"); !errors.Is(err, errContentTypesNotWritten) {
		t.Fatalf("内容类型写出前 Create 应失败，实际错误: %v", err)
	}
	if err := pkg.WriteContentTypes(); err != nil {
		t.Fatalf("写出内容类型失败: %v", err)
	}
	if _, err := pkg.Create("word/document.xml"); err != nil {
		t.Fatalf("内容类型写出后 Create 应成功: %v", err)
	}
	if err := pkg.Close(); err != nil {
		t.Fatalf("关闭包失败: %v", err)
	}
	if _, err := pkg.Create("word/other.xml"); !errors.Is(err, errPackageClosed) {
		t.Fatalf("关闭后 Create 应失败，实际错误: %v", err)
	}
	if err := pkg.WriteContentTypes(); !errors.Is(err, errPackageClosed) {
		t.Fatalf("关闭后 WriteContentTypes 应失败，实际错误: %v", err)
	}
}

// TestOutputIsReproducible 校验同样的输入产出字节相同的包。
func TestOutputIsReproducible(t *testing.T) {
	build := func() []byte {
		var buf bytes.Buffer
		pkg := NewPackage(&buf)
		pkg.SetMainDocument("word/document.xml")
		pkg.AddOverride("/word/document.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml")
		pkg.AddImageDefaults()
		pkg.SetCoreProperties(CoreProperties{Title: "标题"})
		if err := pkg.WriteContentTypes(); err != nil {
			t.Fatalf("写出内容类型失败: %v", err)
		}
		if err := pkg.WriteRootRels(); err != nil {
			t.Fatalf("写出包级关系失败: %v", err)
		}
		if err := pkg.WriteCoreProperties(); err != nil {
			t.Fatalf("写出文档属性失败: %v", err)
		}
		if err := pkg.Close(); err != nil {
			t.Fatalf("关闭包失败: %v", err)
		}
		return buf.Bytes()
	}
	if first, second := build(), build(); !bytes.Equal(first, second) {
		t.Error("同样输入产出了不同的 ZIP 字节，输出不可复现")
	}
}

// TestImageContentType 校验图片扩展名映射覆盖常见格式且拒绝未知格式。
func TestImageContentType(t *testing.T) {
	for _, extension := range []string{"png", "jpeg", "jpg", "gif", "bmp", "tif", "tiff", "emf", "wmf"} {
		if _, ok := ImageContentType(extension); !ok {
			t.Errorf("扩展名 %q 应识别为图片", extension)
		}
	}
	if _, ok := ImageContentType("svg"); ok {
		t.Error("扩展名 svg 不应识别为图片")
	}
}

// TestEMU 校验毫米到 EMU 的换算：25.4mm = 1 英寸 = 914400 EMU。
func TestEMU(t *testing.T) {
	if got := EMU(25.4); got != 914400 {
		t.Errorf("EMU(25.4) = %d，期望 914400", got)
	}
}

// readPackage 读出 ZIP 的部件顺序与内容。
func readPackage(t *testing.T, data []byte) ([]string, map[string]string) {
	t.Helper()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("产物不是合法 ZIP: %v", err)
	}
	names := make([]string, 0, len(reader.File))
	parts := make(map[string]string, len(reader.File))
	for _, file := range reader.File {
		names = append(names, file.Name)
		rc, err := file.Open()
		if err != nil {
			t.Fatalf("打开 %s 失败: %v", file.Name, err)
		}
		content, err := io.ReadAll(rc)
		if err != nil {
			_ = rc.Close()
			t.Fatalf("读取 %s 失败: %v", file.Name, err)
		}
		if err := rc.Close(); err != nil {
			t.Fatalf("关闭 %s 失败: %v", file.Name, err)
		}
		parts[file.Name] = string(content)
	}
	return names, parts
}
