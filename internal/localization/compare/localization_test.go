package comparelocalization

import (
	"bytes"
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

func TestCatalogsDoNotRepeatKeys(t *testing.T) {
	for _, name := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Run(name, func(t *testing.T) {
			data, err := localeFiles.ReadFile("locales/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			decoder := json.NewDecoder(bytes.NewReader(data))
			if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
				t.Fatalf("读取对象起始: %v, %v", token, err)
			}
			seen := map[string]bool{}
			for decoder.More() {
				token, err := decoder.Token()
				if err != nil {
					t.Fatal(err)
				}
				key, ok := token.(string)
				if !ok {
					t.Fatalf("键不是字符串: %v", token)
				}
				if seen[key] {
					t.Fatalf("消息键 %q 重复；后一个值会覆盖前一个", key)
				}
				seen[key] = true
				var value json.RawMessage
				if err := decoder.Decode(&value); err != nil {
					t.Fatalf("消息 %s: %v", key, err)
				}
			}
			if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
				t.Fatalf("读取对象结尾: %v, %v", token, err)
			}
		})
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
	source := read("zh-Hans")
	for _, name := range []string{"en", "zh-Hant"} {
		t.Run(name, func(t *testing.T) {
			checkCatalogMessages(t, source, read(name))
		})
	}
}

func checkCatalogMessages(t *testing.T, source, translated map[string]string) {
	t.Helper()
	if !reflect.DeepEqual(slices.Sorted(maps.Keys(source)), slices.Sorted(maps.Keys(translated))) {
		t.Fatal("翻译消息键不一致")
	}
	for key, text := range source {
		chineseMessage, err := i18n.ParseMessage(text)
		if err != nil {
			t.Fatalf("中文消息 %s：%v", key, err)
		}
		translatedMessage, err := i18n.ParseMessage(translated[key])
		if err != nil {
			t.Fatalf("翻译消息 %s：%v", key, err)
		}
		arguments := func(message *i18n.Message) []string {
			names := make([]string, 0, len(message.Args()))
			for _, arg := range message.Args() {
				names = append(names, arg.Name)
			}
			slices.Sort(names)
			return names
		}
		if !reflect.DeepEqual(arguments(chineseMessage), arguments(translatedMessage)) {
			t.Errorf("消息 %s 的翻译参数不一致", key)
		}
		if strings.HasPrefix(key, "js") {
			for _, message := range []*i18n.Message{chineseMessage, translatedMessage} {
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
		{"zh-Hant", 2, "2 頁有變化"},
		{"zh-TW", 1, "1 頁有變化"},
		{"zh-HK", 2, "2 頁有變化"},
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
	if got := Diagnostic("zh-Hant", "XML 结构分析失败: <原始诊断>"); got != "XML 結構分析失敗: <原始诊断>" {
		t.Fatal("繁体诊断翻译丢失了底层错误", got)
	}
}

func TestTraditionalChineseTagsKeepReportAndScriptLanguagesConsistent(t *testing.T) {
	for _, tag := range []string{"zh-Hant", "zh-Hant-TW", "zh-Hant-HK", "zh-TW", "zh_HK", "zh-MO", " zh-TW ", "zh_TW.UTF-8"} {
		t.Run(tag, func(t *testing.T) {
			localizer, err := New(tag)
			if err != nil {
				t.Fatal(err)
			}
			if localizer.Language() != "zh-Hant" || localizer.Message("renderDPI", nil) != "文件渲染 DPI" {
				t.Fatal("繁体语言标签未保留", localizer.Language())
			}
			script := ScriptMessages(tag)
			if script["jsMappingCopied"] != "參數已複製，重新執行對比後生效。" || script["allPages"] != "全部頁面" {
				t.Fatal("离线脚本没有使用繁体中文", script)
			}
		})
	}
	for _, sample := range []struct{ tag, want string }{
		{"zh-Hans", "zh-CN"}, {"zh-CN", "zh-CN"}, {"zh-SG", "zh-CN"}, {"zh", "zh-CN"},
		{"zh-Hans-TW", "zh-CN"}, {"zh-Hant-CN", "zh-Hant"},
		{"en-US", "en"}, {"fr", "zh-CN"}, {"invalid-tag-!", "zh-CN"}, {"", "zh-CN"},
	} {
		if got := CanonicalLanguage(sample.tag); got != sample.want {
			t.Errorf("语言 %q 被规范化为 %q，预期 %q", sample.tag, got, sample.want)
		}
	}
}
