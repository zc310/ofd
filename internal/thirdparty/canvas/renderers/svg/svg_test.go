package svg

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/tdewolff/test"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	cimage "github.com/zc310/ofd/internal/thirdparty/canvas/image"
)

func TestSVGText(t *testing.T) {
	//dejaVuSerif := NewFontFamily("dejavu-serif")
	//dejaVuSerif.LoadFontFile("font/DejaVuSerif.ttf", FontRegular)

	//ebGaramond := NewFontFamily("eb-garamond")
	//ebGaramond.LoadFontFile("font/EBGaramond12-Regular.otf", FontRegular)

	//dejaVu8 := dejaVuSerif.Face(8.0*ptPerMm, Black, FontRegular, FontNormal)
	//dejaVu12 := dejaVuSerif.Face(12.0*ptPerMm, Red, FontItalic, FontNormal, FontUnderline)
	//dejaVu12sub := dejaVuSerif.Face(12.0*ptPerMm, Black, FontRegular, FontSubscript)
	//garamond10 := ebGaramond.Face(10.0*ptPerMm, Black, FontBold, FontNormal)

	//rt := NewRichText(dejaVu12)
	//rt.WriteFace(dejaVu8, "dejaVu8")
	//rt.WriteFace(dejaVu12, " glyphspacing")
	//rt.WriteFace(dejaVu12sub, " dejaVu12sub")
	//rt.WriteFace(garamond10, " garamond10")
	//text := rt.ToText(dejaVu12.TextWidth("glyphspacing")+float64(len("glyphspacing")-1), 100.0, Justify, Top, 0.0, 0.0)

	//buf := &bytes.Buffer{}
	//svg := newSVGWriter(buf, 0.0, 0.0)
	//buf.Reset()
	//textLayer{text, Identity}.WriteSVG(svg)
	//s := regexp.MustCompile(`base64,.+'`).ReplaceAllString(buf.String(), "base64,'") // remove embedded font
	//test.String(t, s, `<style>`+"\n"+`@font-face{font-family:'dejavu-serif';src:url('data:font/truetype;base64,');}`+"\n"+`@font-face{font-family:'eb-garamond';src:url('data:font/opentype;base64,');}`+"\n"+`</style><text x="0" y="0" style="font: 12px dejavu-serif"><tspan x="0" y="7.421875" style="font:8px dejavu-serif">dejaVu8</tspan><tspan x="0" y="20.453125" letter-spacing="1" style="font-style:italic;fill:#f00">glyphspacing</tspan><tspan x="0" y="33.725625" style="font:700 6.996px dejavu-serif">dejaVu12sub</tspan><tspan x="0" y="38.5" style="font:700 10px eb-garamond">garamond10</tspan></text><path d="M0 22.703125H91.71875V21.803125H0z" fill="#f00"/>`)
}

// SVG collapses whitespace, so the leading and repeated spaces that code blocks rely
// on are lost when rendered; the text element must set xml:space="preserve".
func TestSVGTextPreservesWhitespace(t *testing.T) {
	family := canvas.NewFontFamily("test-serif")
	if err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular); err != nil {
		t.Fatal(err)
	}
	face := family.Face(12.0, canvas.Black, canvas.FontRegular, canvas.FontNormal)

	s := renderSVG(func(ctx *canvas.Context) {
		ctx.DrawText(0.0, 0.0, canvas.NewTextLine(face, "    indented  x", canvas.Left))
	})
	if !strings.Contains(s, `xml:space="preserve"`) {
		t.Fatalf(`SVG text is missing xml:space="preserve": %s`, s)
	}
	if !strings.Contains(s, ">    indented  x<") {
		t.Fatalf("SVG text did not keep leading/repeated spaces: %s", s)
	}
}

func TestSVGEnlargedTinyImageUsesNearestSampling(t *testing.T) {
	for _, tc := range []struct {
		name  string
		size  int
		scale float64
		want  bool
	}{
		{"放大的极小图片", 2, 5, true},
		{"未放大的极小图片", 2, 0.1, false},
		{"普通图片", 65, 5, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := renderSVG(func(ctx *canvas.Context) {
				ctx.RenderImage(image.NewNRGBA(image.Rect(0, 0, tc.size, 1)), canvas.Identity.Scale(tc.scale, tc.scale))
			})
			if got := strings.Contains(output, "image-rendering:pixelated"); got != tc.want {
				t.Fatalf("像素化采样 = %v，期望 %v", got, tc.want)
			}
		})
	}
}

func TestSVGClippedImageUsesClipPath(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 20, 10))
	s := renderSVG(func(ctx *canvas.Context) {
		ctx.RenderClippedImage(img, canvas.Identity.Translate(2, 3), canvas.Rectangle(8, 10).Translate(4, 0))
	})
	if !strings.Contains(s, `<clipPath`) || !strings.Contains(s, `clip-path="url(#clip0)"`) {
		t.Fatalf("clipped image is missing an SVG clip path: %s", s)
	}
	if !strings.Contains(s, `<image width="20" height="10"`) {
		t.Fatalf("clipped SVG should retain the source image: %s", s)
	}
}

func TestSVGReusesJPEGAcrossClippedAndOrdinaryImages(t *testing.T) {
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 20, 10)), nil); err != nil {
		t.Fatal(err)
	}
	first, err := cimage.NewJPEGImageFromBytes(encoded.Bytes(), nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := cimage.NewJPEGImageFromBytes(bytes.Clone(encoded.Bytes()), nil)
	if err != nil {
		t.Fatal(err)
	}
	output := renderSVG(func(ctx *canvas.Context) {
		ctx.RenderImage(first, canvas.Identity.Translate(10, 20))
		ctx.RenderClippedImage(first, canvas.Identity.Translate(30, 40), canvas.Rectangle(8, 10))
		ctx.RenderImage(second, canvas.Identity.Translate(50, 60))
	})
	if strings.Count(output, "data:image/jpeg;base64,") != 1 || strings.Count(output, `<use `) != 3 {
		t.Fatalf("JPEG 应只内嵌一次并被引用三次: %s", output)
	}
	if !strings.Contains(output, `clip-path="url(#clip0)"`) || !strings.Contains(output, `transform="`) {
		t.Fatal("复用图片丢失裁剪或变换")
	}
}

func TestSVGClippedPathPreservesTransformStrokeAndClipScope(t *testing.T) {
	path := canvas.MustParseSVGPath("M0 0L10 10")
	clip := canvas.Rectangle(5, 4)
	matrix := canvas.Identity.Translate(2, 8).Rotate(15)
	style := canvas.Style{
		Stroke:      canvas.Paint{Color: color.RGBA{R: 255, A: 255}},
		StrokeWidth: 2, StrokeCapper: canvas.RoundCap, StrokeJoiner: canvas.RoundJoin,
	}
	output := renderSVG(func(ctx *canvas.Context) {
		ctx.RenderClippedPath(path, style, matrix, clip)
		ctx.RenderPath(canvas.Rectangle(2, 2), canvas.DefaultStyle, canvas.Identity)
	})
	clipSVG := clip.Copy().Transform(canvas.Identity.Translate(0, 100).ReflectY().Mul(matrix)).ToSVG()
	for _, fragment := range []string{`<path d="` + clipSVG + `"`, `clip-path="url(#clip0)"`, `stroke:#f00`, `stroke-linecap:round`} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("SVG 裁剪路径缺少 %q: %s", fragment, output)
		}
	}
	if strings.Index(output, `</g>`) > strings.LastIndex(output, `<path`) {
		t.Fatal("裁剪范围影响了后续路径")
	}
	if !clip.Equals(canvas.Rectangle(5, 4)) || !path.Equals(canvas.MustParseSVGPath("M0 0L10 10")) {
		t.Fatal("SVG 输出修改了共享路径")
	}
}

func TestSVGClippedImagePreservesBlendWithoutAffectingFollowingImage(t *testing.T) {
	for _, mode := range []string{"multiply", "darken"} {
		t.Run(mode, func(t *testing.T) {
			src := image.NewNRGBA(image.Rect(0, 0, 20, 10))
			src.SetNRGBA(2, 5, color.NRGBA{R: 220, A: 128})
			var img image.Image = &cimage.MultiplyImage{Image: src}
			if mode == "darken" {
				img = &cimage.DarkenImage{Image: src}
			}
			output := renderSVG(func(ctx *canvas.Context) {
				ctx.RenderClippedImage(img, canvas.Identity, canvas.Rectangle(8, 10))
				ctx.RenderImage(src, canvas.Identity.Translate(30, 0))
			})
			start := `<g style="mix-blend-mode:` + mode + `">`
			end := strings.Index(output, `"/></g></g>`)
			ordinary := strings.LastIndex(output, `<image transform=`)
			if strings.Count(output, start) != 1 || !strings.Contains(output, `clip-path="url(#clip0)"`) ||
				end < 0 || ordinary <= end || strings.Count(output, "<image ") != 2 {
				t.Fatalf("裁剪混合丢失或影响后续图片：%s", output)
			}
		})
	}
}

func TestClippedTextRetainsNativeTextAndPageCoordinateClip(t *testing.T) {
	t.Parallel()

	family := canvas.NewFontFamily("clip-test")

	err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular)
	if err != nil {
		t.Fatal(err)
	}

	line := canvas.NewTextLine(family.Face(12, canvas.Black), "Hello", canvas.Left)
	clip := canvas.Rectangle(5, 4)
	matrix := canvas.Identity.Translate(2, 8).Rotate(15)
	output := renderSVG(func(ctx *canvas.Context) {
		renderer, ok := ctx.Renderer.(canvas.ClippedTextRenderer)
		if !ok {
			t.Fatal("canvas recorder does not support clipped text")
		}

		renderer.RenderClippedText(line, matrix, clip)
	})
	path := clip.Copy().Transform(canvas.Identity.Translate(0, 100).ReflectY().Mul(matrix)).ToSVG()

	for _, fragment := range []string{`<path d="` + path + `"`, `<text`, `clip-path="url(#clip0)"`, `Hello`} {
		if !strings.Contains(output, fragment) {
			t.Fatalf("native SVG clipped text is missing %q", fragment)
		}
	}

	if !clip.Equals(canvas.Rectangle(5, 4)) {
		t.Fatal("SVG serialization modified the shared clipping path")
	}
}

func TestClippedTextAcceptsNormalizedEvenOddClip(t *testing.T) {
	t.Parallel()

	family := canvas.NewFontFamily("clip-hole")
	err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular)
	if err != nil {
		t.Fatal(err)
	}
	line := canvas.NewTextLine(family.Face(12, canvas.Black), "Hello", canvas.Left)
	clip := canvas.Rectangle(20, 20).Append(canvas.Rectangle(5, 5).Translate(5, 5)).Settle(canvas.EvenOdd)
	if clip.ContainsPoint(7, 7, canvas.NonZero) || !clip.ContainsPoint(2, 2, canvas.NonZero) {
		t.Fatal("normalization did not preserve the EvenOdd hole")
	}
	output := renderSVG(func(ctx *canvas.Context) {
		ctx.RenderClippedText(line, canvas.Identity, clip)
	})
	path := clip.Copy().Transform(canvas.Identity.Translate(0, 100).ReflectY()).ToSVG()
	if !strings.Contains(output, `<path d="`+path+`"`) || !strings.Contains(output, `<text`) {
		t.Fatal("SVG did not preserve the normalized clipping contours and native text")
	}
}

// renderSVG draws onto a 100x100 canvas and returns the SVG output without the <svg> header.
func renderSVG(draw func(*canvas.Context)) string {
	c := canvas.New(100.0, 100.0)
	draw(canvas.NewContext(c))

	buf := &bytes.Buffer{}
	r := New(buf, 100.0, 100.0, nil)
	c.RenderTo(r)
	r.Close()

	s := buf.String()
	if i := strings.IndexByte(s, '>'); i != -1 {
		s = s[i+1:]
	}
	return strings.TrimSuffix(s, `</svg>`)
}

// SVG 1.1 does not allow rgba() where a <color> is expected, renderers that implement SVG 1.1
// rather than CSS Color 4 discard the value and fall back to black. Translucent paints must be
// written as an opaque color with the alpha in a separate *-opacity property. See issue #385.
func TestPaintOpacity(t *testing.T) {
	blue := color.NRGBA{R: 0x3B, G: 0x82, B: 0xF6, A: 178}

	var tests = []struct {
		name string
		draw func(*canvas.Context)
		svg  string
	}{
		{"opaque fill", func(ctx *canvas.Context) {
			ctx.SetFillColor(canvas.Red)
			ctx.DrawPath(10.0, 10.0, canvas.Rectangle(80.0, 80.0))
		}, `<path d="M10 90H90V10H10z" fill="#f00"/>`},

		{"translucent fill", func(ctx *canvas.Context) {
			ctx.SetFillColor(blue)
			ctx.DrawPath(10.0, 10.0, canvas.Rectangle(80.0, 80.0))
		}, `<path d="M10 90H90V10H10z" fill="#3a82f7" fill-opacity=".69803922"/>`},

		{"translucent black fill", func(ctx *canvas.Context) {
			ctx.SetFillColor(canvas.RGBA(0.0, 0.0, 0.0, 0.5))
			ctx.DrawPath(10.0, 10.0, canvas.Rectangle(80.0, 80.0))
		}, `<path d="M10 90H90V10H10z" fill="#000" fill-opacity=".49803922"/>`},

		{"translucent fill with stroke", func(ctx *canvas.Context) {
			ctx.SetFillColor(blue)
			ctx.SetStrokeColor(canvas.Black)
			ctx.SetStrokeWidth(1.0)
			ctx.DrawPath(10.0, 10.0, canvas.Rectangle(80.0, 80.0))
		}, `<path d="M10 90H90V10H10z" style="fill:#3a82f7;fill-opacity:.69803922;stroke:#000"/>`},

		{"translucent stroke", func(ctx *canvas.Context) {
			ctx.SetFillColor(canvas.Transparent)
			ctx.SetStrokeColor(canvas.RGBA(1.0, 0.0, 0.0, 0.5))
			ctx.SetStrokeWidth(1.0)
			ctx.DrawPath(10.0, 10.0, canvas.Rectangle(80.0, 80.0))
		}, `<path d="M10 90H90V10H10z" style="fill:none;stroke:#f00;stroke-opacity:.49803922"/>`},

		{"translucent gradient stop", func(ctx *canvas.Context) {
			grad := canvas.NewLinearGradient(canvas.Point{X: 0.0, Y: 0.0}, canvas.Point{X: 100.0, Y: 0.0})
			grad.Add(0.0, canvas.RGBA(0.0, 1.0, 0.0, 0.25))
			grad.Add(1.0, canvas.Blue)
			ctx.SetFill(canvas.Paint{Gradient: grad})
			ctx.DrawPath(10.0, 10.0, canvas.Rectangle(80.0, 80.0))
		}, `<path d="M10 90H90V10H10z" fill="url(#d0)"/><defs><linearGradient id="d0" gradientUnits="userSpaceOnUse" x1="10" y1="90" x2="110" y2="90"><stop offset="0" stop-color="#0f0" stop-opacity=".24705882"/><stop offset="1" stop-color="#00f"/></linearGradient></defs>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := renderSVG(tt.draw)
			test.String(t, s, tt.svg)
			if strings.Contains(s, "rgba(") {
				test.Fail(t, "output must not contain rgba(), it is not valid SVG 1.1:", s)
			}
		})
	}
}

func TestSplitAlpha(t *testing.T) {
	var tests = []struct {
		col     color.RGBA
		css     string
		opacity float64
	}{
		{canvas.Red, "#f00", 1.0},
		{canvas.Black, "#000", 1.0},
		{canvas.Transparent, "#000", 0.0},
		{canvas.RGBA(1.0, 0.0, 0.0, 0.5), "#f00", 0.49803921568627452},
		{color.RGBA{R: 41, G: 91, B: 172, A: 178}, "#3a82f7", 0.69803921568627447},
	}
	for _, tt := range tests {
		col, opacity := splitAlpha(tt.col)
		test.String(t, col.String(), tt.css)
		test.Float(t, opacity, tt.opacity)
	}
}
