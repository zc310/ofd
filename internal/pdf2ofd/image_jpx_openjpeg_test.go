//go:build openjpeg && cgo && linux

package pdf2ofd

import (
	"image/color"
	"testing"

	"github.com/zc310/ofd/internal/pdf2ofd/config"
)

func TestConvertJPXImageWithOpenJPEGBackend(t *testing.T) {
	jp2 := encodeJPX(t, jpxTestSource(), jpxTestJP2)
	assertJPXGrayscale(t, convertJPXImageWithOptions(t, jp2, config.Options{JPXBackend: config.JPXBackendOpenJPEG}))
}

func TestPDFJPXOpenJPEGReordersRawColourPlanesExactlyOnce(t *testing.T) {
	data := matteJPX(t, "DeviceRGB", 8, []uint16{18, 52, 86}, jpxTestJP2)
	stream := jpxMatteStream("DeviceRGB", reorderedJPX(t, data, 3, 0, 3, 1, 2))
	options, err := (Options{JPXBackend: config.JPXBackendOpenJPEG}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	p := pdfInterpreter{control: &conversionControl{ctx: t.Context(), options: options}}
	img := jpxDecodedImage(t, &p, stream)
	if got, _ := color.NRGBAModel.Convert(img.At(4, 4)).(color.NRGBA); got != (color.NRGBA{R: 52, G: 86, B: 18, A: 255}) {
		t.Fatalf("OpenJPEG 通道被重复重排: %v", got)
	}
}
