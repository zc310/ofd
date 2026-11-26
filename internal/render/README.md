# 渲染内部接口

`Document` 持有文档绘制资源；调用者结束使用后必须 `Close`。页面绘制和文字查询均持有
页面租约，模板专属资源与印章使用独立资源作用域，不能按相同 Font ID 借用正文字体。

构造统一使用 `NewDocument(background, doc, dpi)`，`dpi <= 0` 使用默认 96 DPI。
指定分辨率使用 `geom.DPI(...)`；它影响离屏栅格化和替代图像选择，不改变页面物理尺寸。

`RasterizePage(page, backend, resolution, dst)` 的 `dst` 为 nil 时分配新图像，非 nil 时
复用调用方独占的 RGBA 缓冲；`RasterizePageWithReport` 的同名参数采用相同约定。
返回图片使用完毕后才能将同一缓冲用于下一页；默认转换器的文件输出和缩略图路径会复用
缓冲，允许回调留存的原尺寸图片仍独立分配。

```go
// doc 在全部绘制完成后 Close；每个并发调用使用独立缓冲。
var buffer image.RGBA
img, err := doc.RasterizePage(page, render.BackendCanvas, geom.DPI(150), &buffer)
if err != nil {
	return err
}
// 在下一次复用 buffer 前同步消费 img。
return png.Encode(output, img)
```

## 文档绘制代码导航

| 文件 | 职责 |
| --- | --- |
| `document.go` | 文档状态、构造、视图、字体回退配置与关闭管理 |
| `document_page.go` | 页面绘制入口、页面租约、可见性、预算与叠放顺序 |
| `document_layer.go` | 图层过滤、图元分发与绘制参数继承 |
| `document_annotation.go` | 注解外观、相对位置与高亮透明度 |
| `document_template.go` | 模板绘制、资源作用域与表面缓存 |
| `document_seal.go` | 印章绘制、子文档缓存与资源释放 |

图元绘制细节分别位于 `document_text*.go`、`document_path.go`、
`document_image.go` 和 `document_composite*.go`；
`document_content.go` 负责文字来源遍历，`document_text_layout.go` 负责文字布局查询。

## 文字查询

新调用统一使用返回 error 的 `QueryTextLayouts(page, TextQueryOptions)` 或
`QueryTextValues(page, TextQueryOptions)`：

- `Visibility` 控制页面图层与模板的可见性。
- `Sources` 控制注解、水印和 OFD 印章等附加来源。
- `RunIndices == nil` 表示全部；非 nil 空切片表示零个 run。
- 选择索引以相同可见性、来源策略下的完整文字流为准；重复和负索引不产生额外结果。
- 即使选择为空也检查文档、页面和加载错误，不再提供丢弃错误的静默查询方法。

## 坐标约定

页面绘制、路径、裁剪、渐变和复合图元统一使用 OFD 左上原点、X 向右、Y 向下的
毫米坐标（GB/T 33190—2016 §8.1.3—8.1.5）。canvas 后端使用 `CartesianIV`
集中转换到底层坐标，核心不再按页高翻转各个图元。

字体轮廓仍以基线为原点、Y 向上，在字形放置时适配；`RenderImage` 的图片局部空间
仍为左下原点、Y 向上，由 `layout/image` 生成放置矩阵。`DrawImage` 的位置为图片左上角。
`CurrentMatrix` 包含后端轴向转换，`RenderImage` 接收完整后端矩阵，不再乘当前变换。
单通道裁剪掩码使用图片局部空间，不属于页面坐标。

调用 `Draw`、`PageContent` 或 `NewVectorSurface` 回调时，容器平移直接使用
OFD 的 `(x,y)`，不再计算 `pageHeight-y-height`。图片分辨率需求也按同一
Y 向下 CTM 与当前上下文组合，避免外层错切时误选缩略图或低分辨率资源。

## 契约与诊断

后端契约及工厂注册以 `drawing` 为准。颜色和 SVG 场景契约归该层所有，`paint` 和
`imageasset` 依赖契约，而非契约反向依赖资源实现。SVG 场景的串行化保护在资源层完成。
核心旋转使用 `Transform`；路径文字使用 `DrawPath`，不要求后端提供专门的文字路径接口。

异常跳过和可恢复降级进入单次报告，正常隐藏、透明或裁剪为空不作为故障。
颜色缓存命中仍重放本次问题，不把其他页面的报告存入共享解析缓存。数值资源 ID 不存在时
使用 0，而非编造 ID。库内可恢复绘制问题只输出 Debug 日志，不按图元刷 Warn/Error。

`PDFDocument.Close` 幂等，重复调用返回首次关闭结果；关闭后禁止继续加入页面或大纲。
绘制表面放置使用 `layout/image` 的 `CanvasBox` 与 `BoundaryMatrix`，不重复施加源内容 CTM。
坐标与内部/外部空间依据 GB/T 33190—2016 §8.1.3—8.1.5、§13 表50。
