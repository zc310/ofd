//go:build !windows && !darwin

package compare

import "context"

// collectNativeFonts 在没有 Fontconfig 的系统上说明字体环境不可用。
func collectNativeFonts(ctx context.Context, env *Environment) (*Environment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	env.Fonts.Source = "none"
	env.Fonts.Note = fontNotCollected
	return env, nil
}
