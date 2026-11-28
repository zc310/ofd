package models

import (
	"encoding/xml"
	"testing"
)

// BlendMode 是厂商扩展；快速解析和标准库解码应保留相同的原始声明。
func TestImageBlendModeMatchesEncodingXML(t *testing.T) {
	data := []byte(`<Page><Content><Layer ID="1"><ImageObject ID="2" Boundary="0 0 30 20" ResourceID="3" BlendMode="Darken"/></Layer></Content></Page>`)
	var decoded PageContent
	if err := xml.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	fast, err := ParsePageContentXML(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []*PageContent{&decoded, fast} {
		if got := page.Content.Layer[0].Items[0].Image.BlendMode; got != "Darken" {
			t.Fatalf("图像混合模式丢失：%q", got)
		}
	}
}

// 文字混合扩展和对象透明度均需由两种解析器保留。
func TestTextBlendModeAndAlphaMatchEncodingXML(t *testing.T) {
	data := []byte(`<Page><Content><Layer ID="1"><TextObject ID="6955" Boundary="0 0 30 20" Font="3" Size="4" BlendMode="Darken" Alpha="127"><TextCode>下载次数：1</TextCode></TextObject></Layer></Content></Page>`)
	var decoded PageContent
	if err := xml.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	fast, err := ParsePageContentXML(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []*PageContent{&decoded, fast} {
		text := page.Content.Layer[0].Items[0].Text
		if text.BlendMode != "Darken" || text.Alpha == nil || *text.Alpha != 127 || len(text.TextCode) != 1 || text.TextCode[0].Value != "下载次数：1" {
			t.Fatalf("文字或透明度丢失：%+v", text)
		}
	}
}
