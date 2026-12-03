package report

import (
	"errors"
	"fmt"
	"strings"

	"github.com/zc310/ofd/pkg/creator/flow"
)

var (
	errUnknownTheme = errors.New("不支持的报告主题")
	errOptionsCount = errors.New("报告构建选项最多只能指定一组")
)

// Options 配置通用 OFD/PDF 报告的排版。
type Options struct {
	// Theme 选择 fluent2（默认）、material、material2、material3、carbon 或 bootstrap5。
	Theme string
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

func configuredTheme(options []Options) (flow.Theme, error) {
	switch len(options) {
	case 0:
		return ThemeByName("")
	case 1:
		return ThemeByName(options[0].Theme)
	default:
		return flow.Theme{}, errOptionsCount
	}
}
