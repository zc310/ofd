package compare

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // 注册原始图片解码器，不依赖渲染后端的隐式注册。
	_ "image/png"  // 注册原始图片解码器，不依赖渲染后端的隐式注册。
	"os"
	"path/filepath"
	"runtime/debug"

	_ "golang.org/x/image/webp" // 注册 WebP 解码器，支持无损、有损及透明静态图片。
)

var errImageInput = errors.New("图片输入无效")

// ImageSettings 记录含图片输入的比较规则。相同判定仅覆盖白底合成后的像素和尺寸。
type ImageSettings struct {
	Alignment  string `json:"alignment"`
	Background string `json:"background"`
	// DocumentInput 从 1 开始标识文档一侧，0 表示两侧都是原始图片。
	DocumentInput int `json:"document_input,omitempty"`
	DocumentPage  int `json:"document_page,omitempty"`
}

func imagePair(ctx context.Context, paths []string, options Options) (*Report, error) {
	options.Visual, options.PageMatch, options.previewUnchanged = true, "number", true
	options, err := normalizeOptions(options)
	if err != nil {
		return nil, err
	}
	// 图片不具有文档物理尺寸，DPI 不适用；差异区域按单像素八邻域聚合。
	options.DPI = 0
	remaining := options.MaxTotalPixels
	var inputs [2]*snapshot
	for i, path := range paths {
		inputs[i], err = openImageSnapshot(ctx, path, options, &remaining)
		if err != nil {
			return nil, fmt.Errorf("读取 %q: %w", path, err)
		}
		defer inputs[i].close()
	}
	if options.progress != nil {
		options.progress(PDFProgress{Stage: "compare"})
	}
	c, err := compareSnapshots(ctx, inputs[0], inputs[1], options, &remaining)
	if err != nil {
		return nil, err
	}
	c.Target = 2
	report := newReport(paths, options)
	report.Image = &ImageSettings{Alignment: "top-left", Background: "white"}
	report.Environment = baseEnvironment()
	report.Environment.Renderers["Image"] = imageDecoderLabel(report.Environment.GoVersion)
	report.Environment.Fonts = FontEnvironment{Status: "not_applicable"}
	report.Inputs[0], report.Inputs[1] = inputs[0].input, inputs[1].input
	report.CrossFormat = inputs[0].input.Format != inputs[1].input.Format
	report.Comparisons = []Comparison{c}
	if err := reserveData(options, report.Image); err != nil {
		return nil, err
	}
	if err := reserveData(options, report.Environment); err != nil {
		return nil, err
	}
	return report, ctx.Err()
}

func imageDecoderLabel(goVersion string) string {
	label := goVersion + " image/png + image/jpeg; golang.org/x/image/webp"
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, dependency := range build.Deps {
			if dependency.Path == "golang.org/x/image" {
				if dependency.Replace != nil {
					dependency = dependency.Replace
				}
				return label + " " + dependency.Version
			}
		}
	}
	return label
}

func openImageSnapshot(ctx context.Context, filename string, options Options, remaining *int64) (_ *snapshot, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if options.progress != nil {
		options.progress(PDFProgress{Stage: "snapshot", Path: filename})
	}
	input, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: 输入不是普通文件", errImageInput)
	}
	dir, err := os.MkdirTemp("", "image-compare-")
	if err != nil {
		return nil, err
	}
	s := &snapshot{dir: dir, input: Input{Name: filename, Documents: 1, Files: []File{}, Directories: []string{}}}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	snapshotPath := filepath.Join(dir, "input")
	s.input.Size, s.input.SHA256, err = copySnapshotInput(ctx, input, snapshotPath, maxOFDInputBytes, errImageInput)
	if err != nil {
		return nil, err
	}
	if options.progress != nil {
		options.progress(PDFProgress{Stage: "inspect", Path: filename, Page: 1, Pages: 1})
	}
	file, err := os.Open(snapshotPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := contextReader{Reader: file, err: ctx.Err}
	config, format, err := image.DecodeConfig(reader)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errImageInput, err)
	}
	if format != "png" && format != "jpeg" && format != "webp" {
		return nil, fmt.Errorf("%w: 仅支持 PNG、JPEG 和 WebP 编码", errImageInput)
	}
	if config.Width <= 0 || config.Height <= 0 ||
		int64(config.Width) > options.MaxPagePixels/int64(config.Height) ||
		int64(config.Width) > *remaining/int64(config.Height) {
		return nil, fmt.Errorf("%w: 图片超过像素预算", errImageInput)
	}
	*remaining -= int64(config.Width) * int64(config.Height)
	if _, err := file.Seek(0, 0); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(reader)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errImageInput, err)
	}
	s.image = image.NewRGBA(image.Rect(0, 0, config.Width, config.Height))
	// 预览与判定共用白底合成结果，避免透明图在深色界面和 HTML 中显示不同。
	white := image.NewUniform(color.White)
	for y := range config.Height {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := image.Rect(0, y, config.Width, y+1)
		draw.Draw(s.image, row, white, image.Point{}, draw.Src)
		draw.Draw(s.image, row, decoded, decoded.Bounds().Min.Add(image.Pt(0, y)), draw.Over)
	}
	s.input.Format = format
	s.input.Pages = []Page{{Number: 1, Document: 1, PageInDocument: 1, PixelWidth: config.Width, PixelHeight: config.Height, Selected: true}}
	if err := reserveData(options, s.input); err != nil {
		return nil, err
	}
	return s, ctx.Err()
}
