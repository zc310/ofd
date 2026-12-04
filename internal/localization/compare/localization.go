// Package comparelocalization 提供 OFD 对比报告使用的本地化消息。
package comparelocalization

import (
	"embed"
	"encoding/json"
	"io/fs"
	"strings"
	"sync"

	"github.com/egoist/mygo/i18n"
	"github.com/zc310/ofd/internal/localization"
)

//go:embed locales/*.json
var localeFiles embed.FS

type Localizer struct {
	language string
}

//nolint:gochecknoglobals // 内嵌消息目录只读，共用 MyGo 的并发安全格式化缓存。
var catalog = sync.OnceValue(func() *i18n.Catalog {
	files, err := fs.Sub(localeFiles, "locales")
	if err != nil {
		panic(err)
	}
	c, err := i18n.NewCatalog(files, "zh-Hans")
	if err != nil {
		panic(err)
	}
	return c
})

func New(languageTag string) (*Localizer, error) {
	name := CanonicalLanguage(languageTag)
	return &Localizer{language: name}, nil
}

func (l *Localizer) Language() string { return l.language }

// CanonicalLanguage 保留对比工具支持的繁体中文，其他语言沿用共用回退规则。
func CanonicalLanguage(value string) string {
	if i18n.Match([]string{value}, []string{"zh-Hant"}) == "zh-Hant" {
		return "zh-Hant"
	}
	return localization.CanonicalLanguage(value)
}

func (l *Localizer) Message(id string, data any) string {
	var args map[string]any
	switch values := data.(type) {
	case map[string]any:
		args = values
	case map[string]string:
		args = make(map[string]any, len(values))
		for key, value := range values {
			args[key] = value
		}
	}
	return catalog().Format(l.language, id, args)
}

// Text 用显式语言格式化消息；桌面与离线报告共用目录，不读取窗口状态。
func Text(locale, id string, args ...any) string {
	if len(args)%2 != 0 {
		panic("本地化参数必须按名称和值成对传入")
	}
	var data map[string]any
	if len(args) > 0 {
		data = make(map[string]any, len(args)/2)
		for i := 0; i+1 < len(args); i += 2 {
			name, ok := args[i].(string)
			if !ok {
				panic("本地化参数名称必须是字符串")
			}
			data[name] = args[i+1]
		}
	}
	return catalog().Format(locale, id, data)
}

// RegisterDesktop 将共用目录注册为桌面的语言来源，命令行报告无需注册。
func RegisterDesktop() { i18n.Register(catalog()) }

// ScriptMessages 只导出离线交互需要的简单占位消息，不包含文档数据或桌面状态。
func ScriptMessages(locale string) map[string]string {
	name := CanonicalLanguage(locale)
	if name == "zh-CN" {
		name = "zh-Hans"
	}
	data, err := localeFiles.ReadFile("locales/" + name + ".json")
	if err != nil {
		panic(err)
	}
	var all map[string]string
	if err := json.Unmarshal(data, &all); err != nil {
		panic(err)
	}
	out := make(map[string]string)
	for key, value := range all {
		if strings.HasPrefix(key, "js") || key == "allPages" {
			out[key] = value
		}
	}
	return out
}
