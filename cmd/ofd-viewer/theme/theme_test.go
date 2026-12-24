package theme

import (
	"image"
	"image/color"
	"math"
	"testing"

	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

func TestColorsMeetTextContrast(t *testing.T) {
	for _, tc := range []struct {
		name   string
		colors Colors
	}{
		{"浅色", DefaultColors()},
		{"深色", DarkColors()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			colors := tc.colors
			tests := []struct {
				name        string
				fg, bg      color.NRGBA
				minContrast float64
			}{
				{"正文", colors.Fg, colors.Bg, 4.5},
				{"次要文字", colors.FgMuted, colors.Surface, 4.5},
				{"主按钮", colors.OnPrimary, colors.Primary, 4.5},
				{"成功徽标", colors.Success, colors.SuccessBg, 4.5},
				{"失败徽标", colors.Danger, colors.DangerBg, 4.5},
				{"警告徽标", colors.Warning, colors.WarningBg, 4.5},
				{"信息徽标", colors.Info, colors.InfoBg, 3.0},
			}
			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					if got := contrastRatio(test.fg, test.bg); got < test.minContrast {
						t.Fatalf("对比度 %.2f 低于 %.2f: fg=%v bg=%v", got, test.minContrast, test.fg, test.bg)
					}
				})
			}
		})
	}
}

func TestThemeStylesUseTokens(t *testing.T) {
	th := New()
	if th.Base == nil || th.Base.ContrastBg != th.Colors.Primary {
		t.Fatal("material 调色板未跟随主题主色")
	}
	if th.Title("标题").TextSize != th.Type.Title || th.Body("正文").TextSize != th.Type.Body ||
		th.BodyLarge("正文").TextSize != th.Type.Subtitle || th.Caption("说明").TextSize != th.Type.Caption {
		t.Fatal("文字样式未使用字号 token")
	}
	var button widget.Clickable
	style := th.PrimaryButton(&button, "确定")
	if style.Background != th.Colors.Primary || style.Color != th.Colors.OnPrimary {
		t.Fatalf("主按钮颜色未使用 token: %+v", style)
	}
	if style.CornerRadius != th.Radius.M {
		t.Fatalf("主按钮圆角未使用 token: %v", style.CornerRadius)
	}
	if th.IsDark() || !NewDark().IsDark() {
		t.Fatal("主题模式不正确")
	}
}

func TestBadgeAndShadowLayout(t *testing.T) {
	th := New()
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(200, 100)), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}}
	dims := th.Badge("摘要一致", Success).Layout(gtx)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("徽标尺寸无效: %v", dims.Size)
	}
	th.Shadow(gtx, image.Pt(100, 100), th.Radius.L, 1)
}

func TestWithBasePreservesShaper(t *testing.T) {
	base := material.NewTheme()
	base.Shaper = text.NewShaper(text.NoSystemFonts(), text.WithCollection(gofont.Collection()))
	th := WithBase(base)
	if th.Material() != base {
		t.Fatal("WithBase 未保留 material.Theme")
	}
}

func contrastRatio(a, b color.NRGBA) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func relativeLuminance(c color.NRGBA) float64 {
	channel := func(value uint8) float64 {
		v := float64(value) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}
