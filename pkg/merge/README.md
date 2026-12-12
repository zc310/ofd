# OFD / PDF 混合合并

`pkg/merge` 按输入顺序拼接整份文档，支持 OFD、PDF 混选，输出 PDF 或单文档 OFD。
文件顺序、来源内部页序、空白页和页面尺寸按现有转换能力保留。

```go
import "github.com/zc310/ofd/pkg/merge"

err := merge.Files(ctx, []string{"first.ofd", "second.pdf", "third.ofd"}, output, merge.Options{
    Format: "pdf", // 改成 "ofd" 输出单文档 OFD
})
```

`output` 是调用方持有的 `io.Writer`；输入格式根据内容识别，不依赖文件扩展名。
`Format` 必填，可用 `pdf` 或 `ofd`，不区分大小写。单个输入也按相同流程处理。

| 目标格式 | 处理流程 |
|---|---|
| PDF | 仅将 OFD 转为 PDF，然后由 pdfcpu 合并所有 PDF。原 PDF 不经过 OFD。 |
| OFD | 仅将 PDF 转为 OFD，再复用 `pkg/creator/merge.Pages` 展平全部来源的文档体。 |

内存或随机访问输入使用 `Sources`：

```go
err := merge.Sources(ctx, []merge.Source{
    {Name: "first.ofd", Data: ofdBytes},
    {Name: "second.pdf", Reader: pdfReaderAt, Size: pdfSize},
}, output, merge.Options{Format: "ofd"})
```

每个 `Source` 必须且只能提供 `Path`、`Data`、`Reader` 之一；`Reader` 还需提供
正数 `Size`。调用期间不得修改输入；调用方的 Reader、Writer 不由库关闭。
本包直接包含 PDF 导入能力，无需额外空白导入。

## 预算与中间文件

`Limits` 的零值字段使用默认值：

| 字段 | 默认值 | 范围 |
|---|---|---|
| `MaxInputBytes` | 512 MiB | 每个原始输入及每个转换结果 |
| `MaxTotalBytes` | 1 GiB | 原始输入总量、转换后合并输入总量分别计量 |
| `MaxPages` | 100000 | 输出总页数 |

转换中间结果写入临时文件，成功、失败或取消后均清理。`TempDir` 指定父目录，
空值使用系统临时目录。无需转换时不创建中间文件。PDF 合并与 OFD 模型合并
仍需在内存中解析对象，临时文件不代表整个操作为恒定内存。

PDF→OFD 还受 `PDFImport` 自身预算约束，采用更严格的输入字节和页数限制；
默认单次 PDF 导入最多 10000 页。可通过 `PDFImport.Strict` 和 `OnDiagnostic`
控制近似转换，支持范围见 [PDF 支持清单](../../docs/PDF-SUPPORT.md)。

本包自身的预算检查可用 `errors.Is(err, merge.ErrLimitExceeded)` 识别；
底层 PDF 导入、OFD 模型合并错误保持各自错误契约。

## 权限、签名与失败处理

- 默认检查所有 OFD 文档体的 Export 声明和有效期，并在最终写出时重新检查。
  `PermissionPolicy` 复用项目统一权限策略。
- 合并及转换不保证原数字签名继续有效。输出 OFD 时，原 OFD 签名会被丢弃，
  可通过 `OnSignature` 获取处理事件；该回调不报告 PDF 签名。
- 需要保留 OFD 包结构、处理签名保留策略，使用原有
  [`pkg/creator/merge`](https://pkg.go.dev/github.com/zc310/ofd/pkg/creator/merge)。
- 当前入口处理整份文档，不提供选页、叠页或 PDF 口令参数。
- 取消原样返回 `ctx.Err()`。发生任何错误后丢弃部分输出；写文件时建议先写同目录
  临时文件，成功并关闭后再替换目标，且不要覆盖输入文件。

完整可运行示例见 [merge_test.go](merge_test.go) 的 `ExampleSources`。
