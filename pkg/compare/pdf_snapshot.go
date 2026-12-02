package compare

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type pdfWord struct {
	start, end int
	bounds     [4]float64
}

type pdfSnapshot struct {
	structure     map[int]*structurePage
	dir, filename string
	name          string
	pageCount     int
	options       PDFOptions
	tools         pdfTools
	settings      *PDFSettings
	words         map[int][]pdfWord
	rotations     map[int]int
}

func openPDFSnapshot(ctx context.Context, filename string, options PDFOptions, tools pdfTools, settings *PDFSettings) (_ *snapshot, err error) {
	options.progress("snapshot", filename, 0, 0)
	if err := ctx.Err(); err != nil {
		return nil, err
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
		return nil, fmt.Errorf("%w: 输入不是普通文件: %s", errPDFInput, filename)
	}
	if info.Size() > options.MaxInputBytes {
		return nil, fmt.Errorf("%w: 超过输入字节限制", errPDFLimit)
	}
	dir, err := os.MkdirTemp(options.TempDir, "pdf-compare-")
	if err != nil {
		return nil, err
	}
	s := &snapshot{
		input: Input{Name: filename, Documents: 1, Files: []File{}, Directories: []string{}, Pages: []Page{}},
		pdf:   &pdfSnapshot{dir: dir, filename: filepath.Join(dir, "input.pdf"), name: filename, options: options, tools: tools, settings: settings, words: map[int][]pdfWord{}, rotations: map[int]int{}},
	}
	defer func() {
		if err != nil {
			s.close()
		}
	}()
	s.input.Size, s.input.SHA256, err = copyPDFInput(ctx, input, s.pdf.filename, options.MaxInputBytes)
	if err != nil {
		return nil, err
	}
	s.pdf.progress("inspect", 0)
	data, log, err := runPDFTool(ctx, tools.info, 4<<20, "-enc", "UTF-8", s.pdf.filename)
	if err != nil {
		return nil, err
	}
	settings.warn(log)
	metadata := pdfInfoFields(string(data))
	count, err := strconv.Atoi(metadata["Pages"])
	if err != nil || count < 1 || count > options.MaxPages {
		return nil, fmt.Errorf("%w: 页数无效或超过限制 %d", errPDFLimit, options.MaxPages)
	}
	s.pdf.pageCount = count
	if strings.HasPrefix(metadata["Encrypted"], "yes") {
		return nil, fmt.Errorf("%w: 不支持加密 PDF，请先解密后比较", errPDFInput)
	}
	s.input.Metadata = []DocumentInfo{{Number: 1, Title: metadata["Title"], Author: metadata["Author"], Subject: metadata["Subject"], Creator: metadata["Creator"]}}
	data, log, err = runPDFTool(ctx, tools.info, 16<<20, "-f", "1", "-l", strconv.Itoa(count), "-box", s.pdf.filename)
	if err != nil {
		return nil, err
	}
	settings.warn(log)
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		number := 1
		var rotationText string
		switch {
		case len(fields) == 3 && fields[0] == "Page" && fields[1] == "rot:":
			rotationText = fields[2]
		case len(fields) == 4 && fields[0] == "Page" && fields[2] == "rot:":
			number, err = strconv.Atoi(fields[1])
			if err != nil {
				return nil, err
			}
			rotationText = fields[3]
		default:
			continue
		}
		rotation, parseErr := strconv.Atoi(rotationText)
		if parseErr != nil || rotation%90 != 0 {
			return nil, fmt.Errorf("%w: 页面旋转角度无效", errPDFInput)
		}
		s.pdf.rotations[number] = (rotation%360 + 360) % 360
	}
	ranges, err := ParsePageRanges(options.Pages)
	if err != nil {
		return nil, err
	}
	for number := 1; number <= count; number++ {
		page := Page{Number: number, Document: 1, PageInDocument: number}
		if pageSelected(ranges, number) {
			s.pdf.progress("text", number)
			page, err = s.pdf.extractPage(ctx, number)
			if err != nil {
				return nil, fmt.Errorf("第 %d 页: %w", number, err)
			}
		}
		if err := reserveData(options.Options, page); err != nil {
			return nil, err
		}
		s.input.Pages = append(s.input.Pages, page)
	}
	if len(selectedPages(s.input.Pages, options.Pages)) == 0 {
		return nil, fmt.Errorf("%w: 指定页范围 %q 在文件 %q 中未选中任何页面", errPDFInput, options.Pages, filename)
	}
	if err := reserveData(options.Options, s.input.Metadata); err != nil {
		return nil, err
	}
	if err := reserveData(options.Options, filename); err != nil {
		return nil, err
	}
	if options.Structure {
		s.pdf.structure, err = readPDFStructure(ctx, s)
		if err != nil {
			return nil, fmt.Errorf("读取 PDF 结构: %w", err)
		}
	}
	return s, ctx.Err()
}

func copyPDFInput(ctx context.Context, input io.Reader, filename string, limit int64) (int64, string, error) {
	output, err := os.OpenFile(filename, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, "", err
	}
	defer output.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(output, hash), io.LimitReader(contextReader{Reader: input, err: ctx.Err}, limit+1))
	if err != nil {
		return 0, "", err
	}
	if n > limit {
		return 0, "", fmt.Errorf("%w: 超过输入字节限制", errPDFLimit)
	}
	if err := output.Close(); err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(hash.Sum(nil)), nil
}

func pdfInfoFields(data string) map[string]string {
	fields := map[string]string{}
	for line := range strings.SplitSeq(data, "\n") {
		if key, value, ok := strings.Cut(line, ":"); ok {
			fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return fields
}

func (s *pdfSnapshot) render(ctx context.Context, number int, options Options) (*image.RGBA, error) {
	s.progress("render", number)
	page := strconv.Itoa(number)
	outputLimit := min(options.MaxPagePixels, (math.MaxInt64-(1<<20))/4)*4 + 1<<20
	data, log, err := runPDFTool(ctx, s.tools.render, outputLimit,
		"-f", page, "-l", page, "-singlefile", "-cropbox", "-png",
		"-r", strconv.FormatFloat(options.DPI, 'f', -1, 64), s.filename)
	if err != nil {
		return nil, err
	}
	s.settings.warn(log)
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width) > options.MaxPagePixels/int64(config.Height) {
		return nil, fmt.Errorf("%w: 实际渲染尺寸超过单页像素预算", errPDFLimit)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(decoded.Bounds())
	draw.Draw(img, img.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	for _, region := range s.options.IgnoreRegions {
		if region.Page != 0 && region.Page != number {
			continue
		}
		scale := options.DPI / 25.4
		// 先限制到图像范围，再转换为整数，避免极大坐标溢出。
		rect := image.Rect(
			int(math.Floor(min(region.X*scale, float64(config.Width)))),
			int(math.Floor(min(region.Y*scale, float64(config.Height)))),
			int(math.Ceil(min((region.X+region.Width)*scale, float64(config.Width)))),
			int(math.Ceil(min((region.Y+region.Height)*scale, float64(config.Height)))),
		)
		draw.Draw(img, rect, image.White, image.Point{}, draw.Src)
	}
	return img, ctx.Err()
}

func (s *pdfSnapshot) progress(stage string, page int) {
	s.options.progress(stage, s.name, page, s.pageCount)
}
