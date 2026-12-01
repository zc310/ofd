package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/tdewolff/minify/v2"
	"github.com/zc310/ofd/internal/thirdparty/canvas"
	"golang.org/x/image/font/gofont/goregular"
)

func TestFontStylePreservesCSSSeparators(t *testing.T) {
	family := canvas.NewFontFamily("style-test")
	if err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular); err != nil {
		t.Fatal(err)
	}
	defer family.Destroy()
	main := family.Face(12, canvas.Black)
	main.Size = 12
	tests := []struct {
		name    string
		size    float64
		style   canvas.FontStyle
		variant canvas.FontVariant
		fill    canvas.Paint
		opacity float64
		want    string
	}{
		{"相同样式", 12, canvas.FontRegular, canvas.FontNormal, main.Fill, 1, ""},
		{"斜体", 12, canvas.FontItalic, canvas.FontNormal, main.Fill, 1, `" style="font-style:italic`},
		{"粗体与小型大写", 12, canvas.FontBold, canvas.FontSmallcaps, main.Fill, 1, `" style="font-weight:700;font-variant:small-caps`},
		{"字号与小型大写", 8, canvas.FontRegular, canvas.FontSmallcaps, main.Fill, 1, `" style="font:small-caps 8px style-test`},
		{"颜色与透明度", 12, canvas.FontRegular, canvas.FontNormal, canvas.Paint{Color: canvas.Red}, .5, `" fill="#f00" fill-opacity=".5`},
		{"斜体与颜色", 12, canvas.FontItalic, canvas.FontNormal, canvas.Paint{Color: canvas.Red}, .5, `" style="font-style:italic;fill:#f00;fill-opacity:.5`},
		{"三项差异", 12, canvas.FontBold | canvas.FontItalic, canvas.FontSmallcaps, main.Fill, 1, `" style="font:italic 700 small-caps 12px style-test`},
	}
	var output bytes.Buffer
	renderer := &SVG{w: &output}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			face := family.Face(tt.size, canvas.Black)
			face.Size = tt.size
			face.Style, face.Variant, face.Fill = tt.style, tt.variant, tt.fill
			// 连续写出多个样式，检查复用缓冲区不会残留前一次内容。
			output.Reset()
			renderer.writeFontStyle(face, main, false, "#f00", tt.opacity)
			if got := output.String(); got != tt.want {
				t.Fatalf("样式 = %q，期望 %q", got, tt.want)
			}
		})
	}
}

func TestClippedTextCacheTracksGeometryAndTransform(t *testing.T) {
	family := canvas.NewFontFamily("clip-cache-test")
	if err := family.LoadFont(goregular.TTF, 0, canvas.FontRegular); err != nil {
		t.Fatal(err)
	}
	defer family.Destroy()
	line := canvas.NewTextLine(family.Face(12, canvas.Black), "Hello", canvas.Left)
	var output bytes.Buffer
	renderer := New(&output, 100, 100, nil)
	clip := canvas.Rectangle(5, 4)
	transforms := []canvas.Matrix{
		canvas.Identity, canvas.Identity, canvas.Identity.Translate(10, 20),
		canvas.Identity.Scale(2, 3), canvas.Identity.Rotate(15),
	}
	expected := make([]string, 0, len(transforms))
	for index, matrix := range transforms {
		if index == 3 {
			// 原对象就地变化后必须重新序列化，不能仅按指针身份缓存。
			clip.Translate(2, 3)
		}
		before := clip.ToSVG()
		expected = append(expected, clip.Copy().Transform(canvas.Identity.Translate(0, 100).ReflectY().Mul(matrix)).ToSVG())
		renderer.RenderClippedText(line, matrix, clip)
		if clip.ToSVG() != before {
			t.Fatal("复用裁剪缓冲区修改了调用者的路径")
		}
	}
	if err := renderer.Close(); err != nil {
		t.Fatal(err)
	}
	decoder := xml.NewDecoder(&output)
	index := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "path" {
			continue
		}
		for _, attribute := range start.Attr {
			if attribute.Name.Local == "d" {
				if index >= len(expected) || attribute.Value != expected[index] {
					t.Fatalf("第 %d 个裁剪路径错误：%s", index, attribute.Value)
				}
				index++
			}
		}
	}
	if index != len(expected) {
		t.Fatalf("裁剪路径数 = %d，期望 %d", index, len(expected))
	}
}

func TestAppendNumbersPreserveStylePrefix(t *testing.T) {
	for _, value := range []float64{8, .5, -12.25, 1e-9, 1e20, math.MaxFloat64} {
		for _, test := range []struct {
			append func([]byte, float64) []byte
			want   string
		}{
			{appendNum, num(value).String()},
			{appendDec, dec(value).String()},
		} {
			prefix := []byte("font:small-caps ")
			if got := string(test.append(prefix, value)); got != string(prefix)+test.want {
				t.Fatalf("格式化 %v 后覆盖了样式前缀：%q", value, got)
			}
		}
	}
}

func TestSVGNumbersPreserveRoundingAndPrecision(t *testing.T) {
	original := canvas.Precision
	t.Cleanup(func() { canvas.Precision = original })
	for _, precision := range []int{1, 4, 8, 16} {
		canvas.Precision = precision
		for _, value := range []float64{
			0, math.Copysign(0, -1), 1, -1, .5, -.5, 1000, 10000, 100000,
			1.23456789, 9.99999995, 1e-9, 1e20, math.MaxInt32 + 1, math.MinInt32 - 1,
			math.MaxFloat64, math.SmallestNonzeroFloat64, math.NaN(), math.Inf(1), math.Inf(-1),
		} {
			number := fmt.Sprintf("%.*g", precision, value)
			if (value > math.MaxInt32 || value < math.MinInt32) && !strings.ContainsAny(number, ".eE") {
				number += ".0"
			}
			want := string(minify.Number([]byte(number), precision))
			if got := num(value).String(); got != want {
				t.Fatalf("精度 %d，数值 %v：得到 %q，期望 %q", precision, value, got, want)
			}
			decimal := minify.Decimal(fmt.Appendf(nil, "%.*f", precision, value), precision)
			if (value > math.MaxInt32 || value < math.MinInt32) && !bytes.ContainsRune(decimal, '.') {
				decimal = append(decimal, '.', '0')
			}
			if got := dec(value).String(); got != string(decimal) {
				t.Fatalf("精度 %d，定点数 %v：得到 %q，期望 %q", precision, value, got, decimal)
			}
		}
	}
}
