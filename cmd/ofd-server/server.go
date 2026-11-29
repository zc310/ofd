package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goccy/go-json/v2"

	"github.com/zc310/ofd/internal/server/allowlist"
	"github.com/zc310/ofd/internal/server/convertersvc"
	"github.com/zc310/ofd/internal/server/jobstore"
	"github.com/zc310/ofd/internal/server/notify"
	"github.com/zc310/ofd/internal/server/observe"
	"github.com/zc310/ofd/internal/server/transfer"
)

// RemoteTargets 是各类远程输出目标的注册表。
//
// 请求方能给的只有目标名，地址与凭据全在这里——这是"让调用方指定 URL 就能
// 往任意主机上传数据"的最后一道防线。
type RemoteTargets struct {
	FTP    map[string]*transfer.FTPSink
	S3     map[string]*transfer.MinioSink
	WebDAV map[string]*transfer.WebDAVSink
	SFTP   map[string]*transfer.SFTPSink
}

// Server 是 HTTP 层。
//
// 路由使用标准库 ServeMux，避免额外路由依赖并支持请求 context 的断连取消。
type Server struct {
	cfg       *Config
	store     *jobstore.Store
	registry  *notify.Registry
	allowlist *allowlist.List
	ftp       map[string]*transfer.FTPSink
	s3        map[string]*transfer.MinioSink
	webdav    map[string]*transfer.WebDAVSink
	sftp      map[string]*transfer.SFTPSink
	log       *slog.Logger
	ready     func() bool
	router    http.Handler
	// startedAt 是服务对象创建时刻，用于 /v1/stats 的启动时间与运行时长。
	//
	// 记在 NewServer 而不是 Start：测试里普遍直接用 Handler() 而不启动
	// 监听器，记在 Start 会让绝大多数用例的启动时间恒为零。NewServer 与
	// Start 之间只有准备步骤，差值在毫秒级。
	startedAt time.Time
	// apiKey 是访问 /v1/* 的令牌，按字节保存以配合定长比较。
	apiKey []byte
	// convert 供 stream 输出的同步转换使用；异步路径用的是 runner 手上的
	// 那一个，两者是不同的 Service 实例但共用同一个 TempDir。
	convert   *convertersvc.Service
	inlineRun func(context.Context, convertersvc.Spec) (convertersvc.Result, error)
	// inlineFast 与 inlineHeavy 限制同步转换的并发，按通道分开。
	inlineFast, inlineHeavy chan struct{}
	inlineOnce              sync.Once
	// metrics 收集耗时 histogram 与通知结果；NewServer 默认创建独立实例，
	// main 会替换成与 runner 共享的实例。
	metrics *observe.Registry
}

// NewServer 构造 HTTP 层。
func NewServer(cfg *Config, store *jobstore.Store, registry *notify.Registry, list *allowlist.List, targets *RemoteTargets, convert *convertersvc.Service, log *slog.Logger) *Server {
	if targets == nil {
		targets = &RemoteTargets{}
	}
	if convert == nil {
		// 同步转换没有可用的转换器时，stream 请求会明确报错而不是崩在空指针上。
		convert = convertersvc.New("", list)
	}
	s := &Server{cfg: cfg, store: store, registry: registry, allowlist: list,
		ftp: targets.FTP, s3: targets.S3, webdav: targets.WebDAV,
		sftp: targets.SFTP, convert: convert, inlineRun: convert.Run, log: log,
		metrics: observe.NewRegistry()}
	s.apiKey = []byte(cfg.APIKey)
	s.startedAt = time.Now().UTC()
	s.router = s.routes()
	return s
}

// SetReadyFunc 注入就绪探针。
func (s *Server) SetReadyFunc(fn func() bool) { s.ready = fn }

// SetMetrics 注入与 runner 共享的指标注册表。
func (s *Server) SetMetrics(metrics *observe.Registry) {
	if metrics != nil {
		s.metrics = metrics
	}
}

// Handler 返回服务的 HTTP 处理器。
//
// 在路由外面包一层做两件事：限制请求体大小，以及兜住处理函数里的 panic。
// 两者都放在这里而不是各自分发器里，是因为它们对所有端点一视同仁。
//
// 这里只包 MaxBytesReader、不预读请求体：预读会发生在 requireAPIKey 之前，
// 未认证的调用方只要发一个大 body 就能让服务把内容读进内存；而且
// handleSubmit 随后还会再读一遍，峰值内存翻倍。限制是惰性的，只有真正
// 读取 body 的处理函数才会触发。
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := requestID(r)
		w.Header().Set(requestIDHeader, id)
		sw := &statusWriter{ResponseWriter: w}
		started := time.Now()
		defer func() {
			// 一个畸形请求的边界问题应该表现为 500，而不是整个进程退出。
			if rec := recover(); rec != nil {
				s.log.Error("请求处理 panic", "path", r.URL.Path, "request_id", id, "panic", rec)
				writeError(sw, http.StatusInternalServerError, "internal_error", "服务内部错误")
			}
			status := sw.status
			if status == 0 {
				status = http.StatusOK
			}
			s.log.Info("HTTP 请求",
				"request_id", id,
				"method", r.Method,
				"path", r.URL.Path,
				"status", status,
				"bytes", sw.bytes,
				"remote", r.RemoteAddr,
				"duration_ms", time.Since(started).Milliseconds())
		}()
		if r.Body != nil {
			r.Body = http.MaxBytesReader(sw, r.Body, s.cfg.MaxUploadBytes)
		}
		s.router.ServeHTTP(sw, r)
	})
}

func (s *Server) routes() http.Handler {
	r := http.NewServeMux()
	secured := func(next http.HandlerFunc) http.HandlerFunc {
		return s.requireAPIKey(next)
	}
	r.HandleFunc("/healthz", allowMethods(s.handleHealth, http.MethodGet))
	r.HandleFunc("/readyz", allowMethods(s.handleReady, http.MethodGet))
	r.HandleFunc("/openapi.json", allowMethods(handleOpenAPI, http.MethodGet, http.MethodHead))
	r.HandleFunc("/docs", allowMethods(handleDocsRedirect, http.MethodGet, http.MethodHead))
	r.HandleFunc("/docs/", allowMethods(docsHandler(), http.MethodGet, http.MethodHead))
	r.HandleFunc("/v1/convert", allowMethods(secured(s.handleSubmit), http.MethodPost))
	r.HandleFunc("/v1/formats", allowMethods(secured(s.handleFormats), http.MethodGet))
	r.HandleFunc("/v1/jobs", allowMethods(secured(s.handleListJobs), http.MethodGet))
	// content 支持 HEAD：调用方可以先拿大小/是否存在，不必下载整份产物。
	r.HandleFunc("/v1/jobs/{id}/content", allowMethods(secured(s.handleContent), http.MethodGet, http.MethodHead))
	r.HandleFunc("/v1/jobs/{id}/cancel", allowMethods(secured(s.handleCancelJob), http.MethodPost))
	r.HandleFunc("/v1/jobs/{id}", allowMethods(secured(s.handleJob), http.MethodGet, http.MethodDelete))
	r.HandleFunc("/v1/stats", allowMethods(secured(s.handleStats), http.MethodGet))
	r.HandleFunc("/metrics", allowMethods(secured(s.handleMetrics), http.MethodGet))
	r.HandleFunc("/", func(w http.ResponseWriter, req *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "未知路径")
	})
	return r
}

// allowMethods 只放行指定方法，并在 405 上按 RFC 7231 返回 Allow 头。
func allowMethods(next http.HandlerFunc, allowed ...string) http.HandlerFunc {
	allow := strings.Join(allowed, ", ")
	return func(w http.ResponseWriter, r *http.Request) {
		for _, method := range allowed {
			if r.Method == method {
				next(w, r)
				return
			}
		}
		w.Header().Set("Allow", allow)
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "方法不允许")
	}
}

// requireAPIKey 校验 Bearer 令牌，通过后转交 next。
func (s *Server) requireAPIKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Authorization 的 scheme 按 RFC 7235 不区分大小写；令牌本身仍按
		// 原始字节比较。用 Fields 而不是 CutPrefix，同时容忍多个空格。
		fields := strings.Fields(r.Header.Get("Authorization"))
		if len(fields) == 2 && strings.EqualFold(fields[0], "Bearer") &&
			s.apiKeyMatches([]byte(fields[1])) {
			next(w, r)
			return
		}
		if direct := r.Header.Get(apiKeyHeader); s.apiKeyMatches([]byte(direct)) {
			next(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="ofd-server"`)
		writeError(w, http.StatusUnauthorized, "unauthorized", "缺少或无效的 API 令牌")
	}
}

// apiKeyHeader 是浏览器友好的令牌头名。
const apiKeyHeader = "X-OFD-Api-Key"

func (s *Server) apiKeyMatches(presented []byte) bool {
	// 长度不等时 ConstantTimeCompare 直接返回 0 且耗时与内容无关，
	// 所以长度本身没有被泄露；但空令牌必须先挡掉——否则配置成空值时
	// 空请求头就能通过。
	if len(presented) == 0 || len(presented) != len(s.apiKey) {
		return false
	}
	return subtle.ConstantTimeCompare(presented, s.apiKey) == 1
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, _ *http.Request) {
	if s.ready != nil && !s.ready() {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "尚未就绪")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ready"})
}

// submitRequest 是提交转换的请求体。
type submitRequest struct {
	Input  convertersvc.Input  `json:"input"`
	Output convertersvc.Output `json:"output"`
	// Notify 只允许引用已注册的目标名，不接受 URL 或密钥。
	Notify *submitNotify `json:"notify,omitempty"`
	// HighPriority 让任务插到普通任务之前。
	HighPriority bool `json:"high_priority,omitzero"`
}

type submitNotify struct {
	// Target 是已注册的目标名。
	Target string `json:"target"`
	// Events 限定事件，空表示目标的默认集合。
	Events []string `json:"events,omitempty"`
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	request, err := s.decodeSubmitRequest(r)
	if err != nil {
		writeError(w, statusForRequestError(err), codeForRequestError(err), err.Error())
		return
	}
	// 决定同步还是异步之前先规范化 output.kind。
	//
	// 空值按 stream 处理，判定必须发生在规范化之后：直接拿字面量比较
	// `kind == "stream"`，省略字段的请求会被送进异步队列，随后按 stream 处理、
	// 产物只留在内存里随 Result 丢弃——任务报 succeeded，而调用方拿不到任何
	// 东西。顺带把未知值也从"入队后在 worker 里失败"提前到提交阶段报 400：
	// 那种失败要等几秒后才出现在任务日志里，而日志里看不出是 kind 写错了。
	kind, err := convertersvc.NormalizeOutputKind(request.Output.Kind)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	request.Output.Kind = kind

	key, err := idempotencyKey(r)
	if err != nil {
		writeError(w, statusForRequestError(err), codeForRequestError(err), err.Error())
		return
	}
	// 同步转换直接返回产物，没有“先受理、后再取”的语义，幂等键没法回放
	// 一个流式响应，明确拒绝比悄悄忽略头更容易排查。
	if request.Output.Kind == convertersvc.OutputStream {
		if key != "" {
			writeError(w, http.StatusBadRequest, "invalid_request",
				"Idempotency-Key 只支持异步任务，output.kind=stream 不能使用")
			return
		}
		s.handleConvertInline(w, r, request)
		return
	}

	// 指纹必须在 buildJob 之前算：buildJob 会把 output.dir 改写成服务端
	// 绝对路径、补上 max_stream_bytes，重放时这些值相同，但若先改再算，
	// 第一次与第二次的指纹输入就不一致，同键同请求会被误判成冲突。
	var fingerprint string
	if key != "" {
		fingerprint, err = requestFingerprint(request)
		if err != nil {
			s.log.Error("计算幂等指纹失败", "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "计算幂等指纹失败")
			return
		}
	}
	job, err := s.buildJob(request)
	if err != nil {
		writeError(w, statusForRequestError(err), codeForRequestError(err), err.Error())
		return
	}
	var replayed bool
	job, replayed, err = s.store.EnqueueGuarded(job, key, fingerprint, s.cfg.MaxQueueDepth)
	if err != nil {
		s.writeEnqueueError(w, err)
		return
	}
	if replayed {
		w.Header().Set("Idempotent-Replayed", "true")
	}
	s.log.Info("已受理", "job", job.ID, "lane", job.Lane, "to", job.To)
	// 202：异步任务已受理；同步 stream 已在上面的分支处理。
	w.Header().Set("Location", "/v1/jobs/"+job.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"id":         job.ID,
		"state":      job.State,
		"lane":       job.Lane,
		"to":         job.To,
		"created_at": job.CreatedAt,
		"status_url": "/v1/jobs/" + job.ID,
	})
}

func (s *Server) writeEnqueueError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, jobstore.ErrQueueFull):
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusTooManyRequests, "queue_full", "队列已满，请稍后重试")
	case errors.Is(err, jobstore.ErrIdempotencyConflict):
		writeError(w, http.StatusConflict, "idempotency_conflict", "同一个 Idempotency-Key 已用于不同请求")
	default:
		s.log.Error("入队失败", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "入队失败")
	}
}

// buildJob 校验请求并生成任务记录。
func (s *Server) buildJob(request *submitRequest) (*jobstore.Job, error) {
	if request.Input.Kind != "" && request.Input.Kind != convertersvc.InputUpload && request.Input.Kind != convertersvc.InputURL {
		return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest,
			msg: fmt.Sprintf("未知输入种类 %q", request.Input.Kind)}
	}
	if request.Input.Kind == convertersvc.InputURL && request.Input.URL == "" {
		return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest, msg: "input.url 不能为空"}
	}
	if request.Input.Kind == convertersvc.InputURL {
		if err := s.checkInputURL(request.Input.URL); err != nil {
			return nil, err
		}
	}
	if request.Input.Kind == convertersvc.InputUpload && len(request.Input.Bytes) == 0 {
		return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest, msg: "input.bytes 不能为空"}
	}
	if request.Output.Format == "" {
		return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest, msg: "output.format 不能为空"}
	}
	if err := convertersvc.ValidateHTMLFormat(request.Output); err != nil {
		return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest, msg: err.Error()}
	}
	// 文件名在这里就拒掉，而不是等转换跑完才失败：非法文件名是请求本身的问题，
	// 让它占一个队列位置再报 failed 是白排队。完整规则见 convertersvc。
	if err := convertersvc.ValidateOutputFileName(request.Output.FileName); err != nil {
		return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest, msg: err.Error()}
	}
	// 任务 ID 先定下来：输出目录要用它做隔离。
	id := newJobID()

	// output.dir 是 output_dir 之下的**相对**子路径，由调用方指定结果落点。
	//
	// 只接受相对路径：让调用方写绝对路径等于要求它知道服务端 output_dir 配成了
	// 什么，那是服务端自己的布局，不该成为接口契约的一部分。
	//
	// 未指定时用任务 ID 切两级子目录，每个任务独占一个目录。不隔离的话，所有
	// dir 输出的任务都往同一个目录写 "output.pdf"，而 DirSink 默认不允许覆盖：
	// 第二个任务（哪怕顺序执行）必然以"输出文件已存在"失败。切两级是为了不让
	// 这些任务目录全堆在 output_dir 一层里（见 jobDirLevels）。
	//
	// 显式指定了就不加任务 ID —— 调用方写了什么就落在什么位置。代价是并发
	// 任务若写同一目录且同名文件会撞：后者失败，错误是明确的"文件已存在"，
	// 不是静默覆盖。要避免就在 dir 或 filename 里带上区分。
	relative := strings.TrimSpace(request.Output.Dir)
	if relative == "" {
		// 缺省按 ID 切两级目录（见 jobDirLevels），扇开落点而不是让所有任务
		// 子目录堆在 output_dir 一层里。
		relative = filepath.Join(jobDirLevels(id)...)
	} else if err := validateRelativeSubdir(relative); err != nil {
		return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest,
			msg: "output.dir 非法: " + err.Error()}
	}
	request.Output.Dir = filepath.Join(s.cfg.OutputDir, relative)
	request.Output.MaxStreamBytes = s.cfg.MaxStreamBytes

	notifyTarget := ""
	var notifyEvents []string
	if request.Notify != nil && request.Notify.Target != "" {
		if _, ok := s.registry.Lookup(request.Notify.Target); !ok {
			// 未注册的目标名直接拒绝，而不是接受后在投递时才失败：
			// 调用方需要当场知道通知不会送达。
			return nil, &requestError{kind: "unknown_notify_target", status: http.StatusBadRequest,
				msg: fmt.Sprintf("未注册的通知目标 %q", request.Notify.Target)}
		}
		notifyTarget = request.Notify.Target
		notifyEvents = request.Notify.Events
		// 事件名在这里校验，而不是留着到投递时静默过滤。拼错的后果是该任务
		// 一条通知都收不到，而调用方能观察到的只有"没收到"——那是最难查的
		// 失败形态。事件集合随请求演进，旧的拼法今天合法不代表一直合法。
		if err := validateNotifyEvents(notifyEvents); err != nil {
			return nil, &requestError{kind: "invalid_request", status: http.StatusBadRequest,
				msg: "notify.events 非法: " + err.Error()}
		}
	}

	if err := s.checkRemoteTarget(&request.Output); err != nil {
		return nil, err
	}

	// 通道由服务端按格式判定，不接受调用方指定。
	lane := jobstore.Lane(s.convert.Lane(convertersvc.Spec{Input: request.Input, Output: request.Output}))
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	order := jobstore.OrderNormal
	if request.HighPriority {
		order = jobstore.OrderHigh
	}
	return &jobstore.Job{
		ID:    id,
		Lane:  lane,
		Order: order,
		From:  request.Input.Format,
		// 转换成功后会用实际落盘尺寸覆盖。URL 输入在这里只能是 0：
		// 内容要到 workers 手上才拉取，那时才知道有多大。
		InputBytes:   int64(len(request.Input.Bytes)),
		To:           request.Output.Format,
		Request:      raw,
		NotifyTarget: notifyTarget,
		NotifyEvents: notifyEvents,
		CreatedAt:    time.Now().UTC(),
	}, nil
}

// validateNotifyEvents 校验请求里的 notify.events。
//
// 接受 succeeded、failed 与通配符 *，与配置侧 notify_targets[].events 同一套
// 名字（notify.KnownEvent 是唯一的判定处）。空列表合法，表示不收窄、沿用目标
// 自己的订阅集合。
func validateNotifyEvents(events []string) error {
	for _, name := range events {
		if !notify.KnownEvent(name) {
			return fmt.Errorf("未知事件 %q，可用 %s / %s / %s",
				name, notify.EventSucceeded, notify.EventFailed, notify.EventWildcard)
		}
	}
	return nil
}

// validateRelativeSubdir 校验 output_dir 之下的相对子路径。
//
// 判据是"必须是干净的相对路径"：不是绝对路径、不含 `..` 段、不含 NUL 与
// 控制字符、长度受限。满足这些时 filepath.Join(root, rel) 落在 root 之内是
// 结构性成立的，不依赖逐个排除。
//
// 逐段检查 `..` 而不是对整个路径做一次 Rel 比较，是因为 Rel 的结果在
// Windows 上还受盘符与大小写影响，而"任何一段是 .. 就拒绝"这条规则在
// 两个平台上的行为完全一致。
func validateRelativeSubdir(rel string) error {
	if filepath.IsAbs(rel) {
		return fmt.Errorf("必须是相对路径，不能是绝对路径: %q", rel)
	}
	if strings.ContainsRune(rel, 0) {
		return fmt.Errorf("不能包含空字符")
	}
	for _, r := range rel {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("不能包含控制字符")
		}
	}
	if len(rel) > maxSubdirBytes {
		return fmt.Errorf("长度 %d 字节，超过 %d 上限", len(rel), maxSubdirBytes)
	}
	// 统一分隔符后再逐段判断，Windows 上传 a\b\..\c 也要挡住。
	normalized := strings.ReplaceAll(rel, `\`, "/")
	if normalized == "" {
		return fmt.Errorf("不能为空")
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return fmt.Errorf("不能包含 .. 段: %q", rel)
		}
	}
	return nil
}

// maxSubdirBytes 是 output.dir 的字节上限，给 output_dir 与文件名留余量。
const maxSubdirBytes = 400

// checkInputURL 在提交阶段就校验 URL 输入。
//
// 这不是对 transfer 里拨号校验的替代：那边才是权威的（校验解析后的 IP，防 DNS
// rebinding）。这里只是提前给出反馈——让调用方当场看到"这台服务不拉外部地址"，
// 而不是提交成功、轮询一圈才发现任务失败。
func (s *Server) checkInputURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return &requestError{kind: "invalid_request", status: http.StatusBadRequest, msg: "input.url 不合法: " + err.Error()}
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return &requestError{kind: "invalid_request", status: http.StatusBadRequest,
			msg: "input.url 只支持 http 与 https"}
	}
	host := parsed.Hostname()
	if host == "" {
		return &requestError{kind: "invalid_request", status: http.StatusBadRequest, msg: "input.url 缺少主机名"}
	}
	if s.allowlist == nil || s.allowlist.Empty() {
		return &requestError{kind: "url_input_disabled", status: http.StatusForbidden,
			msg: "本服务未启用 URL 输入（allow_input_url_hosts 为空），请改为上传内容"}
	}
	// 字面量 IP 走 AllowAddr，白名单条目是 CIDR 时它才认；主机名走 AllowedHost。
	// 分开是因为这两个方法的适用对象不同：对主机名做 CIDR 匹配没有意义，
	// 而 AllowedHost 对字面量 IP 一律返回 false——直接拿它判断会让
	// "allow 10.1.0.0/16" 这类受控内网配置在提交阶段就被误拒。
	if addr, err := netip.ParseAddr(host); err == nil {
		if err := s.allowlist.AllowAddr(addr); err != nil {
			return &requestError{kind: "url_not_allowed", status: http.StatusForbidden,
				msg: fmt.Sprintf("地址 %s 不可访问: %v", host, err)}
		}
		return nil
	}
	if !s.allowlist.AllowedHost(host) {
		return &requestError{kind: "url_not_allowed", status: http.StatusForbidden,
			msg: fmt.Sprintf("主机 %q 不在允许列表内", host)}
	}
	return nil
}

// handleGetJob 返回任务状态。
func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathParam(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "任务 ID 不合法")
		return
	}
	job, err := s.store.Get(id)
	if err != nil {
		s.log.Error("查询任务失败", "job", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "查询失败")
		return
	}
	if job == nil {
		writeError(w, http.StatusNotFound, "job_not_found", "任务不存在")
		return
	}
	writeJSON(w, http.StatusOK, jobView(job))
}

// handleCancelJob 取消仍在排队的任务。
func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathParam(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "任务 ID 不合法")
		return
	}
	if err := s.store.Cancel(id); err != nil {
		switch {
		case errors.Is(err, jobstore.ErrJobNotFound):
			writeError(w, http.StatusNotFound, "job_not_found", "任务不存在")
		case errors.Is(err, jobstore.ErrNotCancellable):
			// 运行中或已终结的任务取消不了，属于调用方的状态判断问题。
			writeError(w, http.StatusConflict, "not_cancellable", err.Error())
		default:
			// 数据库错误不是"不能取消"，回 409 会让调用方以为任务状态有问题。
			s.log.Error("取消任务失败", "job", id, "err", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "取消任务失败")
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "state": jobstore.StateCancelled})
}

// pathParam 读取路径参数。
func pathParam(r *http.Request, name string) (string, bool) {
	text := r.PathValue(name)
	if text == "" {
		return "", false
	}
	return text, true
}

// jobView 是对外的任务视图。不直接吐 jobstore.Job：那条记录里有原始请求体，
// 里面可能含调用方上传的内容，不该在状态查询时原样回显。
func jobView(job *jobstore.Job) map[string]any {
	view := map[string]any{
		"id":          job.ID,
		"state":       job.State,
		"lane":        job.Lane,
		"from":        job.From,
		"to":          job.To,
		"input_bytes": job.InputBytes,
		"created_at":  job.CreatedAt,
		"attempt":     job.Attempt,
	}
	// FromActual 是服务端判定的实际格式，与调用方声明的 From 分开暴露：
	// 两者在"内容与文件名不一致"时会不同。尚未判定时省略，而不是回一个
	// 会被误读成格式名的空串。
	if job.FromActual != "" {
		view["from_actual"] = job.FromActual
	}
	if !job.StartedAt.IsZero() {
		view["started_at"] = job.StartedAt
	}
	if !job.FinishedAt.IsZero() {
		view["finished_at"] = job.FinishedAt
	}
	if job.State.Terminal() {
		view["output"] = job.Output
		if job.Error != "" {
			view["error"] = job.Error
		}
	}
	return view
}

// requestError 携带 HTTP 状态与错误码的请求错误。
type requestError struct {
	kind   string
	status int
	msg    string
}

func (e *requestError) Error() string { return e.msg }

func statusForRequestError(err error) int {
	var reqErr *requestError
	if errors.As(err, &reqErr) {
		return reqErr.status
	}
	return http.StatusBadRequest
}

func codeForRequestError(err error) string {
	var reqErr *requestError
	if errors.As(err, &reqErr) {
		return reqErr.kind
	}
	return "invalid_request"
}

// statusAndCodeForConvertError 把转换阶段的错误映射成 HTTP 状态与错误码。
//
// 不能沿用 statusForRequestError 的默认 400：转换阶段的大部分失败不是
// "请求写错了"。超限是 413，超时是 504，内部进程崩溃/磁盘错误是 500；
// 统统回 400 会让调用方以为改参数就能成功，也会把服务端故障统计成客户端错误。
func statusAndCodeForConvertError(err error) (int, string) {
	var reqErr *requestError
	if errors.As(err, &reqErr) {
		return reqErr.status, reqErr.kind
	}
	switch {
	case errors.Is(err, convertersvc.ErrBadRequest):
		return http.StatusBadRequest, "invalid_request"
	case errors.Is(err, convertersvc.ErrUnsupported):
		// 415 专指请求体的媒体类型；这里也可能是输出格式或格式组合不
		// 支持，用 422 覆盖两者更准确。
		return http.StatusUnprocessableEntity, "unsupported_format"
	case errors.Is(err, convertersvc.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, "payload_too_large"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "timeout"
	default:
		return http.StatusInternalServerError, "internal_error"
	}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		status = http.StatusInternalServerError
		raw = []byte(`{"code":"internal_error","message":"响应序列化失败"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	// 任务详情和统计里含业务数据，不该被中间层缓存；令牌在请求里不代表
	// 响应可以跨调用方复用。
	w.Header().Set("Cache-Control", "no-store")
	setWriteDeadline(w, responseWriteTimeout)
	w.WriteHeader(status)
	if _, err := w.Write(raw); err != nil {
		return
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

// jobSeq 为任务 ID 提供单调递增的来源。
//
// 用时间戳而不是随机 UUID：任务 ID 会出现在日志、通知回调和调用方的状态查询
// 里，排查时能直接看出大致提交时间。发现时间戳不前进时 +1 而不是放弃，
// 保证同一进程内的 ID 严格递增。
//
// 单调不是队列排序的前提——queueKey 用独立的 CreatedAt 大端前缀，ID 只在末尾
// 做同刻 tie-break。这里的单调只是让 ID 自身有序，顺带保证唯一。
//
// 不用雪花 ID：bbolt 对数据库文件加排他锁，本服务按单节点设计（见
// internal/server/jobstore 的说明），雪花 ID 的机器位在这里无处安放——单进程下
// 进程内原子量就够，引入机器位反而多一个"怎么分配"的无解问题。
var jobSeq atomic.Uint64

// newJobID 生成任务 ID：纳秒时间戳的 base36，不带前缀。
//
// 不加 "job_" 前缀：URL 里（/v1/jobs/{id}）和目录名里都是纯噪声，前缀既不
// 参与任何校验也不提供类型信息，去掉后 ID 更短、目录更干净。
//
// base36 选它是因为字典序与数值序一致，固定长度的数字串一眼可辨，字符集在
// URL 和文件名里都安全。当前量级下固定 12 位（UnixNano 约 1.8e18，36^12 约
// 4.7e18），到 36^13 需要约 1500 年，长度不会变——目录切分依赖这个稳定性。
func newJobID() string {
	now := uint64(time.Now().UnixNano())
	for {
		prev := jobSeq.Load()
		next := now
		if next <= prev {
			next = prev + 1
		}
		if jobSeq.CompareAndSwap(prev, next) {
			return strconv.FormatUint(next, 36)
		}
	}
}

// jobShardLen 是任务目录的切分层数（取 ID 尾部字符数）。
//
// 必须取**尾部**而不是头部：头部是时间戳的高位，变化极慢——实测前 2 位字符
// 要 42 天才变一次（首字符约 4.17 年），拿它分目录等于所有任务挤在一处。
// 尾部是纳秒低位，逐任务变化，20 万任务实测能铺满 36^2=1296 个取值，最大单
// 目录占比 0.10%（理想均匀值 0.08%）。
const jobShardLen = 2

// jobDirLevels 把任务 ID 切成目录层级。
//
// 形如 "dlsk13t4bugl" -> ["gl", "dlsk13t4bu"]。调用方指定了 output.dir 时不走
// 这里——那是主动放弃了隔离，隔离没了，任务就不会都落在这棵树里。
//
// 扇出 1296 个叶子目录，每个叶子一个任务。即使 output_dir 下不加日期分层，
// 也不会出现"一个目录里几万个任务子目录"的情况。
//
// 依赖 ID 长度稳定（见 newJobID）。ID 为空或短于切分层数时原样返回，避免切出
// 空目录名——空目录名会让 filepath.Join 把它当成当前目录，产物直接落在
// output_dir 根下，正是这里要避免的情形。
func jobDirLevels(id string) []string {
	if len(id) <= jobShardLen {
		if id == "" {
			return nil
		}
		return []string{id}
	}
	split := len(id) - jobShardLen
	return []string{id[split:], id[:split]}
}

const (
	// responseWriteTimeout 是普通 JSON 响应的写超时。
	responseWriteTimeout = 60 * time.Second
)

// setWriteDeadline 在写响应前设置 deadline。
//
// 对不支持 deadline 的 ResponseWriter（例如某些测试适配器）返回错误时忽略：
// 那只是少了超时保护，不该让一个本来能成功的响应失败。
func setWriteDeadline(w http.ResponseWriter, timeout time.Duration) {
	if timeout <= 0 {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout))
}

// extendWriteDeadline 在开始写长响应前应用配置的流式写超时。
//
// 全局 WriteTimeout 不启用：它从读完请求头就开始计时，而请求体上传和同步
// 转换都可能耗时很久。等真正要写响应时旧 deadline 早已过期，客户端只会
// 收到 EOF。改为在每个响应开始写之前按用途设置 deadline。
func (s *Server) extendWriteDeadline(w http.ResponseWriter) {
	setWriteDeadline(w, s.cfg.HTTPStreamWriteTimeout.Duration())
}

// Start 监听并服务，直到 ctx 取消或监听失败。
//
// 停止时先停止接收新请求，再等在途请求结束，最后由调用方停 runner——
// 顺序反过来会让正在转换的任务被硬生生掐断。
func (s *Server) Start(ctx context.Context) error {
	server := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           s.Handler(),
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
		ReadTimeout:       s.cfg.HTTPReadTimeout.Duration(),
		ReadHeaderTimeout: 30 * time.Second,
		// 不设全局 WriteTimeout：它在读完请求头后就开始计时，会在大文件上传
		// 或同步转换还没结束时先过期。各响应在写之前自行设置 deadline。
		WriteTimeout: 0,
		IdleTimeout:  120 * time.Second,
		// net/http 自己的错误日志默认走标准库 log，会绕开结构化日志。
		ErrorLog: slog.NewLogLogger(s.log.Handler(), slog.LevelError),
	}
	errCh := make(chan error, 1)
	go func() {
		s.log.Info("开始监听", "addr", s.cfg.Listen)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()
	select {
	case <-ctx.Done():
		s.log.Info("开始优雅退出")
		// 给在途请求留出完成时间。
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			// 超时说明还有长请求没收尾。进程本来就要退出，没有更温和的手段，
			// 记下来让部署侧知道这次是硬退。
			s.log.Error("优雅退出未完成，将强制退出", "err", err)
		}
		return <-errCh
	case err := <-errCh:
		return err
	}
}

// checkRemoteTarget 校验远程输出目标。
//
// 两条规则：目标名必须已注册（否则是拿它当任意主机上传的通道），子目录不能带
// ".." 或绝对路径（否则能写到配置范围之外）。
func (s *Server) checkRemoteTarget(out *convertersvc.Output) error {
	remoteKinds := map[string]bool{
		convertersvc.OutputFTP:    true,
		convertersvc.OutputS3:     true,
		convertersvc.OutputWebDAV: true,
		convertersvc.OutputSFTP:   true,
	}
	isRemote := remoteKinds[out.Kind]
	if !isRemote {
		// 本地落点不该带 remote：给了也没地方用，静默忽略会让调用方以为自己
		// 传了远程目标、产物其实落在了本地。
		if out.Remote.Target != "" || out.Remote.Path != "" {
			return &requestError{kind: "invalid_request", status: http.StatusBadRequest,
				msg: fmt.Sprintf("output.remote 只在 output.kind 为 ftp/s3/webdav/sftp 时有效，当前是 %s", out.Kind)}
		}
		return nil
	}
	if out.Remote.Target == "" {
		return &requestError{kind: "invalid_request", status: http.StatusBadRequest,
			msg: "output.remote.target 不能为空"}
	}
	if !s.remoteTargetRegistered(out.Kind, out.Remote.Target) {
		return &requestError{kind: "unknown_remote_target", status: http.StatusBadRequest,
			msg: fmt.Sprintf("未注册的 %s 目标 %q", out.Kind, out.Remote.Target)}
	}
	if path := out.Remote.Path; path != "" {
		if err := validateRemotePath(path); err != nil {
			return &requestError{kind: "invalid_request", status: http.StatusBadRequest,
				msg: "output.remote.path 非法: " + err.Error()}
		}
	}
	return nil
}

// validateRemotePath 校验远端目标下的相对子路径。
//
// 逐段判断 `..` 而不是对整串做 Contains：`a..b/c` 是合法路径名，含 `..` 的
// 子串却会被误杀。而 ".." 作为**一段**才是穿越——这一点上 Contains 与分段
// 判断的结论正好相反，误杀比漏判更常见（文件名里带两个点的到处都是）。
//
// 远端路径不套用 validateRelativeSubdir 的单组件限制：S3 的 prefix 天然就是
// 多段的（incoming/2026/08），限制成一段会让它没法用。分段穿越与绝对路径
// 才是要挡的。
func validateRemotePath(path string) error {
	if strings.ContainsRune(path, 0) {
		return fmt.Errorf("不能包含空字符")
	}
	for _, r := range path {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("不能包含控制字符")
		}
	}
	if len(path) > maxRemotePathBytes {
		return fmt.Errorf("长度 %d 字节，超过 %d 上限", len(path), maxRemotePathBytes)
	}
	// 统一分隔符后逐段判断，两个平台上行为一致。
	normalized := strings.ReplaceAll(path, `\`, "/")
	if strings.HasPrefix(normalized, "/") {
		return fmt.Errorf("不能是绝对路径: %q", path)
	}
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return fmt.Errorf("不能包含 .. 段: %q", path)
		}
	}
	return nil
}

// maxRemotePathBytes 是 output.remote.path 的字节上限。
const maxRemotePathBytes = 500

// remoteTargetRegistered 报告目标名是否在对应注册表里。
func (s *Server) remoteTargetRegistered(kind, name string) bool {
	switch kind {
	case convertersvc.OutputFTP:
		_, ok := s.ftp[name]
		return ok
	case convertersvc.OutputS3:
		_, ok := s.s3[name]
		return ok
	case convertersvc.OutputWebDAV:
		_, ok := s.webdav[name]
		return ok
	case convertersvc.OutputSFTP:
		_, ok := s.sftp[name]
		return ok
	}
	return false
}
