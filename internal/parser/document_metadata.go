package parser

import (
	"log/slog"

	"github.com/zc310/ofd/pkg/spec"
)

// LoadCustomTags 按需读取自定义标签。
//
//nolint:nilnil // 未声明自定义标签时返回 nil,nil，表示该可选部件不存在。
func (p *Document) LoadCustomTags() (*spec.CustomTags, error) {
	p.metadataMu.Lock()
	defer p.metadataMu.Unlock()
	if p.customTagsLoaded {
		return p.customTags, p.customTagsErr
	}
	p.customTagsLoaded = true
	if p.customTagsPath == "" {
		return nil, nil
	}
	var value spec.CustomTags
	if err := p.FileCache.ReadXML(p.customTagsPath.String(), &value); err != nil {
		p.customTagsErr = err
		slog.Warn("读取自定义标签失败", "file", p.customTagsPath.String(), "error", err)
		return nil, err
	}
	p.customTags = &value
	return p.customTags, nil
}

// GetCustomTags 返回自定义标签，读取失败时返回 nil。
func (p *Document) GetCustomTags() *spec.CustomTags {
	value, _ := p.LoadCustomTags()
	return value
}

// LoadExtensions 按需读取扩展数据。
//
//nolint:nilnil // 未声明扩展数据时返回 nil,nil，表示该可选部件不存在。
func (p *Document) LoadExtensions() (*spec.Extensions, error) {
	p.metadataMu.Lock()
	defer p.metadataMu.Unlock()
	if p.extensionsLoaded {
		return p.extensions, p.extensionsErr
	}
	p.extensionsLoaded = true
	if p.extensionsPath == "" {
		return nil, nil
	}
	var value spec.Extensions
	if err := p.FileCache.ReadXML(p.extensionsPath.String(), &value); err != nil {
		p.extensionsErr = err
		slog.Warn("读取扩展数据失败", "file", p.extensionsPath.String(), "error", err)
		return nil, err
	}
	p.extensions = &value
	return p.extensions, nil
}

// GetExtensions 返回扩展数据，读取失败时返回 nil。
func (p *Document) GetExtensions() *spec.Extensions {
	value, _ := p.LoadExtensions()
	return value
}

// LoadAttachments 按需读取文档附件清单。
//
//nolint:nilnil // 未声明附件清单时返回 nil,nil，表示该可选部件不存在。
func (p *Document) LoadAttachments() (*spec.Attachments, error) {
	p.attachmentsMu.Lock()
	defer p.attachmentsMu.Unlock()
	if p.attachmentsLoaded {
		return p.attachments, p.attachmentsErr
	}
	p.attachmentsLoaded = true
	if p.attachmentsPath == "" {
		return nil, nil
	}
	var attachments spec.Attachments
	if err := p.FileCache.ReadXML(p.attachmentsPath.String(), &attachments); err != nil {
		p.attachmentsErr = err
		slog.Warn("读取附件清单失败", "file", p.attachmentsPath.String(), "error", err)
		return nil, err
	}
	p.attachments = &attachments
	return p.attachments, nil
}

// GetAttachments 返回附件清单，读取失败时返回 nil。
func (p *Document) GetAttachments() *spec.Attachments {
	value, _ := p.LoadAttachments()
	return value
}
