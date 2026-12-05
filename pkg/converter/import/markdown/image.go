package markdown

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxImageBytes      = int64(16 << 20)
	maxTotalImageBytes = int64(64 << 20)
)

// imageLoader 在一次解析中共享图片字节预算，并固定本地资源的目录边界。
type imageLoader struct {
	baseDir   string
	root      *os.Root
	maxBytes  int64
	remaining int64
}

func newImageLoader(baseDir string) *imageLoader {
	return &imageLoader{baseDir: baseDir, maxBytes: maxImageBytes, remaining: maxTotalImageBytes}
}

func (l *imageLoader) close() {
	if l.root != nil {
		if err := l.root.Close(); err != nil {
			slog.Warn("关闭 Markdown 图片基准目录失败", "error", err)
		}
	}
}

// isRemote 判断图片地址是否为需要网络访问的远程地址。
func isRemote(source string) bool {
	lower := strings.ToLower(strings.TrimSpace(source))
	return strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "ftp://") ||
		strings.HasPrefix(lower, "//")
}

// load 读取受限目录内的本地图片或内联图片，所有引用共用同一字节预算。
func (l *imageLoader) load(source string) ([]byte, error) {
	limit := min(l.maxBytes, l.remaining)
	if limit <= 0 {
		return nil, fmt.Errorf("%w：图片累计字节预算已耗尽", errMarkdownContent)
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(source)), "data:") {
		reader, err := dataURIReader(source)
		if err != nil {
			return nil, err
		}
		return l.read(reader, limit)
	}
	path := filepath.FromSlash(source)
	location, err := url.Parse(source)
	if err != nil || location.Scheme != "" || !filepath.IsLocal(path) {
		return nil, fmt.Errorf("%w：图片 %q 必须使用基准目录内的相对路径", errMarkdownContent, source)
	}
	if l.baseDir == "" {
		return nil, fmt.Errorf("%w：相对图片 %q 缺少基准目录", errMarkdownContent, source)
	}
	if l.root == nil {
		l.root, err = os.OpenRoot(l.baseDir)
		if err != nil {
			return nil, err
		}
	}
	// Root.Open 在路径解析过程中限制符号链接，避免先检查再打开导致的越界竞态。
	file, err := l.root.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w：图片 %q 不是普通文件", errMarkdownContent, source)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%w：图片 %q 超过剩余读取上限 %d 字节", errMarkdownContent, source, limit)
	}
	return l.read(file, limit)
}

// dataURIReader 流式解码，避免按不可信 URI 的长度一次性分配解码缓冲。
func dataURIReader(source string) (io.Reader, error) {
	comma := strings.IndexByte(source, ',')
	if comma < 0 {
		return nil, fmt.Errorf("%w：data URI 缺少分隔符", errMarkdownContent)
	}
	header := source[:comma]
	if !strings.Contains(strings.ToLower(header), ";base64") {
		return nil, fmt.Errorf("%w：仅支持 base64 编码的 data URI，实际头 %q", errMarkdownContent, header)
	}
	return base64.NewDecoder(base64.StdEncoding, strings.NewReader(source[comma+1:])), nil
}

func (l *imageLoader) read(reader io.Reader, limit int64) ([]byte, error) {
	// Stat 只能提前拒绝明显超限的文件；读取仍须限制，以应对文件增长或流式 data URI。
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	l.remaining -= int64(len(data))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w：图片超过剩余读取上限 %d 字节", errMarkdownContent, limit)
	}
	return imageInfo(data)
}

// imageInfo 校验图片可解码且为 PNG/JPEG；具体尺寸交给 flow 测量。
func imageInfo(data []byte) ([]byte, error) {
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(format) {
	case "png", "jpeg":
		return data, nil
	default:
		return nil, fmt.Errorf("%w：不支持的图片格式 %q", errMarkdownContent, format)
	}
}
