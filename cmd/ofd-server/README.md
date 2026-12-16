# ofd-server

OFD 转换服务。HTTP 同步返回文件，或提交异步任务由后台队列执行并回调通知。

本目录同时含 `Dockerfile`（Ubuntu 运行镜像）与 `docker-config.json`
（镜像内置的容器默认配置）。

## 安装

需要 Go 1.27 或更高版本。提交推送到 GitHub 后，可在仓库外安装 `main` 分支版本；也可在仓库根目录安装当前检出的源码：

```bash
# 远程 main 分支
go install github.com/zc310/ofd/cmd/ofd-server@main
# 当前本地检出：在仓库根目录执行
go install ./cmd/ofd-server
```

程序安装到 `GOBIN`，未设置时为 `$(go env GOPATH)/bin`；请确保该目录位于 `PATH` 中。生产部署也可使用下方的构建或容器方式。

## 快速开始

```bash
make build-ofd-server        # 或 go build -o ofd-server ./cmd/ofd-server

export OFD_SERVER_API_KEY="$(openssl rand -hex 32)"

cat > ofd-server.json <<'EOF'
{
  "db_path":    "/var/lib/ofd-server/jobs.db",
  "output_dir": "/var/lib/ofd-server/out"
}
EOF

./ofd-server --check-config -c ofd-server.json   # 先校验配置
./ofd-server -c ofd-server.json
./ofd-server --version                            # 打印版本号
```

不指定 `listen` 时默认监听 `:9705`。`db_path`、`output_dir` 与令牌必填。
令牌建议走 `OFD_SERVER_API_KEY` 环境变量而不是写进配置文件：
`/proc/<pid>/environ` 对同用户可读，而配置文件常常是 0644 跟着镜像和备份
走一圈。写在配置里用 `api_key` 也行。

提交一次转换。`output.kind` 决定它是同步还是异步。先看最简单的同步形态——
`stream` 直接把产物作为响应体返回：

```bash
AUTH="Authorization: Bearer $OFD_SERVER_API_KEY"

python3 - <<'PY' > req.json
import base64, json
data = open("sample.ofd", "rb").read()
print(json.dumps({
    "input":  {"kind": "upload", "file_name": "a.ofd",
               "bytes": base64.b64encode(data).decode()},
    "output": {"kind": "stream", "format": "pdf"},
}))
PY

# 响应体就是 PDF 本身；另有 X-Ofd-Job-Id 响应头可供事后查询
curl -sS -H "$AUTH" -X POST --data-binary @req.json \
     http://127.0.0.1:9705/v1/convert -o result.pdf
```

把 `"kind": "stream"` 换成 `"kind": "dir"` 就走异步：提交立即返回 `202` 与任务
ID，转换在后台队列执行，结果落在 `output_dir/<ID 末 2 位>/<ID 剩余段>/`：

```bash
ID=$(curl -sS -H "$AUTH" -X POST --data-binary @req.json \
     http://127.0.0.1:9705/v1/convert | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')

curl -sS -H "$AUTH" "http://127.0.0.1:9705/v1/jobs/$ID"
```

## API

### OpenAPI 与在线文档

启动服务后访问 `http://127.0.0.1:9705/docs/`，可查看 OpenAPI 3.1 文档并在线调用接口。
Swagger UI 的 CSS、JS 和图标来自 `github.com/swaggo/files/v2`，随程序打包，
仓库中没有对应的 `docs/` 实体目录，内网或离线部署无需访问 CDN。
`GET /openapi.json` 提供机器可读规范，可导入 Apifox、Postman 或用于生成客户端；
`HEAD /openapi.json` 可查询响应头。规范的 `info.version` 来自程序发行版本。

文档页面和规范免认证，只包含接口定义，不含部署的令牌、目标地址或凭据。
调用业务接口前，在页面的 **Authorize** 中填写 Bearer 令牌（只填令牌，不加 `Bearer `
前缀），或填写 `X-OFD-Api-Key`，两种方式任选一种。页面刷新后不保留认证信息。

上传文件可选择 `multipart/form-data`：`file` 选择文件，`request` 填写 JSON 文本，
例如 `{"output":{"kind":"stream","format":"pdf"}}` 同步下载，
或 `{"output":{"kind":"dir","format":"pdf"}}` 异步提交。
使用 `application/octet-stream` 时必须在 query 的 `to` 中填写输出格式。
`input_file_name` 请填写实际文件名，或用 `input_format` 显式声明格式；两者都省略时，
裸上传仅能通过魔数识别 OFD/PDF。下载完整产物时，`Range` 请求头保持为空。
query 的条件必填关系无法完整由 OpenAPI 表达，生成的客户端也需要按提交方式处理；
同步响应是文件，异步响应是任务 JSON，需要按 `200` / `202` 区分。

规范同时描述异步任务的 webhook 接收协议。接收端由调用方实现，地址和密钥由部署方
预先配置；文档中的 webhook 不是本服务上的可调用路径。
规范源文件为本目录的 `openapi.yaml`，接口变化时与 README 和契约测试同步维护。

### 认证

`/v1/*` 需要 Bearer 令牌，两种传递方式等价：

```
Authorization: Bearer <api_key>     # 命令行与脚本
X-OFD-Api-Key: <api_key>            # 浏览器页面
```

请求体里的 `input.file_name` 与 `output.file_name` 是本接口自己的字段，与
`multipart/form-data` 表单里的 `filename` 无关——后者是 HTML 规范定的名字，
两者不通用。

`/healthz` 与 `/readyz` 不需要令牌：kubelet 与负载均衡器不持有业务令牌，
挡掉它们只会让健康检查一直失败、容器被反复重启。

令牌比较用 `crypto/subtle.ConstantTimeCompare`，逐字节提前返回的写法会把
密钥前缀的信息泄进响应时间。

### 请求 ID 与访问日志

每个响应都带 `X-Request-Id`。调用方传入合法值（1–128 个可见 ASCII 字符）时
原样复用，否则服务端生成随机 ID。访问日志记录方法、路径、状态码、耗时、响应
字节数与同一个 `request_id`，排查一次请求时可直接用它在日志里定位。

### `GET /v1/jobs`

分页列出任务，需要令牌。按任务 ID 倒序，即大致按提交时间从新到旧。

| 参数     | 说明                                                        |
|----------|-------------------------------------------------------------|
| `state`  | 可选：`queued` / `running` / `succeeded` / `failed` / `cancelled` |
| `lane`   | 可选：`fast` / `heavy`                                      |
| `limit`  | 可选，默认 50，最大 200                                     |
| `cursor` | 上一页响应里的 `next_cursor`，不透明字符串                  |

```jsonc
{
  "jobs": [ /* 与 GET /v1/jobs/{id} 相同结构 */ ],
  "count": 50,
  "next_cursor": "…"  // 没有更多时省略
}
```

列表直接扫描任务 bucket 并在内存里过滤，没有维护额外的时间索引。任务按
`retention` 清理，默认保留 7 天，因此扫描量有界；需要长期明细请用通知或外部
归档，不应把列表接口当全量导出。

### `GET /v1/formats`

返回服务实际支持的输入与输出格式，需要令牌。格式来自转换库注册表和服务端配置的外部路由。
配置外部路由时，`external_routes` 列出相应输入扩展名；仅由外部路由提供的输入格式
通过 `output_formats` 标明可用目标为 PDF/OFD。已有输入格式仍可使用其内置转换能力，
其中命中外部路由的 PDF/OFD 转换优先执行外部命令。

```jsonc
{
  "input":  [{"name":"ofd","extensions":[".ofd"],"mime":"application/ofd","kind":"document"}],
  "output": [{"name":"pdf","extensions":[".pdf"],"mime":"application/pdf","kind":"document","stream":true}]
}
```

`stream` 只对输出格式有意义：逐页图像格式必须落盘，不能用同步 `stream`。

### `GET /v1/stats`

转换量统计的 JSON 视图，需要令牌。与 `/metrics` 同源不同形——同一个 jobstore
计数渲染成两种格式，所以两边数字必然一致，可以互相对账。

```jsonc
{
  "started_at": "2026-09-29T03:16:49Z",  // 服务启动时刻
  "uptime_seconds": 8,                   // 到本次抓取的运行时长
  "since": "2026-09-29T03:16:55Z",       // 首次记账时间；没有转换时省略
  "note": "口径说明，字段含义见下",
  "totals": {
    "conversions": 2,                 // 计入统计的终态任务数
    "succeeded": 2,
    "failed": 0,
    "input_bytes": 4738,
    "output_bytes": 523537
  },
  "queue": {                          // 抓取瞬间的瞬时值，与上面的累计值不是一回事
    "queued": 0,                      // 含重试退避中的任务
    "running": 0,
    "workers": {"fast": 4, "heavy": 1, "notify": 4}
  },
  "formats": [                        // 按 输入格式 -> 输出格式 分组
    {"from": "ofd", "to": "pdf", "conversions": 1, "succeeded": 1, "failed": 0,
     "input_bytes": 4738, "output_bytes": 249961}
  ]
}
```

`started_at` 与 `since` 要一起看：服务重启后 `started_at` 会变而 `since` 不变，
两者相差很大就说明这些累计数字跨过了重启——既没被清零，也不是新起的一段。
只看 `conversions` 是看不出这一点的。

`uptime_seconds` 在每次抓取时现算，不是启动时算好的定值。

几条容易读错的口径，都写在响应的 `note` 字段里：

- **计数是累计值，不受 `retention` 影响。** 任务记录会被清理，计数独立存放，
  所以"总转换量"真的是自服务启动以来的总量，不是"最近 N 天"。
- **`conversions` 不含已取消的任务。** `Cancel` 绕过了记账——取消的任务没进
  转换。所以 `conversions` 也不等于提交总数，提交总数服务端不留存。
- **`from` 用服务端判定的实际格式**，不是调用方声明的值。失败任务没走到判定
  格式那步，归为 `unknown`，并带 `label_unknown: true` 标记以便与真实格式
  区分，排序时排在最后。
- **`formats[].input_bytes` 是该输入格式的总输入量**，不是这一条转换路径的量。
  输入字节只按 `from` 索引，所以同一 `from` 的多行会重复计入，各行相加大于
  `totals.input_bytes`。这是口径的已知代价，不是 bug；`output_bytes` 则是精确的。
- **`input_bytes` 是"实际读入的字节"**，不是"提交的字节"。URL 输入的转换如果
  失败，这部分记为 0。
- `formats` 始终是空数组而非 `null`，调用方可以直接遍历。

### `GET /metrics`

Prometheus 文本格式（`text/plain; version=0.0.4`），需要令牌。

本服务自己的累计计数：

| 指标                     | 类型    | 标签                  | 含义                                            |
|--------------------------|---------|-----------------------|-------------------------------------------------|
| `ofd_conversions_total`  | counter | `from`, `to`, `state` | 到达终态的转换任务数                            |
| `ofd_input_bytes_total`  | counter | `from`                | 输入字节总量                                    |
| `ofd_output_bytes_total` | counter | `from`, `to`          | 输出字节总量                                    |
| `ofd_queue_depth`        | gauge   | `state`               | 未终结任务数（`queued` / `running`）            |
| `ofd_queue_depth_by_lane`| gauge   | `lane`, `state`       | 按通道拆开的未终结任务数                       |
| `ofd_workers`            | gauge   | `lane`                | 各通道 worker 数（`fast` / `heavy` / `notify`） |
| `ofd_conversion_duration_seconds` | histogram | `lane`, `from`, `to`, `state` | 每次转换尝试的耗时（秒）             |
| `ofd_notifications_total`| counter | `target`, `event`, `result` | 通知投递尝试次数（`success` / `failure`） |
| `ofd_server_info`        | gauge   | `version`, `go_version` | 服务版本与运行时版本，值恒为 1               |

外加 Go 运行时与进程指标：`go_goroutines`、`go_threads`、
`go_memstats_*`、`go_gc_duration_seconds`（summary）、`go_info`、
`process_cpu_seconds_total`、`process_resident_memory_bytes`、
`process_open_fds`、`process_max_fds`、`process_start_time_seconds`。
关键指标名与 `client_golang` 的 collector 对齐，现成的 Grafana Go 面板可以
直接查询。

**计数独立于任务记录存在。** 终态任务会按 `retention` 清理，如果计数从
任务表现算，清理后数值会往下掉——Prometheus 的 counter 一旦出现下降，
`rate()` 与 `increase()` 产出的就是错值，而且不报错。所以计数落在
bbolt 的独立 bucket，在任务进入终态的同一个事务里累加，不参与清理。

`ofd_queue_depth{state="queued"}` **包含处于重试退避中的任务**：那些任务状态
是 `queued` 但躺在 delayed 队列里，还没进通道队列。只数通道队列的话，一次大规模
失败重试期间深度会显示为 0——而那正是最需要告警的时候。

队列深度不扫全部任务：`queued` 直接数两条通道队列和 delayed 队列的键，
`running` 才走状态索引前缀扫描，而其数量受 worker 数约束。delayed 任务需要读
`lane` 字段，用窄结构体解码，不会把任务记录里的上传内容一并解出来。刻意不维护
"计数器自增自减"——那需要每个状态迁移点都记得同步，漏一处就是永久性错误数字
且不报错。

`ofd_queue_depth_by_lane` 按通道拆开，因为快路径与重路径的 worker 数、任务成本
都不同：只看总数会把 LibreOffice 堵住和文本转换排队混成同一个告警。

`ofd_workers` 是为了让深度可判读：`ofd_queue_depth_by_lane{state="running",lane=...}`
除以对应 lane 的 `ofd_workers` 才是利用率。深度 50 本身说明不了问题——并发配 4
还是 50 完全不同。

`ofd_conversion_duration_seconds` 记录每次转换尝试，`state` 是这次尝试的结果；
失败后重试会产生 `failed` 样本，最终成功的任务另有一条 `succeeded` 样本。`from`
用实际输入格式，失败尝试尚未判定时归为 `unknown`。

`ofd_notifications_total` 同样按尝试计数：一次可重试失败会先记 `failure`，重试
成功后再记 `success`。它统计的是投递动作，不是“最终送达的任务数”。

这三组内存指标在进程重启后归零；`ofd_conversions_total` 等来自 jobstore 的累计
计数跨重启保留。

队列深度与累计计数是两个生命周期不同的量：计数跨重启累计，深度每次抓取现算。
两者在同一个读事务里取得，抓取结果不会出现"计数已加、深度还没减"的撕裂状态；
读事务失败时整个 `/metrics` 返回 500，而不是输出可能误导告警的 0。

`from` 标签用服务端判定的实际格式，不是调用方声明的值。失败任务没有实际
格式（转换没跑到判定那步），统一归到 `unknown`——不用声明值补，否则
"没判出来"和"判成这个格式"会混成一类。

所有指标标签都来自有限集合（格式、通道、状态、目标名、事件、结果）。基数一旦
随任务数或文件名增长就是几百万条 series，这是把 Prometheus 和本服务一起拖垮
的标准做法。单任务明细在 `GET /v1/jobs/{id}`。

进程级指标从 `/proc` 读，非 Linux 或读不到时**不输出该指标**而不是让整个
端点失败。输出缺失与值为 0 在 Prometheus 里是两件事，前者显示成 `no data`，
后者会显示成"资源用光了"。

Prometheus 采集配置示例：

```yaml
scrape_configs:
  - job_name: ofd-server
    scrape_interval: 30s
    static_configs:
      - targets: ['ofd-server:9705']
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/ofd-api-key
```

### `POST /v1/convert`

`output.kind` 省略或为 `stream` 时同步转换，返回 `200` 与文件内容；
`dir`、`ftp`、`s3`、`webdav`、`sftp` 则异步受理，返回 `202` 与任务 ID，后台执行转换。

```jsonc
{
  "input": {
    "kind": "upload",          // "upload" | "url"
    "file_name": "a.ofd",
    "bytes": "<base64>",      // kind=upload 时必填
    "format": "ofd",          // 可选。显式声明输入格式
    "url": "https://…/a.ofd"  // kind=url 时必填
  },
  "output": {
    "kind": "stream",         // "stream" | "dir"
    "format": "html",         // 也支持 ofd、pdf、text、markdown、docx、图片等
    "html_format": "webp",    // 仅 HTML 输出可选；省略时为 png
    "dir": "out/sub",        // 可选，配置的 output_dir 之下的相对子路径
    "file_name": "INV-2026-0815",  // 可选，产物文件名的基名，不含扩展名
    "remote": {"target": "minio", "path": "incoming/2026/08"}  // 仅远端 kind
  },
  "notify": { "target": "erp" },
  "high_priority": false
}
```

#### `input.kind`

支持以下两种输入类型：

| `kind`   | 必填字段             | 说明                                                                                                      |
|----------|----------------------|-----------------------------------------------------------------------------------------------------------|
| `upload` | `file_name`、`bytes` | 上传文件内容；`bytes` 为 Base64 编码。省略 `kind` 时按 `upload` 处理。                                    |
| `url`    | `url`                | 由服务端下载远程文件；需在服务配置中设置 `allow_input_url_hosts`，否则请求返回 `403 url_input_disabled`。 |

两种类型都可以提供可选的 `format` 字段，显式声明输入格式；省略时由服务端识别。
输入扩展名为 `.xps` 时识别为 XPS，由 `xpstopdf` 转换为 PDF；输出 `format: "ofd"` 时
继续转换为 OFD。服务镜像已内置该工具，
自定义部署可通过 `xpstopdf_path` 指定路径。
`upload` 请求不使用 `url` 字段，`url` 请求不使用 `file_name` 和 `bytes` 字段。
URL 输入仅接受白名单允许的 HTTP/HTTPS 主机，配置方式见[URL 输入默认关闭](#url-输入默认关闭)。

#### `output.kind`

`output.kind` 支持以下输出类型：

| `kind`   | 返回方式 | 产物位置          | 说明                                                             |
|----------|----------|-------------------|------------------------------------------------------------------|
| `stream` | `200`    | 不落盘            | 同步转换，直接将单个产物写入响应体；省略 `kind` 时按此类型处理。 |
| `dir`    | `202`    | 本地 `output_dir` | 异步转换，产物写入本地目录，可通过任务内容接口取回。             |
| `ftp`    | `202`    | FTP/FTPS          | 异步上传到服务端已配置的 FTP 目标。                              |
| `s3`     | `202`    | S3 兼容对象存储   | 异步上传到服务端已配置的 S3 目标。                               |
| `webdav` | `202`    | WebDAV            | 异步上传到服务端已配置的 WebDAV 目标。                           |
| `sftp`   | `202`    | SFTP              | 异步上传到服务端已配置的 SFTP 目标。                             |

远程输出类型都需要通过 `output.remote.target` 指定服务端已注册的目标名。
`stream` 仅适用于可以生成单个文件的输出格式，逐页图像格式应使用 `dir` 或远程输出。
详细规则见下文 [`stream` 是同步的，`dir` 才是异步的](#stream-是同步的dir-才是异步的)。

OFD 转 HTML 时，`output.html_format` 可选择 `png`、`jpg`、`webp` 或 `svg`，
默认 `png`。WebP 使用固定质量 90 的有损编码并保留透明通道；HTML 文字层仍可搜索。
独立 WebP 输出使用 `output.format: "webp"`，按页输出到目录或远端目标。

#### 提交方式

除 JSON 外，`POST /v1/convert` 还接受两种更适合大文件的请求体：

| `Content-Type`         | 说明                                                                 |
|------------------------|----------------------------------------------------------------------|
| `application/json`     | 默认方式，`input.bytes` 为 base64。                                  |
| `multipart/form-data`  | `request` 字段放上述 JSON；文件放在 `file` 或 `input` part。         |
| `application/octet-stream` | 请求体就是文件，输出参数放 query。                               |

multipart 示例：

```bash
curl -sS -H "$AUTH" \
     -F 'request={"output":{"kind":"dir","format":"pdf"}};type=application/json' \
     -F 'file=@sample.ofd' \
     http://127.0.0.1:9705/v1/convert
```

裸上传用 query 指定最少参数；未写 `kind` 时与 JSON 一样默认 `stream`，异步请显式
加 `kind=dir`：

```bash
curl -sS -H "$AUTH" -H 'Content-Type: application/octet-stream' \
     --data-binary @sample.ofd \
     'http://127.0.0.1:9705/v1/convert?to=pdf&kind=dir&file_name=result'
```

支持的 query 参数：`to`（必填，输出格式）、`kind`、`html_format`、`file_name`、`dir`、
`input_format`、`input_file_name`、`remote_target`、`remote_path`、
`notify_target`、`notify_events`（逗号分隔）、`high_priority`。复杂通知、
远端目标或显式指定输入格式时，建议改用 JSON 或 multipart 的 `request` 字段。

不带 `Content-Type` 仍按 JSON 解析，保持旧调用方兼容。

#### `Idempotency-Key`

异步提交可带 `Idempotency-Key` 请求头（1–128 个可见 ASCII 字符）。同一个键
配同一个规范化请求时，服务端返回原任务，不重复入队，并在响应加
`Idempotent-Replayed: true`。同一个键配不同请求返回 `409 idempotency_conflict`。

幂等键只覆盖异步提交；`output.kind=stream` 带这个头会返回 `400`，因为流式响应
无法回放。任务被 `retention` 清理或 `DELETE /v1/jobs/{id}` 删除后，旧键随之失效，
可以重新使用。

`max_queue_depth` 大于 0 时，排队任务达到上限会返回 `429 queue_full` 并带
`Retry-After: 1`。已受理任务的重试不受入口上限影响。

`input.bytes` 用 base64（JSON 里的 `[]byte` 标准编码）。注意 base64 会让
请求体膨胀约 33%，`max_upload_bytes` 要按原始文档大小留够余量。

响应：

  ```json
  {"id":"1a2b3c9d","state":"queued","lane":"fast","to":"pdf",
   "created_at":"…","status_url":"/v1/jobs/1a2b3c9d"}
  ```

  任务 ID 是**纳秒时间戳的 base36，不带前缀**。选时间戳
  而不是随机 UUID：ID 会出现在日志、通知回调和状态查询里，排查时能直接看出大致
  提交时间。当前量级下固定 12 位，`base36` 的字典序与数值
  序一致。

  ### `GET /v1/jobs/{id}`

  ```json
  {"id":"1a2b3c9d","state":"succeeded","lane":"fast","from":"ofd",
   "to":"pdf","attempt":1,"created_at":"…","started_at":"…","finished_at":"…",
   "from_actual":"ofd","input_bytes":4738,
   "output":{"kind":"stream","path":"output.pdf","size":11350}}
  ```

  失败时多一个 `error` 字段。终态才有 `output` 与 `error`。

  `from_actual` 是服务端解析后判定的输入格式，与调用方声明的 `from` 分开记。
  两者会不一致：输入格式由服务端解析、不采信文件名（见下文），而 `from` 恰好
  是那个声明值——一个 OFD 内容配了 `.html` 文件名的任务，声明是 html、实际是
  ofd。统计按实际格式归类，否则口径会被声明值污染。

  `input_bytes` 取输入落盘后的实际尺寸，覆盖上传与 URL 两种来源：提交时先记已
  收到的字节数，转换成功后用落盘尺寸覆盖，因此上传失败的任务也有值。URL 输入
  在下载失败时为 0，那时确实没有拿到完整内容。

  这两个字段属于任务记录，会随 `retention` 一起清理，只覆盖保留期内的任务。
  要做跨清理周期的累计统计，用 `/metrics` 的计数器（不参与清理）。

### `GET /v1/jobs/{id}/content`

取回 `dir` 输出的产物，需要令牌。

| 用法                | 返回                                           |
|---------------------|------------------------------------------------|
| `/content`          | 恰好一个产物时返回该文件；多个产物时打包成 zip |
| `/content?name=xxx` | 返回指定的某个产物                             |
| `HEAD /content`     | 与 GET 相同的状态和响应头，不返回响应体        |

响应头带 `Content-Type`（按扩展名查转换库的格式注册表）、`Content-Disposition`
与 `Cache-Control: no-store`。产物不该被中间层缓存：任务同名重跑后内容会变，
而 URL 不变。

多文件先在临时目录中完整生成 ZIP，再以文件流发送，不在内存里缓冲。归档中的
文件缺失、读取失败或单项超过 1 GiB 上限时，整个请求失败，不会返回缺项或被截断
的 ZIP；临时归档会在响应结束后删除。

**只服务本地 `dir` 产物。** `stream` 的内容在提交响应里当场给完了、不落盘，
没有可取的东西（`409` 并提示改用 `dir`）；远端目标的产物在 FTP/S3/WebDAV/SFTP
上，由那边的存储负责，本服务不回源（`409` 并在消息里给出远端位置）。

`name` 必须在该任务记录的 `output.files` 里精确匹配，不能直接拼到目录上。
`output.dir` 允许指向共享目录（显式指定时不追加任务 ID），同一个目录里可能躺着
别的任务的产物——按记录清单匹配既挡了 `../` 穿越，也挡了跨任务读取。清单是转换
结束时由服务端写下的，调用方改不动。

产物目录还要落在当前配置的 `output_dir` 之下。防的是"配置被改过"：把
`output_dir` 指到别处之后，历史任务记录的路径仍然有效，但已不在新配置范围内，
不该继续可读。

错误码：

| 状态  | 场景                                                        |
|-------|-------------------------------------------------------------|
| `401` | 缺令牌                                                      |
| `404` | 任务不存在；`name` 不在产物清单内；文件已被外部清理         |
| `409` | 任务未到终态；终态不是 `succeeded`；产物不是本地 `dir` 输出 |

单文件产物支持 `Range`、`If-Range`、`If-Modified-Since` 等标准请求头，
可用于断点续传；多文件 ZIP 归档在响应前生成，不支持 Range。

### `POST /v1/jobs/{id}/cancel`

取消**仍在排队**的任务，返回 `200`。已运行（正在转换）或已终结的任务返回
`409`：正在跑的任务正占着外部进程，中途杀掉只会留下半截输出。

### `DELETE /v1/jobs/{id}`

删除一个**已终结**的任务记录，需要令牌，成功返回 `204`。排队中或运行中的任务
返回 `409 job_not_finished`，避免删掉正在写产物的记录。

本地 `dir` 产物按任务记录里的 `output.files` 清单逐个删除，不递归删除目录；
显式共享的 `output.dir` 里其它任务的产物不会被误删。FTP/S3/WebDAV/SFTP 上的
远端产物**不删除**：那属于外部存储的生命周期，服务端不应替对方做决定。

删除后任务查询返回 `404`，对应幂等键也随记录一起清理。重复删除返回 `404`。
`/v1/stats` 与 `/metrics` 的累计计数不随删除回退；它们本来就是历史累计量。

### `GET /healthz` / `GET /readyz`

存活与就绪探针。`readyz` 返回 `503` 表示尚未就绪；服务运行期间会检查任务库
是否仍可读，数据库关闭或所在磁盘不可用时会回 `503`。

### 错误响应

统一形状：`{"code":"…","message":"…"}`。常见 `code`：

| code                    | HTTP | 含义                           |
|-------------------------|------|--------------------------------|
| `invalid_request`       | 400  | 请求体或参数不合法             |
| `url_input_disabled`    | 403  | 未配置 `allow_input_url_hosts` |
| `url_not_allowed`       | 403  | 主机/地址不在允许列表内        |
| `unknown_notify_target` | 400  | 通知目标未注册                 |
| `payload_too_large`     | 413  | 请求体或转换结果超过大小限制   |
| `unsupported_format`    | 422  | 不支持声明的输入/输出格式      |
| `timeout`               | 504  | 转换超时                       |
| `job_not_found`         | 404  | 任务不存在                     |
| `job_not_finished`      | 409  | 任务未到终态，不能删除         |
| `not_cancellable`       | 409  | 任务运行中或已终结             |
| `queue_full`            | 429  | 排队任务达到 `max_queue_depth` |
| `idempotency_conflict`  | 409  | 同一个幂等键用于不同请求       |
| `method_not_allowed`    | 405  | 方法不匹配，响应带 `Allow` 头  |
| `internal_error`        | 500  | 服务内部错误                   |

## 配置

完整示例见 `example-config.json`。`DisallowUnknownFields` 是开的：配置里的
拼写错误会直接报 `unknown field`，而不是静默用默认值——后者表现为"服务起来了
但参数没生效"，排查起来很费时间。

| 字段                           | 默认                 | 说明                                                     |
|--------------------------------|----------------------|----------------------------------------------------------|
| `listen`                       | `:9705`              | 监听地址，host 为空表示所有网卡                          |
| `api_key`                      | **必填**             | 访问 `/v1/*` 的 Bearer 令牌；也可用 `OFD_SERVER_API_KEY` |
| `db_path`                      | **必填**             | bbolt 任务库                                             |
| `temp_dir`                     | `$TMPDIR/ofd-server` | 转换期间的临时目录                                       |
| `output_dir`                   | **必填**             | 结果根目录                                               |
| `log_level`                    | `info`               | `debug`/`info`/`warn`/`error`                            |
| `log_dir`                      | 空（只写 stdout）    | 日志目录，自动创建。空表示不落文件                       |
| `log_file`                     | `ofd-server.log`     | `log_dir` 下的文件名                                     |
| `log_max_size_mb`              | 100                  | 单文件大小上限，超过即轮转                               |
| `log_max_backups`              | 10                   | 保留的历史文件个数                                       |
| `log_max_age_days`             | 30                   | 历史日志保留天数                                         |
| `log_compress`                 | `false`              | 是否 gzip 压缩轮转出的历史日志                           |
| `log_to_stdout`                | 跟着 `log_dir` 走    | 是否同时写标准输出，见下                                 |
| `max_upload_bytes`             | 64 MiB               | 请求体上限                                               |
| `max_stream_bytes`             | 64 MiB               | stream 输出内存上限                                      |
| `max_queue_depth`              | 0（不限）            | 排队任务上限，超过时新提交返回 `429`                     |
| `http_read_timeout`            | `10m`                | 读取完整请求体的超时，覆盖大文件慢速上传                 |
| `http_stream_write_timeout`    | `10m`                | 同步转换/产物下载开始写响应后的超时                       |
| `fast_workers`                 | 4                    | 快速通道并发                                             |
| `heavy_workers`                | 1                    | 重通道并发，见下                                         |
| `notify_workers`               | 4                    | 通知投递并发                                             |
| `job_timeout`                  | 0（不限）            | 单次转换超时                                             |
| `max_job_attempts`             | 0（不重试）          | 任务自动重试次数                                         |
| `job_retry_backoff`            | `5s`                 | 首次重试的等待时长，之后按次数指数翻倍                   |
| `retention`                    | 168h                 | 终态任务保留时长                                         |
| `allow_input_url_hosts`        | `[]`                 | URL 输入白名单，**默认关闭**                             |
| `url_timeout`                  | 30s                  | 拉取远程输入的超时                                       |
| `notify_targets`               | `{}`                 | 预注册通知目标                                           |
| `ftp_targets`                  | `{}`                 | 预注册 FTP/FTPS 目标                                     |
| `s3_targets`                   | `{}`                 | 预注册 S3 兼容目标（MinIO/AWS/Ceph/RustFS/SeaweedFS 等） |
| `webdav_targets`               | `{}`                 | 预注册 WebDAV 目标                                       |
| `allow_insecure_ftp`           | `false`              | 允许明文 FTP                                             |
| `allow_insecure_s3`            | `false`              | 允许 http 的对象存储                                     |
| `soffice_path` / `chrome_path` / `xpstopdf_path` | 自动探测 | 外部转换程序路径                         |
| `external_converter_config`    | 空（关闭）           | 外部命令转换路由的 YAML 文件，见下                       |
| `ocr`                          | 关闭                 | 图片转 OFD 的 OCR 后端，见下                             |
| `pdf_max_operations`         | 1,000,000,000         | PDF→OFD 处理量上限，0 使用默认值                      |
| `chrome_no_sandbox`            | `false`              | 给 Chrome 加 `--no-sandbox`；容器内非 root 运行时需要    |

环境变量可覆盖 `listen`、`db_path`、`temp_dir`、`output_dir`、`log_level`、
`max_upload_bytes`（前缀 `OFD_SERVER_`）；`OFD_SERVER_OCR_API_KEY` 覆盖 OCR 密钥。配置里没有的项不要靠环境变量补，
它们不会被校验。

### 外部命令转 PDF 和 OFD

服务端可以使用与 `ofd-converter --config` 相同的 YAML 配置，按输入扩展名调用本机程序生成 PDF，
并可继续转换为 OFD。例如，在服务配置中添加：

```json
{"external_converter_config": "converters.yaml"}
```

在同一目录下创建 `converters.yaml`：

```yaml
providers:
  calibre:
    command: ebook-convert
    args: ['{input}', '{output}']
    timeout: 120s
    max_concurrency: 1
routes:
  .epub: calibre
  .mobi: calibre
```

安装配置中指定的程序后，用 `--check-config -c ofd-server.json` 检查配置，再启动服务。
相对 YAML 路径以服务 JSON 配置文件所在目录为基准。服务启动时读取一次 YAML；
修改后需重启。配置检查验证文件和路由内容，程序是否存在、可执行及其依赖是否齐全在转换时检查。
命令的路径、参数和占位符约定见
[ofd-converter 外部命令配置](../ofd-converter/README.md#配置外部命令生成-pdf-或-ofd)。
命令以服务账户执行，配置和脚本应由部署方管理；容器部署需要将程序、依赖和配置放入镜像或挂载，
并确保服务账户有读取和执行权限。

调用方使用现有接口上传文件，设置 `input.file_name`（如 `book.epub`）或
`input.format`（如 `epub`），并将 `output.format` 设为 `pdf` 或 `ofd`。JSON、multipart、
裸上传和 URL 输入均可使用；URL 输入仍须符合白名单，且需提供文件名或显式格式。
服务只把收到的单个输入文件写入临时目录，不会自动提供原文件的相邻资源。
显式格式优先于文件名，匹配忽略大小写及扩展名前导点。命中的外部路由优先于内置转换，
未命中时使用内置转换；`.pdf` 和 `.ofd` 不能配置为外部输入路由。
后端必须生成 PDF：PDF 输出直接返回校验后的文件，OFD 输出继续经过 PDF→OFD，
受 `pdf_max_operations` 等现有 PDF 导入限制约束。

新提交的同步和异步外部转换都进入 `heavy` 通道。任务通道在提交时固定：重启时改变
路由后，之前已排队的任务仍使用原通道。同一服务实例的所有请求共享每个后端的
`max_concurrency`，0 或省略表示后端不额外限流；该额度独立于同步和异步各自的通道并发。
后端 `timeout` 未设置时默认为 2 分钟，从获得后端额度后开始计算；
等待额度和整个转换过程还受请求取消与 `job_timeout` 约束。

### 图片 OCR

默认 `ocr.mode` 为 `off`，图片转 OFD 只嵌入图片。设置 `tesseract` 或 `http`
后，所有图片（PNG、JPEG、TIFF，包括 ZIP 图片包内的图片）转 OFD 的任务生成不可见、可搜索的文字层；
这不是对已有 OFD/PDF 扫描件执行 OCR 的通用开关。识别失败时转换失败，不静默降级。
开启 OCR 的图片导入在同步、异步请求中都走 `heavy` 通道，不占用普通转换的 `fast` 槽位。

本机模式需要安装 Tesseract 和所选语言包，容器镜像已安装常用语言包：

```json
{"ocr":{"mode":"tesseract","language":"chi_sim+eng","tesseract_path":""}}
```

`tesseract_path` 为空时从 PATH 查找，`language` 默认为 `chi_sim+eng`。
本机识别的临时 PNG 写入服务的 `temp_dir`，识别结束后删除。
远程模式示例：

```json
{"ocr":{"mode":"http","endpoint":"https://ocr.example.com/recognize","language":"chi_sim+eng","max_concurrency":4,"timeout":"60s"}}
```

可用 `ocr.api_key` 或环境变量 `OFD_SERVER_OCR_API_KEY` 设置 Bearer 令牌，
环境变量优先。注意 HTTP 明文会暴露图片和令牌；生产环境应使用 HTTPS。
`max_concurrency` 为整个服务实例同时进行的 OCR HTTP 请求上限，0 或省略时为 4；
`timeout` 是单次 HTTP 请求超时，0 或省略时为 60 秒，不包含等待并发额度的时间；
等待受任务取消及任务整体超时约束。远程请求不跟随重定向。

远程服务需实现项目协议：POST 请求体为 PNG，`Content-Type: image/png`，
`X-OCR-Language` 为语言，响应示例：

```json
{"width":120,"height":80,"blocks":[{"text":"文字","x":10,"y":10,"width":50,"height":20,"confidence":99}]}
```

坐标单位为像素、原点在左上角，置信度范围为 0–100；宽高可省略，提供时必须与输入一致。

### ZIP 图片包转 OFD

上传 `.zip` 文件或显式设置 `input.format` 为 `zip`，服务会将其中的 PNG、JPEG、
TIFF 合成一份 OFD；JSON、multipart 和裸上传均支持，OCR 沿用服务的 `ocr` 配置。
默认关闭 OCR 时只嵌入图片；开启后逐页识别，任务进入 `heavy` 通道。
ZIP 入口只接受实际 ZIP 内容，不回退为普通图片；PNG/JPEG/TIFF 入口也不会自动解包 ZIP。

```bash
curl -sS -H "$AUTH" -H 'Content-Type: application/octet-stream' \
  --data-binary @scans.zip \
  'http://localhost:9705/v1/convert?input_format=zip&to=ofd' \
  -o scans.ofd
```

页序规则固定，不提供按时间排序：

- 按**完整相对路径自然排序**，数字段按数值比较，例如 `1.png、2.png、10.png`。
- 其余字符按 UTF-8 字节比较，区分大小写，不使用中文拼音或系统区域设置。
  数值相等时继续比较后续片段；完整比较相等时按原始路径打破平局，例如 `01.png` 在 `1.png` 前。
- 递归处理子目录；多页 TIFF 按文件内页序在该文件位置连续展开。
- 不使用 ZIP 条目顺序、修改时间或 EXIF 拍摄时间决定页码。
- 忽略目录、任意层级隐藏文件/目录、`__MACOSX` 和非图片文件，不递归解压嵌套 ZIP。
- 按扩展名选取图片后，还会校验实际解码格式，只接受 PNG/JPEG/经典 TIFF；
  GIF、BMP 等即使改名为 `.png`、`.jpg` 或 `.tiff` 也会失败，避免静默丢失动画帧。
- 危险或非规范路径、重复路径（区分大小写）、符号链接等特殊文件会导致任务失败。
  没有可用图片或任一图片损坏也会失败，不静默漏页；任务错误包含相关图片路径，
  解码/识别阶段的错误还包含文件内页码。

固定资源上限：输入 ZIP 512 MiB、条目 10,000 个、单条解压 64 MiB、累计解压 512 MiB、
总页数 1,000、单页 1 亿像素、全部页面合计 2.5 亿像素。忽略项也计入条目数和声明的
解压字节预算；读取图片时还会检查实际解压量和 ZIP 校验和。HTTP 上传另受
`max_upload_bytes` 限制，stream 产物另受 `max_stream_bytes` 限制。
条目数限制在目录解析时生效，同时检查普通 ZIP/ZIP64 的声明数与实际数，
不先建立整个归档的路径索引再判断超限。

Go 调用方需空白导入 `pkg/converter/import/zip`，然后使用
`converter.Convert(ctx, "zip", "ofd", input, output, ...)`。
直接使用图片导入包时，调用 `image.ConvertZIP`，可通过
`WithMaxArchiveEntries`、`WithMaxEntryBytes`、`WithMaxTotalBytes` 设置归档限制。

## Docker

`Dockerfile` 默认使用 `ubuntu:latest` 运行镜像，LibreOffice 版本随其软件源更新，已装 LibreOffice（Office 文档）、
Chrome（HTML）和 `xpstopdf`（XPS），heavy 通道开箱可用。
镜像中的 WebP 编码使用系统 `libwebp`；常规 Go 构建使用纯 Go 编码器。
两种编码器的压缩结果和体积可能不同，均使用有损质量 90。

```bash
docker build -f cmd/ofd-server/Dockerfile -t ofd-server:0.1.2 .

docker run -d --name ofd-server -p 9705:9705 \
  -e OFD_SERVER_API_KEY="$(openssl rand -hex 32)" \
  -v ofd-data:/var/lib/ofd-server \
  -v ofd-logs:/var/log/ofd-server \
  -v ofd-tmp:/var/tmp/ofd-server \
  -v "$PWD/ofd-server.json:/etc/ofd-server/config.json:ro" \
  ofd-server:0.1.2
```

镜像内置的 `docker-config.json` 把 `api_key` 留空，所以不给令牌容器会直接
拒绝启动。这是刻意的：内置一个占位符等于随镜像发布一把公开的钥匙。

镜像内已预置一份无凭据的 `docker-config.json`；挂载自己的配置即可覆盖，
不挂也能跑（仅本机目录输出，无远程目标）。arm64 主机加
`--platform linux/arm64`。

三个卷都要保留：数据库在 `/var/lib/ofd-server`（丢了会丢在途任务），
产物在 `/var/lib/ofd-server/out`，日志与临时文件分别在自己的卷里。临时目录
按任务隔离，删卷不影响结果，但会影响正在跑的转换。

镜像以 `ofd` 用户（uid 10001）运行，因此有两处和裸机部署不同：

- `chrome_no_sandbox` 默认为 `true`。Chrome 沙箱依赖 user namespace，
  容器默认不给，而 `chromedp` 只在进程 uid 为 0 时自动补 `--no-sandbox`。
  不开这个开关，HTML 任务会在 Chrome 启动阶段直接失败。代价是 Chrome 失去
  沙箱隔离，只应在容器边界内使用。
- `log_to_stdout` 默认为 `true`，日志交给 docker/journald 收集。lumberjack
  轮转文件同时开启会重复写，且在日志目录只读时启动即失败。

镜像里的字体是渲染质量的硬依赖，不是体积负担：`fonts-noto-cjk` 缺失时中文
会渲染为空白，而任务仍然成功——排版和字宽计算都正常，只有字形画不出来，
从日志上看不出来。`fonts-liberation` 补的是 Arial / Times New Roman /
Courier New 的 metric 兼容替代，OFD 文档大量引用这些字体名。
`fonts-wqy-microhei` 对应默认系统字体候选里显式列出的 `WenQuanYi Micro Hei`，
`fonts-wqy-zenhei` 作为额外的中文兜底。

镜像还内置 [hanzi-fonts](https://github.com/zispace/hanzi-fonts) v1.0 的
`doc-foundertype.zip`、`doc-zhongyi-etc.zip` 和 `latin-fonts.zip`，
安装到 `/usr/local/share/fonts/hanzi-fonts`，供非 root 用户读取，并刷新 fontconfig 缓存。
构建时下载并校验各包的 SHA-256；可通过 `--build-arg HANZI_FONTS_VERSION=...`
及对应的 `HANZI_FONTS_SHA256_FOUNDER`、`HANZI_FONTS_SHA256_ZHONGYI`、
`HANZI_FONTS_SHA256_LATIN` 参数一起更新版本与校验值。
字体版权属于原作者（字体厂商），使用或分发镜像时（特别是商用）请确认各字体的授权及相关限制；
从该仓库下载并不代表已获得商用或再分发授权。

## 退出码

| 退出码 | 含义                                                                                                                                |
|--------|-------------------------------------------------------------------------------------------------------------------------------------|
| `0`    | `--help` 输出帮助后退出；`--check-config` 校验通过；服务收到 `SIGINT`/`SIGTERM` 并完成优雅退出（最多等 20 秒）                      |
| `1`    | 启动或运行失败：配置读不到或非法、必填项缺失（如 `api_key` 为空）、日志目录不可写、数据目录建不了、任务库打不开、监听地址绑定失败等 |
| `2`    | 命令行参数错误：未知参数，或 `-c/--config` 后面缺少参数值                                                                           |

`2` 与 `1` 的界线是「命令行要不要改」：`2` 只由参数解析产生，进程还没读配置、
没建目录、没开库；`1` 一律发生在启动阶段，错误信息里包含具体路径或配置项，
`--check-config` 会把它们原样打印出来（注意 `--check-config` 仍会真的创建日志目录、
输出目录与临时目录，并打开/关闭任务库，不能拿 example-config.json 里的 `/var`、
`/tmp` 绝对路径直接试）。

服务运行期间的转换失败**不影响进程退出码**：单个任务失败只体现在任务状态、错误
信息和通知回调里，进程继续接受请求。退出码只描述这个进程自己的启动与退出。

## 注意事项

### 输入格式由服务端解析，不采信调用方的文件名

转换库靠扩展名区分 `docx`/`xlsx`/`pptx`/`html`，而这些格式的魔数分不开
（docx 和 xlsx 都是 ZIP 容器）。所以扩展名是**必需的**输入信息，但也正因如此
它不能随便信：一个 OFD 内容配 `.html` 名字就会被送进 HTML 导入器。

本服务的做法是先由服务端解析出可信格式（显式 `input.format` > 扩展名 >
魔数），再用该格式的规范扩展名给临时文件命名，转换库的输入路径由服务端生成。
魔数只能分出 OFD 与 PDF，分不出来时要求显式声明，不猜。

支持 `csv` / `tsv` 输入并使用纯 Go 表格导入，默认 UTF-8、首行表头、自动列宽和跨页重复表头；
可以转为 OFD 或经 OFD 输出 PDF。中文需要服务运行环境有可用中文字体，转换时会嵌入输出。
HTTP 请求使用默认 CSV/TSV 导入设置；编码、字体等高级配置目前通过 Go API 设置。
支持范围见 [CSV/TSV 支持清单](../../docs/CSV-SUPPORT.md)。

`eml` / `svg` 输入通过服务机器的 Chrome/Chromium 转为 PDF 或 OFD，进入 `heavy` 通道；
纸张、方向、浏览器路径和超时沿用已有选项。EML 展示邮件头、正文、CID 图片和附件清单，
OFD 输出还嵌入原附件，供阅读器下载；
SVG 使用自包含资源并等比放入纸张。OFD→SVG 输出仍使用 Go 的 `fast` 通道。
范围见 [EML](../../docs/EML-SUPPORT.md)、[SVG](../../docs/SVG-SUPPORT.md) 支持清单。

### 产物文件名

`output.file_name` 指定产物文件名的**基名**，扩展名由 `output.format` 决定：

| `file_name`        | `format` | 产物名                                 |
|--------------------|----------|----------------------------------------|
| 不填               | `pdf`    | `output.pdf`                           |
| `INV-2026-0815`    | `pdf`    | `INV-2026-0815.pdf`                    |
| `report.final.pdf` | `pdf`    | `report.final.pdf`（不重复追加扩展名） |
| `report.final`     | `pdf`    | `report.final.pdf`（基名可含点）       |
| 不填               | `png`    | `page-0001.png`、`page-0002.png`……     |
| `thumb`            | `png`    | `thumb-0001.png`、`thumb-0002.png`……   |

给基名而不是完整文件名，是因为扩展名本就由格式决定：让调用方也能指定就多了一处
可能自相矛盾的地方（声明 `pdf` 却起名 `.txt`）。逐页输出时基名替换 `page` 段、
页号保留。

产物名出现在 `GET /v1/jobs/{id}` 的 `output.files` 里，逐页输出会有多项。只报
目录等于让调用方自己猜名字或去列目录，那正是这个字段要解决的问题。

**文件名必须是单个路径组件**：不含 `/`、`\`、NUL、不是 `.` 或 `..`、不含控制
字符、基名不超过 200 字节。违反这些的请求在提交阶段就返回 `400`，不会占队列
位置。完整路径仍由服务端决定（`output_dir` 之下、每个任务一个子目录），任务
隔离不受影响。

### `stream` 是同步的，`dir` 才是异步的

`output.kind` 决定接口语义，不只是换个落点：

| kind     | 状态码 | 响应体   | 产物落点                               |
|----------|--------|----------|----------------------------------------|
| `stream` | `200`  | 产物字节 | 不落盘                                 |
| `dir`    | `202`  | 任务 ID  | `output_dir/<ID 末 2 位>/<ID 剩余段>/` |
| 远端目标 | `202`  | 任务 ID  | 由目标方存储管                         |

`kind` **省略时等同 `stream`**，大小写与首尾空白不敏感（`"STREAM"`、`" dir "` 也
认）。判定在提交阶段完成，因此省略 `kind` 与写 `kind: "stream"` 的响应完全一致。
未知的 `kind` 在提交阶段返回 `400`，不会入队。

图像格式不能走 `stream`（逐页输出塞不进单文件），这种组合——包括省略 `kind`
时的 `png`——同样在提交阶段返回 `400`，提示改用 `dir`。

`stream` 必须同步：它的产物只在内存里，异步提交的结果没有任何人能取到——任务
照样记为 `succeeded`、`size` 照样报得出来，但内容随内存里的 `Result` 一起丢掉，
转换被完整执行一遍而产出为零。

同步转换由请求自己执行，并发上限取该通道的 `fast_workers` / `heavy_workers`；
满了返回 `503` 加 `Retry-After`，而不是让调用方挂在连接上等。它不共用异步任务的
worker 池，因此两种请求互相限制不了对方的 CPU 占用。好处是客户端断连能直接取消
转换，不必再起一个监视协程。

同步转换照样写任务记录，所以 `GET /v1/jobs/{id}` 与 `GET /v1/stats` 都不会漏掉
它。响应头带 `X-Ofd-Job-Id` 与 `X-Ofd-Took-Ms`。

**同步转换不发通知**：结果已经在响应里了，再回调一次没有意义。`dir` 与远端目标
仍按配置投递通知。

失败时直接返回 `4xx`/`5xx` 与错误体，而不是 `202` 再去轮询；任务记录仍写成
`failed`，所以统计里的失败数包含同步转换。客户端主动断开记为 `cancelled` 而非
`failed`——那不是转换失败，混在一起会让失败率虚高。

### 图像格式不能用 `stream` 输出

`png`/`jpeg`/`svg` 等是逐页输出，塞不进单文件流。这类请求返回 `400`，提示改用
`output.kind: "dir"`。与其悄悄只给第一页，不如当场报错。

### `dir` 输出按任务隔离到子目录

未指定 `output.dir` 时，结果落在 `<output_dir>/<ID 末 2 位>/<ID 剩余段>/`。目录是
每个任务独占的——所有任务共用一个目录写 `output.pdf` 的话，第二个任务（哪怕顺序
执行）就会因为不允许覆盖而失败，并发时更会互相抢文件名。

切两级是**按 ID 尾部**切的（`1a2b3c9d` → `8d/1a2b3c9`），扇出 36² = 1296 个叶子
目录。取尾部而不是头部是有原因的：头部是纳秒时间戳的高位，变化极慢——实测前 2 位
字符要 42 天才变一次，拿它分目录等于所有任务落进同一处。尾部逐任务变化，20 万任务
实测铺满 1296 个取值，最大单目录占比 0.10%。

**显式指定 `output.dir` 就用调用方写的路径，任务 ID 不再拼进去**，隔离也就没有了：
落点是 `<output_dir>/<output.dir>`，多个任务写同一目录时按上面的规则撞名。要既
共享目录又避免相撞，就在 `output.dir`（或 `file_name`）里带上区分。

目录不会被自动清理。`retention` 只清任务记录，不删产物。需要回收得靠外部的
定时任务或卷的生命周期策略。

要注意**回收只能按文件时间，不能按任务**：`retention`（默认 7 天）到期后任务
记录被清掉，此后无法从服务侧判断某个文件属于哪个任务。所以外部清理只能用
mtime，且要留出足够长的时间窗——按 mtime 删和按"最后一次修改"判断是同一件事，
一个正在转换的任务的产物也在被写。

需要长期留存、或本来就有归档要求的，就直接用远端输出目标：产物落在
S3/FTP/SFTP/WebDAV 上，服务端不碰，生命周期由那边的存储策略管。

### 通道由服务端判定，请求里的 `lane` 会被拒绝

`fast` 是纯 Go 的 OFD 解析与 PDF/文本/Markdown/图像输出；`heavy` 是需要拉起
外部进程的（Office 走 LibreOffice、HTML/MHTML 走 Chrome、XPS 走 `xpstopdf`，或命中配置的外部路由）以及 URL 输入
（耗时由对端决定）。开启 OCR 的图片导入也进入 `heavy`，包括本机识别和 HTTP 识别。
两者各有独立的 worker 数。

`heavy_workers` 默认 1，使用外部转换程序的任务可能占用几百 MB 内存。
调高之前先算一下容器的内存余量。

通道写进任务记录供队列分派，提交后不可改——事后改会让已入队的任务和实际执行的
资源池对不上。

请求体里的 `lane` 会被**拒绝**（`400`）而不是被忽略。静默忽略会让调用方以为
自己拿到了 heavy 优先级、实际走了 fast，这种"看起来生效了"的偏差比直接报错
难查得多。同理，请求体里的未知字段一律报错——包括把 `file_name` 拼错的情况：
那会让任务照常成功、产物名安静地退回 `output.pdf`。

JSON 字段名区分大小写；同一对象中的重复字段以及顶层 JSON 后的尾随内容都会被拒绝。
配置文件采用相同的严格解析规则。客户端应使用约定的 snake_case 字段名，每个字段只写一次。

### URL 输入默认关闭

`allow_input_url_hosts` 为空时 `input.kind: "url"` 一律返回 403。这是默认值，
不是"配置出错后的降级"。

白名单支持精确主机、`*.example.com` 子域通配、CIDR 与单个 IP。检查分两层：

- **提交时**只做准入判断（主机在不在名单内），让调用方当场拿到 403，而不是
  提交成功、轮询一圈才发现失败。字面量 IP 走 `AllowAddr`、主机名走
  `AllowedHost`——两者适用对象不同，混用会让 `10.0.0.0/8` 这类受控内网配置在
  提交阶段被误拒。
- **拨号时**才是权威检查：校验 DNS 解析后的**实际 IP**，防 DNS rebinding。

通配符不接受 `*.com`、`*.co.uk` 这类过宽的顶级域。

两个已知的边界，配置时注意：

- 白名单里的 CIDR **优先于**敏感网段黑名单。所以显式写 `0.0.0.0/0` 会放行
  `169.254.169.254`。这是"受控内网放行"的一部分，属于运维自己的决定，但要清楚
  自己在做什么。
- 白名单**只管主机**。目标站点的重定向每跳仍会重新校验，因此不会绕过限制；但
  重定向会把原始地址泄露给第三方，所以 `AllowRedirect` 默认关闭。

### 远程输出：FTP / S3 / WebDAV

除 `stream` 与 `dir`，还可以直接上传到远程存储（FTP、S3、WebDAV、SFTP），结果不落本地磁盘：

```jsonc
"output": {
  "kind": "ftp",        // "ftp" | "s3" | "webdav" | "sftp"
  "format": "pdf",
  "file_name": "INV-2026-0815",   // 可选，基名
  // 四个协议共用同一组字段：kind 已经表明用哪种协议，再按协议分字段是冗余的，
  // 而且调用方无法从字段名判断该填哪个。
  "remote": {
    "target": "archive",         // 必须是服务端已注册的目标名
    "path": "2026/09/28"         // 已注册目标下的子路径，可选
  }
}
```

`path` 的含义由目标自身的配置决定：FTP/SFTP/WebDAV 是远端 `base_dir`，S3 是
桶内 prefix。调用方不必、也无法区分。

**`target` 必须已注册**：地址、桶、凭据只存在于服务端配置里，调用方能给的只是
一个名字。如果让请求带地址，它就能被当作往任意主机上传数据的通道。

`remote` 只在 `kind` 为远端类型时有效。本地落点（`stream` / `dir`）带上它会被
拒绝，而不是静默忽略——静默忽略会让人以为产物传上了远端、其实落在本地。

逐页图像格式（`png` 等）在远程输出下同样按页分文件，命名为
`page-0001.png`、`page-0002.png`……

共同规则：

- `path` 不能是绝对路径、不能含 `..` 段。`path.Join` 会把 `..` 规整掉，所以这个
  检查必须发生在拼接**之前**，否则输出会静默落到配置范围之外。检查是**逐段**
  判断而不是整串匹配 `..`：`v1.2`、`a..b` 这类合法名字带两个点是常事，整串匹配
  会把它们一起误杀。
- 默认不覆盖同名文件/对象。要覆盖需显式 `overwrite: true`。
- 单文件大小受 `max_bytes` 限制，单位为字节，`0` 表示使用默认的 64 MiB 上限。
  限制在转换写入阶段和远端上传阶段都会执行：超限会尽早失败，不会先把完整产物
  缓存在内存中再上传——远端往往是别人的机器。

连接复用：

FTP 与 SFTP 的连接由**连接池**持有，挂在注册目标上，`WithBaseDir` 派生的子目录
实例共享它。逐任务重连的开销是 TLS/SSH 握手加认证往返，在远端可能几百毫秒；
逐页输出几百个文件时，逐任务重连的代价不可接受。

取用时先**探活**（FTP `NOOP`、SFTP `Getwd`，各一次控制通道往返），
失败就丢弃重建。这一点必须在上传**之前**：连接空闲久了会被服务端关闭，
若照发，调用方会在写到一半时才遇到坏连接——那时 `io.Reader` 已经被读掉一截，
没法重放，会变成静默的数据损坏而不是一个干净的错误。

失败时连接一律丢弃而不归还：它可能已处于半坏状态，放回池里只会让下一个
任务在写到一半时才暴露问题。

空闲连接由定时清扫器回收（默认 30s 一轮），超过 `idle_ttl` 的直接断开。
主动回收而不是等下次取用时才发现，是因为连接不占进程资源也在占服务端的会话表。

相关配置（`ftp_targets` 与 `sftp_targets` 各自一份）：

| 字段       | 默认 | 含义                         |
|------------|------|------------------------------|
| `max_idle` | `2`  | 空闲连接上限，超出的直接断开 |
| `idle_ttl` | `2m` | 连接最多空闲多久             |

`idle_ttl` 应比服务端的会话空闲超时**短**，这样回收是我们主动做的。

派生实例的 `Close()` 不会关闭共享池——一个任务收尾时把池关掉，会连带掐掉正在
上传的其它任务。只有注册目标（配置里声明的那个）才关池。

各自的安全取舍：

**FTP/FTPS**

- 默认要求 TLS（`insecure: false`）。明文 FTP 的账号密码在链路上没有任何保护，
  必须显式声明 `insecure: true`，而且还要在配置里打开 `allow_insecure_ftp`；
  启动时会记一条 WARN。
- 不信任 PASV 回报的地址。被动模式下服务器会告诉客户端"把数据连到这个地址"，
  照着连就等于让一个被攻陷的 FTP 服务器把服务的数据流引到内网任意地址。代价是
  少数配置了 PASV 外部地址的服务器用不了。
- `implicit` 区分隐式/显式 FTPS。多数部署是显式（先读 220 再 `AUTH TLS`），
  保持默认即可。
- 少数服务器没实现 EPSV（客户端默认优先试它），需要时强制走 PASV。

**S3 兼容对象存储**

实现基于 `minio-go` 的标准 S3 API（SigV4），不绑定厂商私有接口。AWS S3 是商业
服务；常见的开源自建实现：

- [MinIO](https://github.com/minio/minio)：社区版已归档（只读），存量部署仍可接入。
- [Ceph RGW](https://github.com/ceph/ceph)：Ceph 的 S3 对象网关。
- [RustFS](https://github.com/rustfs/rustfs)：S3 兼容对象存储。
- [SeaweedFS](https://github.com/seaweedfs/seaweedfs)：使用其 `weed s3` 网关。
- [Garage](https://github.com/deuxfleurs-org/garage)：GitHub 镜像；
  [主仓](https://git.deuxfleurs.fr/Deuxfleurs/garage) 在 GitLab。

以上实现都按标准 S3 API 接入；本项目未在 CI 中对每个实现逐一做端到端验证，
上线前请用实际端点跑一遍上传、同名对象探测和回滚删除。

- `endpoint` 填 S3 API 地址，不是管理控制台。AWS S3 要填 `region`；自建实现通常
  可留空，留空时 `minio-go` 会先查桶区域，所以网关需要支持 `GetBucketLocation`。
- 用到的接口是 `HEAD Object`、`PUT Object`、`DELETE Object` 和按前缀写入；桶必须
  已存在，本服务不负责建桶。未知长度的上传会使用流式 SigV4（`aws-chunked`），
  网关必须支持该编码，否则上传会在写入阶段失败。
- `secure: true` 走 https。S3 的签名本身防篡改，但流量与凭据仍是明文，http 需要
  显式打开 `allow_insecure_s3`。
- 上传前先探测对象是否存在（不允许覆盖时）。认证或网络失败不会被当成"不存在"
  ——那会让覆盖检查变成假阳性，然后去覆盖别人的数据。

**WebDAV**

- 跑在 HTTP 上，强制 https（回环地址豁免，仅供本地联调）。
- 远端路径是相对 endpoint 根的，**不带前导斜杠**；这与 FTP 相反，远端 FTP 的
  `/results` 与 `results` 确实不是一回事。
- 写入用分块传输（长度未知时），大小限制由 reader 兜着。

**SFTP**

自动登录完全支持——SSH 本身没有交互式登录的概念，交互提示只对人工敲密码有意义。
三种方式按推荐程度排：

| 方式               | 密钥存放     | 说明                                            |
|--------------------|--------------|-------------------------------------------------|
| `agent_socket`     | 不进配置文件 | 最干净：私钥与已解密的口令都由 agent 持有       |
| `private_key_file` | 文件路径     | 主流做法；私钥加密时用 `private_key_passphrase` |
| `password`         | 配置文件     | 内网临时可用。配置文件里的口令等同于明文存储    |

私钥加密但没配 `private_key_passphrase` 时连接会失败并明确提示——这是有意的：
不想把口令写进配置文件，就该走 `agent_socket`。

**主机密钥校验是 SFTP 独有的开关，也是它相对明文 FTP 的核心安全优势。**
SSH 靠 host key 识别对方；只连不管的话，攻击者可以在中间人位置冒充服务器，
拿到私钥或口令、读到全部内容，而连接照样"成功"。因此：

- `host_key_sha256`：写死指纹（`ssh-keygen` 打印的那个）。最严格，推荐。
- `host_key_file`：读 OpenSSH 的 `known_hosts`。
- `insecure_ignore_host_key: true`：跳过校验。必须显式声明，启动时记 WARN。

**三者都不配时服务直接拒绝启动**，而不是退回"跳过校验"——那正是最容易出事
的情况，配置校验会把它拦下来。

其他：
- 远端路径是绝对路径，`base_dir` 的前导斜杠会被保留（与 WebDAV 相反——
  gowebdav 要相对路径，sftp 要绝对路径）。
- 超限时已写入远端的半个文件会被删除。留着截断的文件比删掉更糟：调用方看到
  文件存在就会去取，取到的是残缺内容。

### 不要往一个目录里堆太多文件

这是部署时最容易踩、也最难在开发阶段暴露的问题：**单个目录（或单个对象前缀）下的
文件数量要有上限**，不要让所有产物落在同一处。合理做法是按日期、业务或租户分层，
例如 `path` 给到 `2026/09/30/erp`，而不是让几千个文件都挂在 `archive` 根下。

先看放大倍数——一次任务产出多少文件，取决于输出格式：

| 输出格式         | 产物                                      |
|------------------|-------------------------------------------|
| `pdf`/`txt`/...  | 单文件                                    |
| `png`/`jpeg`/... | **每页一个文件**，1000 页就是 1000 个文件 |

`dir` 输出**没有**指定 `output.dir` 时按任务隔离到 `<output_dir>/<ID 末 2 位>/<ID
剩余段>/`（见上一节）；显式指定了则以调用方的路径为准，任务 ID 不再拼进去，多个
任务可能落进同一个目录。但**一个任务内部的逐页输出始终没有再分目录**：一份千页文档转 PNG，
几千个 `page-*.png` 仍然挤在同一个目录里。远端输出同理，`path` 相同就是同一个
目录/前缀。

代价分两类，本地与对象存储的表现不同，但都随文件数上升：

**本地文件系统**（`dir` 输出，或 FTP/SFTP/WebDAV 落在普通磁盘上）。目录的查找与
创建代价都随条目数上升，条目累积到很大之后，`readdir`、按名查找、创建新文件都会
明显变慢。平时几百个文件看不出来，攒到很多之后备份、`ls`、清理脚本会一起变慢。

**S3 兼容对象存储（含 MinIO）**。S3 本身没有真正的目录，`path` 只是前缀，
但**后端要为前缀维护索引**：同一前缀下的对象越多，列举和取元数据越慢。MinIO
尤其明显——单机部署时所有元数据集中在一份索引里，某个前缀堆到大量对象后，
列举该前缀会拖慢整个实例的操作，磁盘 IO 和内存都会被占住。这不是本服务的实现
问题，是 MinIO 的架构决定的，但症状会先出现在这个服务上，所以要提前规划目录层级。

顺带一提，FTP/SFTP/WebDAV 的**目录层级也有成本**，方向正好相反：建目录是每级一次
往返（FTP 每级一次 `MakeDir`，已存在时还要再列一次目录以区分 550；SFTP 与 WebDAV
每级一次 `MkdirAll`），4 级路径乘 200 个文件就是 800 次纯网络往返。本服务按 Sink
实例记住已建目录来消掉这部分重复，粒度是单个任务——所以层级也不宜过深，
够用即可。

实践上：把 `path` 当成有层级的路径来设计（`年/月/日/业务`），逐页输出量大时
再在末尾加一层页码段或按页分桶；定期把历史产物按生命周期策略下沉或归档，别让
任何一个目录无限增长。


### 通知是 at-least-once，接收方必须幂等

投递语义是"至少一次"。超时等服务端无法判定结果的场景下，接收方可能收到重复
请求。每条通知带稳定的 `X-OFD-Delivery` 头，**按它去重**。签名形如
`v1=<hex>`，覆盖 `v1.<时间戳>.<请求体>`，接收方用同一密钥重算并常量时间比较；
时间戳让同一份请求体无法被无限期重放。

回调只接受预注册的目标名，URL 与密钥留在服务端。配置校验强制 `https`，
回环地址豁免（仅供本地联调）。**正式环境务必配 `secret`**：没有它接收方无法
验证来源，任何人都能伪造回调。

### `notify.events` 收窄本任务要收的事件

```jsonc
"notify": {"target": "erp", "events": ["failed"]}   // 这个任务只报失败
"notify": {"target": "erp"}                          // 留空：不收窄
"notify": {"target": "erp", "events": ["*"]}        // 等同留空
```

事件名只有 `succeeded`、`failed` 与通配符 `*`，与配置侧
`notify_targets[].events` 同一套名字。**拼错在提交阶段返回 `400`**——否则这个
任务会一条通知都收不到，而调用方能观察到的只有"没收到"。

两处是**取交集**，不是覆盖：请求侧只能在目标愿意收的范围里再收窄，不会把
`notify_targets[].events` 显式拒掉的事件放回来。典型用法是回调地址属于下游
系统、调用方管不了服务端的 `notify_targets`，但需要「这批任务只报失败、那一批
全报」。

`cancelled` 的任务不发通知（取消走 `Cancel` 绕过记账），所以可订阅的事件只有
上面两个。

通知目标未注册时提交阶段就返回 400——调用方需要当场知道通知不会送达。
投递失败时，不可重试的（4xx、目标失效）一次就判死，可重试的（5xx、408、429、
网络错误）按指数退避重试，超过 `MaxAttempts` 转为 `abandoned` 等人工处理。

### 任务默认不自动重试

`max_job_attempts` 默认 0。因为转换大多确定性：参数错误、格式不支持、超限都
不会因为重试而变好，这些直接判死。只有超时、崩溃、磁盘瞬时不足这类才值得重试，
配置后才生效，且按指数退避（不 `sleep`——那会占住一个 worker）。

### 单节点部署

bbolt 对数据库文件加排他锁，**同一文件只能由一个进程打开**。多副本需要换
SQLite 或外部队列。

进程崩溃时留在 `running` / `inflight` 的记录会在下次启动时自动重新排队。

### 日志

日志是 JSON 行格式。**配了 `log_dir` 就只写文件，不配就只写 stdout**——两处
都写等于每行日志序列化一次、写两次，既没有额外信息也白花 I/O。确实需要两处时
（比如容器里收 stdout，同时本地留档），显式设 `log_to_stdout: true`，此时用
`io.MultiWriter` 扇出，每行只序列化一次。

轮转由 `lumberjack` 负责。服务要长跑，日志不切迟早把磁盘写满，而磁盘写满的
表现是任务静默失败，比服务直接挂掉更难查。

容器部署下通常不配 `log_dir`：runtime 收集 stdout 才是正路，`kubectl logs`
直接看，不需要额外配文件采集。落文件适合裸机部署或需要留存审计的场景。

`log_to_stdout` 用指针类型，是为了区分"未设"和"显式关掉"——`bool` 的零值
是 `false`，配上"配了目录就不写 stdout"的默认就正好反了。

一个出口都不留（`log_to_stdout: false` 且不配 `log_dir`）会在启动时报错：
日志被静默丢弃比启动失败更难排查。`--check-config` 也会检查这一项。

### 其他

- 转换过程中输入总是落盘一次（LibreOffice、Chrome 都需要真实文件路径），
  临时目录在任务结束时清理。
- 状态查询**不回显原始请求体**，里面可能有调用方上传的内容。
- 服务不返回 `Server` 头。
- 处理函数里的 panic 会被兜住并返回 500，不会拖垮进程。
- 不支持 32 位构建（`knroy/go-xml` 的限制，与本服务无关）。
- 图像输出用 Canvas 后端时不需要外部程序；`soffice`/`chromium` 只有在
  实际处理 Office 或 HTML 时才需要存在。

## 目录

| 路径                           | 职责                                                         |
|--------------------------------|--------------------------------------------------------------|
| `cmd/ofd-server`               | HTTP 层与配置                                                |
| `internal/server/runner`       | 编排：双通道 worker、任务与通知循环                          |
| `internal/server/convertersvc` | 单次转换；输入格式解析、通道判定                             |
| `internal/server/jobstore`     | bbolt 任务队列、延迟重试、通知队列                           |
| `internal/server/notify`       | 预注册目标投递、HMAC 签名                                    |
| `internal/server/transfer`     | Source/Sink（内存、文件、HTTP、目录、FTP、S3、WebDAV、SFTP） |
| `internal/server/allowlist`    | URL 输入白名单与地址策略                                     |
