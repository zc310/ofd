package external_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/zc310/ofd/pkg/converter/import/external"
)

func TestExternalPDFRouteMatchesTheOriginalExtension(t *testing.T) {
	config, err := external.ParseConfig(strings.NewReader(`
providers:
  document:
    command: convert-document
    args: ['{input}', '{output}']
routes:
  .EPUB: document
  .docx: document
`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := config.Extensions(), []string{".docx", ".epub"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Extensions() = %v，期望 %v", got, want)
	}
	extensions := config.Extensions()
	extensions[0] = ".changed"
	if !config.HasRoute("docx", "", "pdf") {
		t.Fatal("修改扩展名快照不应改变路由")
	}
	for _, test := range []struct {
		from, filename, to string
		match              bool
	}{
		{filename: "book.EpUb", to: "pdf", match: true},
		{from: " .EPUB ", filename: "book.bin", to: "ofd", match: true},
		{from: "pdf", filename: "book.epub", to: "ofd"},
		{filename: "document.docm", to: "ofd"},
		{filename: "document.docx", to: "txt"},
	} {
		if match := config.Route(test.from, test.filename, test.to) != nil; match != test.match {
			t.Errorf("Route(%q, %q, %q) 匹配 = %t，期望 %t", test.from, test.filename, test.to, match, test.match)
		}
	}
}

func ExampleConfig_Extensions() {
	config, err := external.ParseConfig(strings.NewReader(`
providers:
  calibre:
    command: ebook-convert
    args: ['{input}', '{output}']
routes:
  .mobi: calibre
  .epub: calibre
`))
	if err != nil {
		panic(err)
	}
	fmt.Println(config.Extensions())
	// Output: [.epub .mobi]
}

func TestExternalPDFConfigRejectsInvalidSettings(t *testing.T) {
	const command = `
providers:
  document:
    command: convert-document
    args: ['{input}', '{output}']
`
	for _, test := range []struct {
		name, document, want string
	}{
		{"未知后端", command + "routes: {.epub: missing}", "未定义的后端"},
		{"重复扩展名", command + "routes: {.epub: document, .EPUB: document}", "重复的扩展名"},
		{"复合扩展名", command + "routes: {.epub.zip: document}", "无效的扩展名"},
		{"保留 OFD", command + "routes: {.OFD: document}", "内置格式"},
		{"保留 PDF", command + "routes: {.PDF: document}", "内置格式"},
		{"多个文档", command + "routes: {.epub: document}\n---\n{}", "只能包含一个"},
		{"未知配置", command + "routes: {.epub: document}\nextra: true", "extra"},
		{"后端未知字段", command + "    max_concurency: 1\nroutes: {.epub: document}", "max_concurency"},
		{"负并发数", command + "    max_concurrency: -1\nroutes: {.epub: document}", "不能为负数"},
		{"缺少输出占位符", strings.ReplaceAll(command, ", '{output}'", "") + "routes: {.epub: document}", "{output}"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := external.ParseConfig(strings.NewReader(test.document))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("配置错误 = %v，期望包含 %q", err, test.want)
			}
		})
	}
}

func ExampleParseConfig() {
	config, err := external.ParseConfig(strings.NewReader(`
providers:
  calibre:
    command: ebook-convert
    args: ['{input}', '{output}']
routes:
  .epub: calibre
`))
	if err != nil {
		panic(err)
	}
	fmt.Println(config.Route("", "book.EPUB", "ofd") != nil)
	// Output: true
}
