//go:build (linux && !android) || darwin || windows

package main

import (
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	_ "github.com/egoist/mygo/locales/zh-Hant"
	"github.com/egoist/mygo/ui"
	messages "github.com/zc310/ofd/internal/localization/compare"
)

//nolint:gochecknoinits // 桌面在首次读取语言和启动 MyGo 前声明自己的消息目录。
func init() { messages.RegisterDesktop() }

func tr(id string, args ...any) string {
	return messages.Text(i18n.Locale(), id, args...)
}

func diagnostic(text string) string {
	return messages.Diagnostic(i18n.Locale(), text)
}

// message 保存消息参数，重绘时再翻译，切换语言不会遗留旧语言的状态提示。
type message func() string

func msg(id string, args ...any) message {
	return func() string { return tr(id, args...) }
}

func failure(action string, err error) message {
	return func() string {
		return tr("failure", "action", tr(action), "error", displayError(err))
	}
}

func displayError(err error) string {
	for _, entry := range []struct {
		err error
		id  string
	}{{errInput, "inputError"}, {errBusy, "busyError"}, {errNoReport, "noReportError"}, {errOverwrite, "overwriteError"}} {
		if errors.Is(err, entry.err) {
			return tr(entry.id)
		}
	}
	return diagnostic(err.Error())
}

func errorMessage(err error) message {
	return func() string { return displayError(err) }
}

func (w *window) drawLanguage() {
	chosen := ""
	if mygo.App.IsReady() {
		chosen = mygo.App.ChosenLocale()
	}
	options := []string{tr("systemLanguage"), "简体中文", "繁體中文", "English"}
	tags := []string{"", "zh-Hans", "zh-Hant", "en"}
	selected := 0
	if chosen != "" {
		chosen = i18n.Match([]string{chosen}, tags[1:])
	}
	for i, tag := range tags {
		if chosen == tag {
			selected = i
		}
	}
	language := ui.NewSignal(selected)
	ui.Segmented(language, options...).Key("language").Label(tr("language")).OnChange(func() {
		mygo.App.SetLocale(tags[language.Peek()])
	})
}
