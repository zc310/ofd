package parser

import "testing"

func TestMetadataFieldsArePrivate(t *testing.T) {
	doc := &Document{}
	if doc.GetCustomTags() != nil || doc.GetExtensions() != nil || doc.GetVersion("missing") != nil {
		t.Fatal("未配置附属数据时应返回 nil")
	}
}

func TestAttachmentsLoadOnDemand(t *testing.T) {
	doc := &Document{attachmentsPath: "Attachments.xml"}
	if got := doc.GetAttachments(); got != nil {
		t.Fatalf("无文件缓存时附件返回 = %+v", got)
	}
}
