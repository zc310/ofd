package analyzer

import (
	"fmt"
	"io"
	"strings"
)

// RenderText 将分析报告输出为中文纯文本。
func RenderText(writer io.Writer, report Report) error {
	write := func(format string, values ...any) error {
		_, err := fmt.Fprintf(writer, format, values...)
		return err
	}
	if writer == nil {
		return fmt.Errorf("分析报告输出为空")
	}

	if err := write("OFD 分析报告\n状态：%s\n输入文件：%s\nOFD 版本：%s\n\n", reportStatusLabel(report.Status), report.Input.Path, report.OFD.Version); err != nil {
		return err
	}
	if err := writeDiagnosticSections(writer, report, false); err != nil {
		return err
	}
	if err := write("汇总：\n  文档体：%d  页面：%d（已解析 %d）  对象：%d\n  文字字符：%d  图片：%d  字体：%d  绘制参数：%d  颜色空间：%d\n  模板：%d  复合图元：%d  图案：%d\n  附件：%d  注解：%d  签名：%d\n\n", report.Summary.DocumentBodies, report.Summary.Pages, report.Summary.ParsedPages, report.Summary.Objects, report.Summary.TextCharacters, report.Summary.Images, report.Summary.Fonts, report.Summary.DrawParams, report.Summary.ColorSpaces, report.Summary.Templates, report.Summary.Composites, report.Summary.Patterns, report.Summary.Attachments, report.Summary.Annotations, report.Summary.Signatures); err != nil {
		return err
	}
	if err := writePackageTreeText(writer, report); err != nil {
		return err
	}
	if err := writePackageSummaryText(writer, report); err != nil {
		return err
	}
	if err := writeResourceText(writer, "", report.Resources); err != nil {
		return err
	}
	if err := writeResourceText(writer, "图片", report.Images); err != nil {
		return err
	}
	if err := writeFontResourceText(writer, report.Fonts); err != nil {
		return err
	}
	if err := writeDrawParamResourceText(writer, report.DrawParams); err != nil {
		return err
	}
	if err := writeResourceText(writer, "颜色空间", report.ColorSpaces); err != nil {
		return err
	}
	if err := writeResourceText(writer, "模板", report.Templates); err != nil {
		return err
	}
	if err := writeResourceText(writer, "复合图元", report.Composites); err != nil {
		return err
	}
	if err := writeResourceText(writer, "图案", report.Patterns); err != nil {
		return err
	}
	if err := writeFontsText(writer, report); err != nil {
		return err
	}
	if err := writeDocumentsText(writer, report); err != nil {
		return err
	}
	if err := writePagesText(writer, report); err != nil {
		return err
	}
	if err := writeAttachmentsText(writer, report); err != nil {
		return err
	}
	if err := writeAnnotationsText(writer, report); err != nil {
		return err
	}
	if err := writeSignaturesText(writer, report); err != nil {
		return err
	}
	if err := writeReferencesText(writer, "文件引用", report.FileReferences); err != nil {
		return err
	}
	if err := writeReferencesText(writer, "ID 引用", report.IDReferences); err != nil {
		return err
	}
	if len(report.Warnings) > 0 {
		if err := write("警告：\n"); err != nil {
			return err
		}
		for _, warning := range report.Warnings {
			if err := write("  - %s\n", warning); err != nil {
				return err
			}
		}
	}
	if len(report.Errors) > 0 {
		if err := write("错误：\n"); err != nil {
			return err
		}
		for _, reportError := range report.Errors {
			if err := write("  - %s\n", reportError); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeResourceText(writer io.Writer, name string, summary ResourceSummary) error {
	if name == "" {
		name = "资源"
	}
	if name == "模板" || name == "复合图元" || name == "图案" {
		_, err := fmt.Fprintf(writer, "%s：定义数 %d，引用次数 %d，唯一引用 %d，无法解析引用 %d\n", name, summary.Declared, summary.References, summary.UniqueUsed, summary.Unresolved)
		return err
	}
	_, err := fmt.Fprintf(writer, "%s：文件 %d，声明 %d，使用 %d，唯一使用 %d，未解析 %d，缺失文件 %d，未使用 %d\n", name, summary.Files, summary.Declared, summary.Used, summary.UniqueUsed, summary.Unresolved, summary.MissingFiles, summary.Unused)
	return err
}

func writeFontResourceText(writer io.Writer, summary FontResourceSummary) error {
	_, err := fmt.Fprintf(writer, "字体：文件 %d，声明 %d，被引用 %d，嵌入 %d，未解析 %d，缺失文件 %d，未使用 %d\n", summary.Files, summary.Declared, summary.UniqueUsed, summary.Embedded, summary.Unresolved, summary.MissingFiles, summary.Unused)
	return err
}

func writeDrawParamResourceText(writer io.Writer, summary DrawParamResourceSummary) error {
	_, err := fmt.Fprintf(writer, "绘制参数：文件 %d，定义数 %d，引用次数 %d，唯一引用 %d，无法解析引用 %d，继承循环 %d，缺失文件 %d，未使用 %d\n", summary.Files, summary.Declared, summary.References, summary.UniqueUsed, summary.Unresolved, summary.InheritanceCycles, summary.MissingFiles, summary.Unused)
	return err
}

func writeDefinitionResourceText(writer io.Writer, name string, summary ResourceSummary) error {
	_, err := fmt.Fprintf(writer, "%s：定义数 %d，引用次数 %d，唯一引用 %d，无法解析引用 %d\n", name, summary.Declared, summary.References, summary.UniqueUsed, summary.Unresolved)
	return err
}

func writeFontsText(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "字体明细：\n"); err != nil {
		return err
	}
	for _, resource := range report.ResourceDetails {
		if resource.Kind != "font" {
			continue
		}
		if _, err := fmt.Fprintf(writer, "  文档体 %d，ID %d，名称 %s，族名 %s，字符集 %s，文件 %s，嵌入 %s，样式 %s，使用 %d\n", resource.DocumentIndex, resource.ID, nonEmptyLabel(resource.FontName), nonEmptyLabel(resource.FamilyName), fontCharsetLabel(resource), nonEmptyLabel(resource.Path), yesNoLabel(resource.Embedded), fontStyleLabel(resource), resource.Used); err != nil {
			return err
		}
	}
	return nil
}

func writeDocumentsText(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "\n文档体：\n"); err != nil {
		return err
	}
	for _, document := range report.Documents {
		if _, err := fmt.Fprintf(writer, "  [%d] %s，页面 %d/%d，资源文件 %d，根文件 %s\n", document.Index, firstNonEmpty(document.Title, document.DocID), document.ParsedPages, document.DeclaredPages, document.ResourceFiles, document.DocRoot); err != nil {
			return err
		}
	}
	return nil
}

func writePagesText(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "页面：\n"); err != nil {
		return err
	}
	for _, page := range report.Pages {
		if _, err := fmt.Fprintf(writer, "  [%d] 文档体 %d 第 %d 页，ID %d，尺寸 %.2fx%.2f %s，对象 %d，文字 %d\n", page.PageNumber, page.DocumentIndex, page.DocumentPage, page.ID, page.Size.Width, page.Size.Height, orientationLabel(page.Size.Orientation), page.Objects.Total, page.Text.UnicodeCodePoints); err != nil {
			return err
		}
	}
	return nil
}

func writeAttachmentsText(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "附件：\n"); err != nil {
		return err
	}
	for _, attachment := range report.Attachments {
		if _, err := fmt.Fprintf(writer, "  [%d] %s (%s)，路径 %s，存在 %s，%s\n", attachment.DocumentIndex, attachment.Name, attachment.ID, attachment.Path, yesNoLabel(attachment.Exists), attachmentSizeLabel(attachment)); err != nil {
			return err
		}
	}
	return nil
}

func writeAnnotationsText(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "注解：\n"); err != nil {
		return err
	}
	for _, annotation := range report.Annotations {
		if _, err := fmt.Fprintf(writer, "  [%d] 文档体 %d 页面 %d，ID %s，类型 %s，外观对象 %d\n", annotation.PageID, annotation.DocumentIndex, annotation.PageID, annotation.ID, annotation.Type, annotation.Objects.Total); err != nil {
			return err
		}
	}
	return nil
}

func writeSignaturesText(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "签名：\n"); err != nil {
		return err
	}
	for _, signature := range report.Signatures {
		if _, err := fmt.Fprintf(writer, "  [%d] 文档体 %d，ID %s，路径 %s，引用 %d，盖章 %d\n", signature.DocumentIndex, signature.DocumentIndex, signature.ID, signature.Path, signature.ReferenceCount, signature.StampCount); err != nil {
			return err
		}
		if signature.DigestChecked {
			if _, err := fmt.Fprintf(writer, "    摘要：%s，算法 %s，引用通过 %s，DataHash %s\n", yesNoLabel(signature.DigestValid), signature.DigestMethod, digestMatchLabel(signature.DigestReferences), dataHashMatchLabel(signature.DataHash)); err != nil {
				return err
			}
		}
		if signature.SealInfo != nil {
			if _, err := fmt.Fprintf(writer, "    印章：ID %s，名称 %s，有效期 %s 至 %s，图片 %s\n", signature.SealInfo.ID, signature.SealInfo.Name, signature.SealInfo.ValidFrom, signature.SealInfo.ValidTo, signature.SealInfo.PictureType); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(writer, "    签名算法：内部 %s（%s），外层 %s（%s）\n", signature.SealSignatureAlgorithm, componentSignatureFormat(signature.SealVerification), signature.OuterSignatureAlgorithm, componentSignatureFormat(signature.OuterVerification)); err != nil {
				return err
			}
		}
		if signature.VerificationChecked {
			if signature.Validation != nil {
				if _, err := fmt.Fprintf(writer, "    完整验证：%s\n", signatureValidationLabel(signature)); err != nil {
					return err
				}
				for _, check := range signature.Validation.Checks {
					if check.Status == "invalid" || check.Status == "incomplete" {
						if _, err := fmt.Fprintf(writer, "      %s [%s]：%s\n", check.Code, check.Status, check.Message); err != nil {
							return err
						}
					}
				}
			}
			if _, err := fmt.Fprintf(writer, "    密码学验证：%s，内部签名 %s，外层签名 %s，证书信任 %s，验证时间 %s\n", yesNoLabel(signature.VerificationValid), componentVerificationLabel(signature.SealVerification), componentVerificationLabel(signature.OuterVerification), trustVerificationLabel(signature), signature.VerificationTime); err != nil {
				return err
			}
			if signature.RevocationChecked {
				if _, err := fmt.Fprintf(writer, "    吊销校验：%s，内部证书 %s，外层证书 %s\n", yesNoLabel(signature.RevocationValid), componentRevocationLabel(signature.SealVerification), componentRevocationLabel(signature.OuterVerification)); err != nil {
					return err
				}
			}
			if signature.VerificationError != "" {
				if _, err := fmt.Fprintf(writer, "    验证错误：%s\n", signature.VerificationError); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func writeReferencesText(writer io.Writer, name string, references []ReferenceEdge) error {
	if _, err := fmt.Fprintf(writer, "%s：\n", name); err != nil {
		return err
	}
	for _, reference := range references {
		if _, err := fmt.Fprintf(writer, "  %s -> %s (%s，存在 %s，次数 %d)\n", reference.From, reference.To, reference.Type, yesNoLabel(reference.Exists), reference.Count); err != nil {
			return err
		}
	}
	return nil
}

// RenderMarkdown 将分析报告输出为中文 Markdown。
func RenderMarkdown(writer io.Writer, report Report) error {
	if writer == nil {
		return fmt.Errorf("分析报告输出为空")
	}
	write := func(format string, values ...any) error {
		_, err := fmt.Fprintf(writer, format, values...)
		return err
	}
	if err := write("# OFD 分析报告\n\n- 状态：**%s**\n- 输入文件：`%s`\n- OFD 版本：`%s`\n\n## 汇总\n\n| 指标 | 数值 |\n| --- | ---: |\n| 文档体 | %d |\n| 页面 | %d（已解析 %d） |\n| 对象 | %d |\n| 文字字符 | %d |\n| 图片 | %d |\n| 字体 | %d |\n| 绘制参数 | %d |\n| 颜色空间 | %d |\n| 附件 | %d |\n| 注解 | %d |\n| 签名 | %d |\n\n", reportStatusLabel(report.Status), escapeMarkdown(report.Input.Path), escapeMarkdown(report.OFD.Version), report.Summary.DocumentBodies, report.Summary.Pages, report.Summary.ParsedPages, report.Summary.Objects, report.Summary.TextCharacters, report.Summary.Images, report.Summary.Fonts, report.Summary.DrawParams, report.Summary.ColorSpaces, report.Summary.Attachments, report.Summary.Annotations, report.Summary.Signatures); err != nil {
		return err
	}
	if err := writeDiagnosticSections(writer, report, true); err != nil {
		return err
	}
	if err := writePackageTreeMarkdown(writer, report); err != nil {
		return err
	}
	if err := writePackageSummaryMarkdown(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownResources(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownDrawParamSummary(writer, report.DrawParams); err != nil {
		return err
	}
	if err := writeMarkdownFontSummary(writer, report.Fonts); err != nil {
		return err
	}
	if err := writeMarkdownDefinitionSummary(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownFonts(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownDocuments(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownPages(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownAttachments(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownAnnotations(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownSignatures(writer, report); err != nil {
		return err
	}
	if err := writeMarkdownReferences(writer, "文件引用", report.FileReferences); err != nil {
		return err
	}
	if err := writeMarkdownReferences(writer, "ID 引用", report.IDReferences); err != nil {
		return err
	}
	if len(report.Warnings) > 0 {
		if err := write("## 警告\n\n"); err != nil {
			return err
		}
		for _, warning := range report.Warnings {
			if err := write("- %s\n", escapeMarkdown(warning)); err != nil {
				return err
			}
		}
	}
	if len(report.Errors) > 0 {
		if err := write("\n## 错误\n\n"); err != nil {
			return err
		}
		for _, reportError := range report.Errors {
			if err := write("- %s\n", escapeMarkdown(reportError)); err != nil {
				return err
			}
		}
	}
	return nil
}

func writePackageTreeText(writer io.Writer, report Report) error {
	if report.Package.Tree == nil {
		return nil
	}
	if _, err := io.WriteString(writer, "OFD 包目录结构：\n"); err != nil {
		return err
	}
	for _, line := range packageTreeLines(*report.Package.Tree) {
		if _, err := fmt.Fprintf(writer, "  %s\n", line); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writePackageSummaryText(writer io.Writer, report Report) error {
	_, err := fmt.Fprintf(writer, "OFD 包：条目 %d，目录 %d，文件 %d，XML 文件 %d，压缩后 %s，解压后 %s\n\n", report.Package.Entries, report.Package.Directories, report.Package.Files, report.Package.XMLFiles, formatPackageSize(report.Package.CompressedBytes), formatPackageSize(report.Package.UncompressedBytes))
	return err
}

func writePackageTreeMarkdown(writer io.Writer, report Report) error {
	if report.Package.Tree == nil {
		return nil
	}
	if _, err := io.WriteString(writer, "## OFD 包目录结构\n\n```text\n"); err != nil {
		return err
	}
	for _, line := range packageTreeLines(*report.Package.Tree) {
		if _, err := fmt.Fprintf(writer, "%s\n", line); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "```\n\n")
	return err
}

func writePackageSummaryMarkdown(writer io.Writer, report Report) error {
	_, err := fmt.Fprintf(writer, "## OFD 包\n\n| 条目 | 目录 | 文件 | XML 文件 | 压缩后大小 | 解压后大小 |\n| ---: | ---: | ---: | ---: | ---: | ---: |\n| %d | %d | %d | %d | %s | %s |\n\n", report.Package.Entries, report.Package.Directories, report.Package.Files, report.Package.XMLFiles, formatPackageSize(report.Package.CompressedBytes), formatPackageSize(report.Package.UncompressedBytes))
	return err
}

func packageTreeLines(tree PackageTree) []string {
	lines := []string{tree.Name}
	for index, child := range tree.Children {
		last := index == len(tree.Children)-1
		appendPackageTreeLines(&lines, child, "", last)
	}
	return lines
}

func appendPackageTreeLines(lines *[]string, tree PackageTree, prefix string, last bool) {
	branch := "├── "
	nextPrefix := prefix + "│   "
	if last {
		branch = "└── "
		nextPrefix = prefix + "    "
	}
	*lines = append(*lines, prefix+branch+packageTreeLabel(tree))
	for index, child := range tree.Children {
		appendPackageTreeLines(lines, child, nextPrefix, index == len(tree.Children)-1)
	}
}

func packageTreeLabel(tree PackageTree) string {
	name := tree.Name
	if tree.Kind == "directory" {
		name += "/"
		return name
	}
	return name + " " + packageTreeDetails(tree)
}

func packageTreeDetails(tree PackageTree) string {
	labels := make([]string, 0, 3)
	if tree.MediaType != "" {
		labels = append(labels, tree.MediaType)
	}
	labels = append(labels, formatPackageSize(tree.Size))
	if tree.Duplicate {
		labels = append(labels, "重复条目")
	}
	return "[" + strings.Join(labels, "，") + "]"
}

func formatPackageSize(size uint64) string {
	value := float64(size)
	for _, suffix := range []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"} {
		if value < 1024 || suffix == "PiB" {
			if suffix == "B" {
				return fmt.Sprintf("%d B", size)
			}
			return fmt.Sprintf("%.2f %s", value, suffix)
		}
		value /= 1024
	}
	return fmt.Sprintf("%.2f PiB", value)
}

func writeMarkdownResources(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 资源\n\n| 类型 | 文件 | 声明 | 使用 | 唯一使用 | 未解析 | 缺失文件 | 未使用 |\n| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n"); err != nil {
		return err
	}
	rows := []struct {
		name    string
		summary ResourceSummary
	}{
		{"全部", report.Resources},
		{"图片", report.Images},
		{"字体", report.Fonts.ResourceSummary},
		{"绘制参数", report.DrawParams.ResourceSummary},
		{"颜色空间", report.ColorSpaces},
		{"模板", report.Templates},
		{"复合图元", report.Composites},
		{"图案", report.Patterns},
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(writer, "| %s | %d | %d | %d | %d | %d | %d | %d |\n", row.name, row.summary.Files, row.summary.Declared, row.summary.Used, row.summary.UniqueUsed, row.summary.Unresolved, row.summary.MissingFiles, row.summary.Unused); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writeMarkdownDrawParamSummary(writer io.Writer, summary DrawParamResourceSummary) error {
	if _, err := io.WriteString(writer, "## 绘制参数统计\n\n| 定义数 | 引用次数 | 无法解析引用 | 继承循环 |\n| ---: | ---: | ---: | ---: |\n"); err != nil {
		return err
	}
	_, err := fmt.Fprintf(writer, "| %d | %d | %d | %d |\n\n", summary.Declared, summary.References, summary.Unresolved, summary.InheritanceCycles)
	return err
}

func writeMarkdownDefinitionSummary(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 定义资源统计\n\n| 类型 | 定义数 | 引用次数 | 唯一引用 | 无法解析引用 |\n| --- | ---: | ---: | ---: | ---: |\n"); err != nil {
		return err
	}
	rows := []struct {
		name    string
		summary ResourceSummary
	}{
		{"模板", report.Templates},
		{"复合图元", report.Composites},
		{"图案", report.Patterns},
	}
	for _, row := range rows {
		if _, err := fmt.Fprintf(writer, "| %s | %d | %d | %d | %d |\n", row.name, row.summary.Declared, row.summary.References, row.summary.UniqueUsed, row.summary.Unresolved); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writeMarkdownFontSummary(writer io.Writer, summary FontResourceSummary) error {
	if _, err := io.WriteString(writer, "## 字体统计\n\n| 声明字体 | 被引用字体 | 嵌入字体 |\n| ---: | ---: | ---: |\n"); err != nil {
		return err
	}
	_, err := fmt.Fprintf(writer, "| %d | %d | %d |\n\n", summary.Declared, summary.UniqueUsed, summary.Embedded)
	return err
}

func writeMarkdownFonts(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 字体明细\n\n| 文档体 | ID | 字体名称 | 字族名称 | 字符集 | 字体文件 | 嵌入 | 样式 | 使用次数 |\n| ---: | ---: | --- | --- | --- | --- | --- | --- | ---: |\n"); err != nil {
		return err
	}
	for _, resource := range report.ResourceDetails {
		if resource.Kind != "font" {
			continue
		}
		if _, err := fmt.Fprintf(writer, "| %d | %d | %s | %s | %s | `%s` | %s | %s | %d |\n", resource.DocumentIndex, resource.ID, escapeMarkdown(nonEmptyLabel(resource.FontName)), escapeMarkdown(nonEmptyLabel(resource.FamilyName)), escapeMarkdown(fontCharsetLabel(resource)), escapeMarkdown(nonEmptyLabel(resource.Path)), yesNoLabel(resource.Embedded), escapeMarkdown(fontStyleLabel(resource)), resource.Used); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writeMarkdownDocuments(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 文档体\n\n| 索引 | 标识 | 页面 | 资源文件 | 根文件 |\n| ---: | --- | ---: | ---: | --- |\n"); err != nil {
		return err
	}
	for _, document := range report.Documents {
		if _, err := fmt.Fprintf(writer, "| %d | `%s` | %d/%d | %d | `%s` |\n", document.Index, escapeMarkdown(firstNonEmpty(document.Title, document.DocID)), document.ParsedPages, document.DeclaredPages, document.ResourceFiles, escapeMarkdown(document.DocRoot)); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writeMarkdownPages(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 页面\n\n| 全局页码 | 文档体 | 文档页码 | ID | 宽度 | 高度 | 单位 | 方向 | 对象 | 文字字符 |\n| ---: | ---: | ---: | ---: | ---: | ---: | --- | --- | ---: | ---: |\n"); err != nil {
		return err
	}
	for _, page := range report.Pages {
		if _, err := fmt.Fprintf(writer, "| %d | %d | %d | %d | %.2f | %.2f | %s | %s | %d | %d |\n", page.PageNumber, page.DocumentIndex, page.DocumentPage, page.ID, page.Size.Width, page.Size.Height, page.Size.Unit, orientationLabel(page.Size.Orientation), page.Objects.Total, page.Text.UnicodeCodePoints); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writeMarkdownAttachments(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 附件\n\n| 文档体 | ID | 名称 | 路径 | 存在 | 大小检查 |\n| ---: | --- | --- | --- | --- | --- |\n"); err != nil {
		return err
	}
	for _, attachment := range report.Attachments {
		if _, err := fmt.Fprintf(writer, "| %d | `%s` | %s | `%s` | %s | %s |\n", attachment.DocumentIndex, escapeMarkdown(attachment.ID), escapeMarkdown(attachment.Name), escapeMarkdown(attachment.Path), yesNoLabel(attachment.Exists), escapeMarkdown(attachmentSizeLabel(attachment))); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writeMarkdownAnnotations(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 注解\n\n| 文档体 | 页面 ID | 注解 ID | 类型 | 外观 | 对象 |\n| ---: | ---: | --- | --- | --- | ---: |\n"); err != nil {
		return err
	}
	for _, annotation := range report.Annotations {
		if _, err := fmt.Fprintf(writer, "| %d | %d | `%s` | %s | %s | %d |\n", annotation.DocumentIndex, annotation.PageID, escapeMarkdown(annotation.ID), escapeMarkdown(annotation.Type), yesNoLabel(annotation.HasAppearance), annotation.Objects.Total); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func writeMarkdownSignatures(writer io.Writer, report Report) error {
	if _, err := io.WriteString(writer, "## 签名\n\n| 文档体 | ID | 路径 | 印章 ID | 印章名称 | 引用 | 盖章 | 摘要 | 算法 | DataHash | 密码学验证 | 内部签名 | 外层签名 | 证书信任 | 吊销校验 | 完整验证 |\n| ---: | --- | --- | --- | --- | ---: | ---: | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n"); err != nil {
		return err
	}
	for _, signature := range report.Signatures {
		sealID, sealName := "", ""
		if signature.SealInfo != nil {
			sealID, sealName = signature.SealInfo.ID, signature.SealInfo.Name
		}
		if _, err := fmt.Fprintf(writer, "| %d | `%s` | `%s` | `%s` | `%s` | %d | %d | %s | `%s` | %s | %s | %s | %s | %s | %s | %s |\n", signature.DocumentIndex, escapeMarkdown(signature.ID), escapeMarkdown(signature.Path), escapeMarkdown(sealID), escapeMarkdown(sealName), signature.ReferenceCount, signature.StampCount, digestCheckedLabel(signature), escapeMarkdown(signature.DigestMethod), dataHashMatchLabel(signature.DataHash), verificationCheckedLabel(signature), componentVerificationLabel(signature.SealVerification), componentVerificationLabel(signature.OuterVerification), trustVerificationLabel(signature), revocationVerificationLabel(signature), signatureValidationLabel(signature)); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func signatureValidationLabel(signature SignatureInfo) string {
	if signature.Validation == nil {
		return "未执行"
	}
	switch signature.Validation.Status {
	case "valid":
		return "通过"
	case "invalid":
		return "失败"
	default:
		return "未完成"
	}
}

func componentVerificationLabel(value *SignatureComponentInfo) string {
	if value == nil {
		return "未校验"
	}
	return yesNoLabel(value.Valid)
}

func componentSignatureFormat(value *SignatureComponentInfo) string {
	if value == nil || value.SignatureFormat == "" {
		return "未知格式"
	}
	return value.SignatureFormat
}

func verificationCheckedLabel(signature SignatureInfo) string {
	if !signature.VerificationChecked {
		return "未校验"
	}
	return yesNoLabel(signature.VerificationValid)
}

func trustVerificationLabel(signature SignatureInfo) string {
	if !signature.TrustChecked {
		return "未校验"
	}
	return yesNoLabel(signature.Trusted)
}

func revocationVerificationLabel(signature SignatureInfo) string {
	if !signature.RevocationChecked {
		return "未校验"
	}
	return yesNoLabel(signature.RevocationValid)
}

func componentRevocationLabel(value *SignatureComponentInfo) string {
	if value == nil || !value.RevocationChecked {
		return "未校验"
	}
	if value.RevocationStatus == "" {
		return "未知"
	}
	return value.RevocationStatus
}

func digestCheckedLabel(signature SignatureInfo) string {
	if !signature.DigestChecked {
		return "未校验"
	}
	return yesNoLabel(signature.DigestValid)
}

func digestMatchLabel(references []SignatureDigestInfo) string {
	if len(references) == 0 {
		return "无引用"
	}
	for _, reference := range references {
		if !reference.Match {
			return "否"
		}
	}
	return "是"
}

func dataHashMatchLabel(value *SignatureDataHashInfo) string {
	if value == nil {
		return "不适用"
	}
	return yesNoLabel(value.Match)
}

func writeMarkdownReferences(writer io.Writer, name string, references []ReferenceEdge) error {
	if _, err := fmt.Fprintf(writer, "## %s\n\n| 来源 | 目标 | 类型 | 存在 | 次数 |\n| --- | --- | --- | --- | ---: |\n", name); err != nil {
		return err
	}
	for _, reference := range references {
		if _, err := fmt.Fprintf(writer, "| `%s` | `%s` | `%s` | %s | %d |\n", escapeMarkdown(reference.From), escapeMarkdown(reference.To), escapeMarkdown(reference.Type), yesNoLabel(reference.Exists), reference.Count); err != nil {
			return err
		}
	}
	_, err := io.WriteString(writer, "\n")
	return err
}

func yesNoLabel(value bool) string {
	if value {
		return "是"
	}
	return "否"
}

func nonEmptyLabel(value string) string {
	if strings.TrimSpace(value) == "" {
		return "未指定"
	}
	return value
}

// GB/T 33190—2016 附录 A 的 CT_Font 定义（印刷页 104）规定 Charset 默认为 unicode。
// 仅在展示层补默认值，JSON 保留原始声明，显式值不作改写。
func fontCharsetLabel(resource ResourceInfo) string {
	if resource.Charset == "" {
		return "unicode（默认）"
	}
	return resource.Charset
}

func fontStyleLabel(resource ResourceInfo) string {
	styles := make([]string, 0, 4)
	if resource.Bold {
		styles = append(styles, "粗体")
	}
	if resource.Italic {
		styles = append(styles, "斜体")
	}
	if resource.Serif {
		styles = append(styles, "衬线")
	}
	if resource.FixedWidth {
		styles = append(styles, "等宽")
	}
	if len(styles) == 0 {
		return "常规"
	}
	return strings.Join(styles, "、")
}

func orientationLabel(value string) string {
	switch value {
	case "portrait":
		return "纵向"
	case "landscape":
		return "横向"
	case "square":
		return "方形"
	default:
		return value
	}
}

func reportStatusLabel(status Status) string {
	switch status {
	case StatusComplete:
		return "完成"
	case StatusPartial:
		return "部分完成"
	case StatusFailed:
		return "失败"
	default:
		return string(status)
	}
}

func firstNonEmpty(value *string, fallback string) string {
	if value != nil && strings.TrimSpace(*value) != "" {
		return *value
	}
	return fallback
}

func escapeMarkdown(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "`", "\\`")
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}
