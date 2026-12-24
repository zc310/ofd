package theme

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
)

// Tone 是状态徽标的语义色调。
type Tone uint8

const (
	// Neutral 是中性说明。
	Neutral Tone = iota
	// Success 表示通过、一致或可信。
	Success
	// Danger 表示失败、不一致或不可信。
	Danger
	// Warning 表示未完成或需要注意。
	Warning
	// Info 表示一般信息。
	Info
)

// BadgeStyle 是带背景色的状态徽标。
type BadgeStyle struct {
	theme *Theme
	Text  string
	Tone  Tone
}

// Badge 创建状态徽标样式。
func (t *Theme) Badge(text string, tone Tone) BadgeStyle {
	return BadgeStyle{theme: t, Text: text, Tone: tone}
}

// Layout 绘制徽标；尺寸由文字和固定内边距决定。
func (s BadgeStyle) Layout(gtx layout.Context) layout.Dimensions {
	foreground, background := s.theme.badgeColors(s.Tone)
	label := s.theme.Caption(s.Text)
	label.Color = foreground
	label.MaxLines = 1
	recording := op.Record(gtx.Ops)
	dims := layout.Inset{
		Left: unit.Dp(5), Right: unit.Dp(5),
		Top: unit.Dp(2), Bottom: unit.Dp(2),
	}.Layout(gtx, label.Layout)
	call := recording.Stop()
	paint.FillShape(gtx.Ops, background,
		clip.UniformRRect(image.Rectangle{Max: dims.Size}, gtx.Dp(s.theme.Radius.S)).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return dims
}

func (t *Theme) badgeColors(tone Tone) (color.NRGBA, color.NRGBA) {
	switch tone {
	case Neutral:
		return t.Colors.FgMuted, t.Colors.SurfaceVariant
	case Success:
		return t.Colors.Success, t.Colors.SuccessBg
	case Danger:
		return t.Colors.Danger, t.Colors.DangerBg
	case Warning:
		return t.Colors.Warning, t.Colors.WarningBg
	case Info:
		return t.Colors.Info, t.Colors.InfoBg
	default:
		return t.Colors.FgMuted, t.Colors.SurfaceVariant
	}
}
