package pdf

import (
	"math"

	"github.com/zc310/ofd/internal/thirdparty/canvas"
)

// WithStamp 将页面毫米坐标中的外观保存为独立印章注释。
// ISO 32000-1 §12.5.5、§12.5.6.12：外观使用 Form XObject，
// BBox 映射到默认用户空间的 Rect；不设隔离组，使叠底仍能看到正文。
func (r *PDF) WithStamp(bounds canvas.Rect, draw func() string) {
	if bounds.W() <= 0 || bounds.H() <= 0 {
		return
	}
	for _, value := range []float64{bounds.X0, bounds.Y0, bounds.X1, bounds.Y1} {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return
		}
	}
	page := r.w
	appearance := page.pdf.newContentWriter(r.width, r.height)
	// 外观使用独立绘制状态，显式建立内容写入器所假定的默认值。
	appearance.WriteString(" 0 g 0 G 1 w 0 J 0 j 10 M [] 0 d BT 0 Tc 0 Tr ET")
	appearance.alpha = -1
	appearance.SetAlpha(1)
	contents := func() string {
		r.w = appearance
		defer func() { r.w = page }()
		contents := draw()
		if r.w.inTextObject {
			r.w.EndTextObject()
		}
		return contents
	}()
	dict := pdfDict{
		"Type": pdfName("XObject"), "Subtype": pdfName("Form"), "FormType": 1,
		"BBox":      pdfArray{bounds.X0, bounds.Y0, bounds.X1, bounds.Y1},
		"Resources": appearance.resources,
	}
	if page.pdf.compress {
		dict["Filter"] = pdfFilterFlate
	}
	ref := page.pdf.writeObject(pdfStream{dict: dict, stream: appearance.Bytes()})
	annot := pdfDict{
		"Type": pdfName("Annot"), "Subtype": pdfName("Stamp"),
		"Rect": pdfArray{bounds.X0 * ptPerMm, bounds.Y0 * ptPerMm, bounds.X1 * ptPerMm, bounds.Y1 * ptPerMm},
		"F":    4, // 打印时包含印章。
		"AP":   pdfDict{"N": ref},
	}
	if contents != "" {
		annot["Contents"] = pdfTextString(contents)
	}
	page.annots = append(page.annots, page.pdf.writeObject(annot))
}
