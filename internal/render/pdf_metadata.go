package render

import (
	"fmt"

	"github.com/zc310/ofd/pkg/spec"
)

// PDFDocumentDates 返回单个源文档体的 PDF 日期；没有唯一源文档时传 nil。
func PDFDocumentDates(document *Document) (string, string) {
	if document == nil || document.Document == nil {
		return "", ""
	}
	return pdfDocumentDate(document.DocInfo.CreationDate), pdfDocumentDate(document.DocInfo.ModDate)
}

// pdfDocumentDate 按 GB/T 33190—2016 §7.4 表4保留日精度。
// PDF 的 ISO 32000-1 §7.9.4 要求时区前的时间字段完整，零点仅用于保留显式时区。
func pdfDocumentDate(value *spec.DateTime) string {
	if value == nil || value.IsZero() {
		return ""
	}
	date := "D:" + value.Format("20060102")
	if !value.HasTimeZone() {
		return date
	}
	_, offset := value.Zone()
	if offset == 0 {
		return date + "000000Z"
	}
	sign := '+'
	if offset < 0 {
		sign = '-'
		offset = -offset
	}
	return fmt.Sprintf("%s000000%c%02d'%02d", date, sign, offset/3600, offset%3600/60)
}
