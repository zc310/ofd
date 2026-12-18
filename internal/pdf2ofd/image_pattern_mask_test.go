package pdf2ofd

import "testing"

func TestAxialMaskInsideShadingUsesPatternCoordinates(t *testing.T) {
	p := pdfInterpreter{state: pdfGraphicsState{ctm: [6]float64{2, 0, 0, 1, 3, 0}}}
	shading := &pdfShading{shadingType: 2, pattern: true, matrix: identityPDFMatrix(), coords: []float64{3, 0, 5, 0}}
	if !p.axialMaskInsideShading(shading) {
		t.Fatal("渐变覆盖蒙版时应省略背景层")
	}
	shading.coords = []float64{3.5, 0, 4.5, 0}
	if p.axialMaskInsideShading(shading) {
		t.Fatal("蒙版超出渐变范围时必须保留背景层")
	}
}
