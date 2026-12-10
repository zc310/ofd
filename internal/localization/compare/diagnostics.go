package comparelocalization

import "strings"

// Diagnostic 仅翻译引擎自带的说明，未知诊断和底层错误原样保留。
// 调用方只用于诊断字段，不能用于文档文字、路径或 XML 内容。
func Diagnostic(locale, text string) string {
	for _, id := range []string{
		"fontNotCollected", "fontCommandFailed", "fontInvalidList", "fontCatalogNote",
		"fontWindowsNote", "fontWindowsFailed", "fontMacNote", "fontMacFailed",
		"xmlAnalysisUnavailable", "xmlSourceTooLarge", "xmlOneSideOnly", "xmlAnalysisTooLarge",
		"visualCoverage", "visualStructureCoverage",
		"imageDocumentOptionsError",
		"regionPixelsError", "regionDensityError",
	} {
		if text == Text("zh-Hans", id) {
			return Text(locale, id)
		}
	}
	if version, ok := strings.CutPrefix(text, "OFD 内置 canvas v"); ok {
		return Text(locale, "ofdRenderer", "version", version)
	}
	if detail, ok := strings.CutPrefix(text, "XML 结构分析失败: "); ok {
		return Text(locale, "xmlAnalysisFailed", "error", detail)
	}
	if detail, ok := strings.CutPrefix(text, "XML 对照不可用："); ok {
		if detail, ok = strings.CutSuffix(detail, "；字段差异仍可查看。"); ok {
			return Text(locale, "xmlViewFailed", "error", detail)
		}
	}
	return text
}
