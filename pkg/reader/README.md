# reader

`github.com/zc310/ofd/pkg/reader` 提供 OFD 文档读取、页面渲染、文字提取和搜索接口。
打开一次文档后，可以复用同一个 `Reader` 浏览页面、查询资源和渲染预览。

## 读取首页文字

页面索引从 `0` 开始。`Text` 按页面绘制顺序返回文字对象，示例中每行打印一个对象。

```go
package main

import (
    "fmt"
    "log"

    "github.com/zc310/ofd/pkg/reader"
)

func main() {
    r, err := reader.Open("example.ofd")
    if err != nil {
        log.Fatal(err)
    }
    defer r.Close()

    fmt.Println("页数：", r.PageCount())
    if r.PageCount() == 0 {
        return
    }
    runs, err := r.Text(0)
    if err != nil {
        log.Print(err)
        return
    }
    for _, run := range runs {
        fmt.Println(run.Text)
    }
}
```

`Open` 接受文件路径、`[]byte`、`io.Reader` 或已完全解锁的 `crypt.View`。
可传入一组 `OpenOptions`，例如 `reader.Open(data, reader.OpenOptions{PageCacheCapacity: 8})`。
`Close` 可重复调用，调用方传入的文件等资源仍由调用方关闭。

文档禁止导出时，`Text` 返回 `reader.ErrPermissionDenied`，仍可搜索和预览页面。
`Text` 返回可独立修改的副本；缓存的元数据、嵌套切片、映射和字体字节等共享值只读，修改前需复制。

## 搜索与定位

`Search` 忽略大小写。下面的示例最多扫描 50 页，返回前 100 个命中。
两个上限分别设为 `0` 时，对应的工作量不受限。

```go
report, err := r.Search(ctx, "发票", reader.SearchOptions{
    MaxPages:   50,
    MaxResults: 100,
})
if err != nil {
    return err
}
for _, hit := range report.Results {
    fmt.Printf("第 %d 页，命中区域：%v\n", hit.Page+1, hit.Rects)
}
fmt.Printf("已扫描 %d 页，结果截断：%t\n", report.Scanned, report.Truncated)
```

`Rects` 的坐标和尺寸以毫米为单位，可用于页面高亮。要把批注、水印或印章中的文字纳入提取和搜索，
在调用前通过 `SetTextOptions` 设置 `IncludeAnnotations`、`IncludeWatermarks` 或 `IncludeSeals`。
位图印章不执行 OCR。

## 渲染与导出

以下示例将首页导出为 PNG。`ctx` 为 `context.Context`，`output` 为 `io.Writer`。
`Purpose` 留空表示预览，保存图片时使用 `PermissionExport`，打印时使用 `PermissionPrint`。

```go
err := r.RenderPage(ctx, output, 0, reader.RenderOptions{
    Format:  reader.RenderPNG,
    DPI:     144,
    Purpose: reader.PermissionExport,
})
```

- `RenderPageWithReport` 额外返回绘制统计和诊断信息。
- `RenderPages` 按指定顺序逐页调用回调。回调内不能再次调用同一个 `Reader`；
  如需保留页面字节，须在回调返回前复制。取消或失败时，已交付的页面不会回滚。
- `RenderPDF` 将指定页面写入同一份 PDF。取消时返回 `ctx.Err()`，应丢弃未写完的输出。

## 其他常用接口

| 用途 | 方法 |
| --- | --- |
| 文档信息、页面与导航 | `Info`、`Page`、`Pages`、`Outline`、`PageLinksForPage` |
| 图层与批注 | `Layers`、`SetHiddenLayers`、`AnnotationsForPage` |
| 字体与用量 | `FontList`、`Fonts`、`FontUsage`、`FontUsageAll` |
| 附件与媒体 | `Attachments`、`AttachmentData`、`Media`、`MediaData` |
| 签名与权限 | `Signatures`、`SignatureSeal`、`Permissions`、`CheckPermission` |
| 版本切换 | `Versions`、`SelectVersion` |

更多可运行示例见 [example_test.go](example_test.go)。
