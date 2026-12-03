package comparelocalization

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
)

func TestLocalizersKeepLanguagePreferencesIndependent(t *testing.T) {
	english, err := New("en-US")
	if err != nil {
		t.Fatal(err)
	}
	chinese, err := New("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if english.Language() != "en" || chinese.Language() != "zh-CN" {
		t.Fatalf("canonical languages: %q, %q", english.Language(), chinese.Language())
	}
	if got := chinese.Message("compare.page_match.heading", nil); got != "页面配对" {
		t.Fatalf("Chinese message = %q", got)
	}
}

func TestCatalogsHaveMatchingKeysAndArguments(t *testing.T) {
	read := func(name string) map[string]string {
		t.Helper()
		data, err := localeFiles.ReadFile("locales/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]string
		if err := json.Unmarshal(data, &values); err != nil {
			t.Fatal(err)
		}
		delete(values, "@@locale")
		return values
	}
	source, english := read("zh-Hans"), read("en")
	if !reflect.DeepEqual(slices.Sorted(maps.Keys(source)), slices.Sorted(maps.Keys(english))) {
		t.Fatal("中英文消息键不一致")
	}
	for key, text := range source {
		chineseMessage, err := i18n.ParseMessage(text)
		if err != nil {
			t.Fatalf("中文消息 %s：%v", key, err)
		}
		englishMessage, err := i18n.ParseMessage(english[key])
		if err != nil {
			t.Fatalf("英文消息 %s：%v", key, err)
		}
		arguments := func(message *i18n.Message) []string {
			names := make([]string, 0, len(message.Args()))
			for _, arg := range message.Args() {
				names = append(names, arg.Name)
			}
			slices.Sort(names)
			return names
		}
		if !reflect.DeepEqual(arguments(chineseMessage), arguments(englishMessage)) {
			t.Errorf("消息 %s 的中英文参数不一致", key)
		}
		if strings.HasPrefix(key, "js") {
			for _, message := range []*i18n.Message{chineseMessage, englishMessage} {
				for _, arg := range message.Args() {
					if arg.Kind != "" {
						t.Errorf("离线脚本消息 %s 应只使用简单占位符", key)
					}
				}
			}
		}
	}
}

func TestSharedMessagesHandlePluralAndKeepExplicitLanguagesIndependent(t *testing.T) {
	for _, sample := range []struct {
		language string
		count    int
		want     string
	}{
		{"en", 1, "1 changed page"},
		{"en", 2, "2 changed pages"},
		{"zh-Hans", 2, "2 页有变化"},
		{"zh-CN", 1, "1 页有变化"},
	} {
		if got := Text(sample.language, "changedPagesCount", "count", sample.count); got != sample.want {
			t.Errorf("%s：%q，预期 %q", sample.language, got, sample.want)
		}
	}
	if got := Diagnostic("en", "XML 结构分析失败: <原始诊断>"); got != "XML structure analysis failed: <原始诊断>" {
		t.Fatal("诊断翻译丢失了底层错误", got)
	}
	if got := Diagnostic("en", "用户提供的自定义诊断"); got != "用户提供的自定义诊断" {
		t.Fatal("未知诊断被改写", got)
	}
}
