package markdown

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxImageBytes      = int64(16 << 20)
	maxTotalImageBytes = int64(64 << 20)
	// remoteConnectTimeout 限制远程图片的 TCP 连接与 TLS 握手时间。
	remoteConnectTimeout = 10 * time.Second
	// defaultRemoteTimeout 限制单次远程图片请求的整体时间，含响应体读取。
	defaultRemoteTimeout = 30 * time.Second
	// maxRemoteRedirects 限制远程图片的重定向次数。
	maxRemoteRedirects = 3
)

// imageLoader 在一次解析中共享图片字节预算，并固定本地资源的目录边界。
type imageLoader struct {
	baseDir   string
	root      *os.Root
	maxBytes  int64
	remaining int64
	// allowRemote 控制是否下载 http(s) 图片；默认关闭，由 converter 的
	// WithAllowRemoteResources 显式开启。
	allowRemote bool
	// ctx 是本次转换的取消信号，供远程请求使用。
	ctx context.Context //nolint:containedctx // 加载器与单次解析同生命周期，远程请求沿用该上下文。
	// timeout 是单次远程请求的整体上限，非正值使用 defaultRemoteTimeout。
	timeout time.Duration
	client  *http.Client
	// allowPrivateAddrs 放行私网、环回等受限地址，默认关闭；仅用于本机测试
	// 或明确信任的内部图床场景。
	allowPrivateAddrs bool
}

func newImageLoader(baseDir string) *imageLoader {
	return &imageLoader{baseDir: baseDir, maxBytes: maxImageBytes, remaining: maxTotalImageBytes}
}

func (l *imageLoader) close() {
	if l.client != nil {
		l.client.CloseIdleConnections()
	}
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

// load 读取受限目录内的本地图片、内联图片或已启用的远程图片，所有引用共用同一字节预算。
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
	if isRemote(source) {
		if !l.allowRemote {
			return nil, fmt.Errorf("%w：未启用远程图片下载", errMarkdownContent)
		}
		return l.loadRemote(source, limit)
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

// loadRemote 下载 http(s) 图片并复用与本地图片相同的字节预算和格式校验。
func (l *imageLoader) loadRemote(source string, limit int64) ([]byte, error) {
	location, err := url.Parse(strings.TrimSpace(source))
	if err != nil {
		return nil, fmt.Errorf("%w：解析远程图片地址失败: %w", errMarkdownContent, err)
	}
	if location.Scheme != "http" && location.Scheme != "https" {
		return nil, fmt.Errorf("%w：远程图片只支持 http/https，实际协议 %q", errMarkdownContent, location.Scheme)
	}
	if l.client == nil {
		l.client = l.newHTTPClient()
	}
	ctx := l.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("%w：创建远程图片请求失败: %w", errMarkdownContent, err)
	}
	response, err := l.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w：下载远程图片失败: %w", errMarkdownContent, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < http.StatusOK || response.StatusCode > 299 {
		return nil, fmt.Errorf("%w：远程图片响应状态 %d", errMarkdownContent, response.StatusCode)
	}
	return l.read(response.Body, limit)
}

// newHTTPClient 构造带连接与整体超时的远程图片客户端，并限制重定向次数与协议。
// 不读取环境代理：代理只会连接代理地址，目标主机不参与拨号校验，会绕过 SSRF 防护。
func (l *imageLoader) newHTTPClient() *http.Client {
	timeout := l.timeout
	if timeout <= 0 {
		timeout = defaultRemoteTimeout
	}
	transport := &http.Transport{
		DialContext:         l.dialContext,
		TLSHandshakeTimeout: remoteConnectTimeout,
		MaxIdleConns:        4,
		IdleConnTimeout:     90 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(request *http.Request, via []*http.Request) error {
			if len(via) > maxRemoteRedirects {
				return fmt.Errorf("%w：远程图片重定向次数超过 %d", errMarkdownContent, maxRemoteRedirects)
			}
			if request.URL.Scheme != "http" && request.URL.Scheme != "https" {
				return fmt.Errorf("%w：远程图片重定向到不支持的协议 %q", errMarkdownContent, request.URL.Scheme)
			}
			return nil
		},
	}
}

// dialContext 解析目标地址并拒绝受限网段，再把连接固定到已校验的 IP，
// 避免拨号时二次解析导致的 DNS rebinding。证书仍按原主机名校验。
func (l *imageLoader) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	var ips []net.IP
	if parsed := net.ParseIP(host); parsed != nil {
		ips = []net.IP{parsed}
	} else {
		records, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		for _, record := range records {
			ips = append(ips, record.IP)
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%w：远程图片地址 %q 无可用 IP", errMarkdownContent, host)
	}
	if !l.allowPrivateAddrs {
		for _, ip := range ips {
			if isBlockedRemoteIP(ip) {
				return nil, fmt.Errorf("%w：远程图片地址 %q 指向受限网段 %s", errMarkdownContent, host, ip)
			}
		}
	}
	dialer := &net.Dialer{Timeout: remoteConnectTimeout}
	var lastErr error
	for _, ip := range ips {
		connection, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return connection, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%w：远程图片地址 %q 无可用连接", errMarkdownContent, host)
	}
	return nil, lastErr
}

// isBlockedRemoteIP 判断远程图片连接目标是否落在受限网段：环回、私网、共享地址、
// 链路本地（含云元数据 169.254.169.254）、未指定及组播地址。
func isBlockedRemoteIP(ip net.IP) bool {
	address, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	// IsPrivate 不包含运营商共享地址段，其中含云元数据地址 100.100.100.200。
	sharedAddresses := netip.MustParsePrefix("100.64.0.0/10")
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		sharedAddresses.Contains(address.Unmap()) ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() ||
		ip.IsMulticast()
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
