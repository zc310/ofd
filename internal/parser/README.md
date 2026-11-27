# parser 内部结构

本包负责 OFD 包的打开、文档索引、按需加载和签名验证。
标准模型位于 `pkg/spec`，XML 快速解析由 `internal/models` 提供，
ZIP 条目访问由 `internal/container` 提供。

| 文件 | 职责 |
| --- | --- |
| `ofd.go`、`encryption.go` | 包打开、输入限制、加密检查与 OFD 生命周期 |
| `document.go` | 文档状态及加载编排 |
| `document_pages.go`、`pagecontent.go` | 页面索引、正文及资源的按需加载 |
| `pages.go` | 页面元数据、页面访问和租约 |
| `document_cache.go` | 页面缓存、租约等待和文档缓存清理 |
| `resources.go` | 文档资源索引、资源枚举和绘制参数继承 |
| `page_resources.go` | 页资源缓存、路径解析、归属与淘汰恢复 |
| `templates.go`、`template_resources.go` | 模板缓存、页面区域继承和独立资源视图 |
| `document_metadata.go`、`annotations.go`、`versions.go` | 附属数据、注解及历史版本 |
| `document_signatures.go` | 签名索引、签名值加载、结果访问及 Relative 绑定 |
| `seals.go`、`seal_data.go` | 印章外观登记及印章数据提取 |
| `signedvalue.go`、`signedvalue_asn1.go` | 签名值模型、SES 结构和受限 ASN.1 解析 |
| `digest.go`、`verification*.go` | 引用摘要、密码学验证及证据策略 |
| `errors.go` | 可识别的解析错误类别 |

测试按对应职责放置；测试包构造复用 `fixtures_test.go` 中的 `parserTestArchive`，
解析、缓存、资源和签名的回归用例保留在本包内。

页面正文通过租约访问；页面加载失败只缓存错误，不发布部分正文或资源。
页面缓存和资源归属由 `pageCacheMu` 统一协调，清理过程等待页面租约释放。
资源、模板、附属数据和签名结果继续使用各自的锁保护。

```sh
go test ./internal/parser ./internal/render ./pkg/converter ./pkg/reader ./pkg/sign -count=1
go test -race ./internal/parser ./internal/render ./pkg/reader -count=1
go vet ./internal/parser
golangci-lint run --new-from-rev HEAD ./internal/parser
```
