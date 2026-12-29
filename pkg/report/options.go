package report

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/zc310/ofd/pkg/creator"
	"github.com/zc310/ofd/pkg/creator/flow"
)

var (
	errUnknownTheme = errors.New("不支持的报告主题")
	errOptionsCount = errors.New("报告构建选项最多只能指定一组")
	errPageSetup    = errors.New("报告页面配置无效")
)

// Options 配置通用 OFD/PDF 报告的排版。
type Options struct {
	// Theme 选择 fluent2（默认）、material、material2、material3、carbon 或 bootstrap5。
	Theme string
	// Palette 可单独覆盖组件配色，不改变主题的排版和字体。
	Palette Palette
	// PageSize 以毫米为单位，零值使用 A4。
	PageSize creator.PageSize
	// Landscape 将纵向纸张转为横向，已横向的尺寸保持不变。
	Landscape bool
	// Margins 为四边页边距（毫米），nil 时各为 18mm；显式零值表示无边距。
	Margins *flow.Margins
	// Header 和 Footer 为单行页眉页脚，支持 flow 的页码占位符。
	// 空页眉默认不显示，空页脚默认显示中文页码。
	Header string
	Footer string
	// HeaderAlign、FooterAlign 可选 left、center、right，默认分别靠左、居中。
	HeaderAlign, FooterAlign string
	// HeaderLine、FooterLine 在对应文字与正文之间绘制分隔线。
	HeaderLine, FooterLine bool
	// HideFooter 关闭默认页脚，不能与非空 Footer 同时设置。
	HideFooter bool
}

// ThemeByName 返回报告主题；空名称默认使用 Fluent 2，名称忽略大小写和首尾空白。
func ThemeByName(name string) (flow.Theme, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "fluent2":
		return flow.Fluent2Theme(), nil
	case "material":
		return flow.MaterialTheme(), nil
	case "material2":
		return flow.Material2Theme(), nil
	case "material3":
		return flow.Material3Theme(), nil
	case "carbon":
		return flow.CarbonTheme(), nil
	case "bootstrap5":
		return flow.Bootstrap5Theme(), nil
	default:
		return flow.Theme{}, fmt.Errorf("%w %q，可选 fluent2、material、material2、material3、carbon 或 bootstrap5", errUnknownTheme, name)
	}
}

func configuredOptions(options []Options) (flow.Options, error) {
	var o Options
	if len(options) > 1 {
		return flow.Options{}, errOptionsCount
	}
	if len(options) == 1 {
		o = options[0]
	}
	theme, err := ThemeByName(o.Theme)
	if err != nil {
		return flow.Options{}, err
	}
	page := o.PageSize
	if page == (creator.PageSize{}) {
		page = creator.A4
	}
	if o.Landscape && page.Width < page.Height {
		page.Width, page.Height = page.Height, page.Width
	}
	m := flow.Margins{Top: 18, Right: 18, Bottom: 18, Left: 18}
	if o.Margins != nil {
		m = *o.Margins
	}
	for _, v := range []float64{m.Top, m.Right, m.Bottom, m.Left} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return flow.Options{}, fmt.Errorf("%w: 页边距必须为有限非负数", errPageSetup)
		}
	}
	if !positiveFinite(page.Width-m.Left-m.Right) || !positiveFinite(page.Height-m.Top-m.Bottom) {
		return flow.Options{}, fmt.Errorf("%w: 扣除页边距后的宽高必须为有限正数", errPageSetup)
	}
	if o.HideFooter && o.Footer != "" {
		return flow.Options{}, fmt.Errorf("%w: HideFooter 与 Footer 不能同时设置", errPageSetup)
	}
	for _, align := range []string{o.HeaderAlign, o.FooterAlign} {
		switch align {
		case "", "left", "center", "right":
		default:
			return flow.Options{}, fmt.Errorf("%w: 页眉页脚对齐方式必须为 left、center 或 right", errPageSetup)
		}
	}
	if !o.HideFooter && o.Footer == "" {
		o.Footer = "第 {page} 页 / 共 {pages} 页"
	}
	if strings.ContainsAny(o.Header, "\r\n") || strings.ContainsAny(o.Footer, "\r\n") {
		return flow.Options{}, fmt.Errorf("%w: 页眉页脚必须为单行", errPageSetup)
	}
	if o.Header != "" && m.Top < 8 || o.Footer != "" && m.Bottom < 8 {
		return flow.Options{}, fmt.Errorf("%w: 显示页眉或页脚时对应边距至少为 8mm", errPageSetup)
	}
	opts := flow.DefaultOptions()
	opts.OverflowWrap = flow.WrapAnywhere
	opts.ShrinkTallImages = true
	opts.Theme, opts.PageSize = theme, page
	opts.MarginTop, opts.MarginRight, opts.MarginBottom, opts.MarginLeft = m.Top, m.Right, m.Bottom, m.Left
	opts.Header, opts.Footer = o.Header, o.Footer
	opts.HeaderAlign, opts.FooterAlign = o.HeaderAlign, o.FooterAlign
	opts.HeaderLine, opts.FooterLine = o.HeaderLine, o.FooterLine
	return opts, nil
}
