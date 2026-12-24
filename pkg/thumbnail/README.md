# 缩略图生成

`pkg/thumbnail` 从 OFD 文档首页、ZIP 包中的第一张可解码图片或单张图片生成 PNG 缩略图。
`cmd/ofd-thumbnailer` 使用本包实现 Linux 桌面缩略图命令；本包本身可跨平台调用。

## 用法

```go
img, err := thumbnail.Render(ctx, input, thumbnail.Options{LongEdge: 256})
```

`input` 可以是：

- 文件路径（`string`）；
- OFD、ZIP 或单张图片的字节数据（`[]byte`）；
- `io.Reader`，从当前读取位置读到结尾；
- 已完全解锁的 `crypt.View`。

`Render` 只返回图像，不写文件。需要 PNG 字节时使用 `Encode`，需要原子写文件时使用 `Generate`：

```go
err = thumbnail.Encode(ctx, writer, input, thumbnail.Options{LongEdge: 256})
err = thumbnail.Generate(ctx, input, output, thumbnail.Options{LongEdge: 256})
```

## 输入判定

- 路径以 `.ofd` 结尾（不区分大小写）时按 OFD 处理，只渲染第一页。
- 路径扩展名是 `.png`、`.jpg`、`.jpeg`、`.gif`、`.bmp`、`.webp`、`.tiff`、`.tif`、
  `.jb2`、`.jbig2` 或 `.jxl` 时按单张图片处理。
- 其它路径先按 ZIP 包处理；ZIP 失败后按内容尝试单张图片，因此无扩展名或未知扩展名的
  图片也能识别。
- `[]byte` 和 `io.Reader` 依次尝试 OFD、ZIP 图片包和单张图片。加密 OFD 直接返回
  `ErrEncrypted`，不会回退到其它类型。
- 单张图片支持标准库、`golang.org/x/image`、`github.com/dkrisman/gobig2` 和
  `github.com/kovidgoyal/jxl` 注册的 PNG、JPEG、GIF、BMP、WebP、TIFF、JBIG2、JPEG XL
  解码器。GIF 取第一帧，TIFF 取第一页。

## 选项

| 字段 | 说明 |
|---|---|
| `LongEdge` | 输出长边像素，范围 `1` 到 `4096`；`0` 表示默认 `256`。 |
| `MaxSourcePixels` | ZIP 和独立图片源图片允许的最大像素数；`0` 表示默认 `8192×8192`。 |

输出保持宽高比，允许放大小图。OFD 在栅格化前按目标长边计算分辨率，页面栅格最多
`4096×4096` 像素；无法在预算内渲染的页面尺寸返回 `ErrUnsafePage`。

ZIP 源图片和独立图片都先用 `image.DecodeConfig` 读取尺寸，超过 `MaxSourcePixels` 的
输入会失败，避免先分配超大图像。ZIP 中损坏、超限或无法解码的条目会继续尝试后续条目。

## 加密文档

本包不渲染加密内容。检测到 OFD 加密入口时返回 `ErrEncrypted`，并保留
`crypt.ErrLocked` 以便 `errors.Is` 判断。桌面缩略图命令在收到该错误后输出固定的
「OFD 文档 + 金色挂锁」图案；库调用方可以自行决定占位图或错误处理。

## 写入与取消

- `Generate` 在输出目录创建临时文件，PNG 编码成功且未取消后才 `os.Rename` 替换目标；
  失败时保留已有输出，不留下临时文件。
- 输入是文件路径时，输出不能与输入指向同一文件（包括符号链接和硬链接），否则返回
  `ErrOutputAlias`。
- 所有入口首参为 `context.Context`；取消或超时原样返回 `ctx.Err()`。
  已经阻塞的底层 I/O 不能被强制中断，但取消会在读取、渲染、编码和重命名边界检查。
- `Encode` 和 `EncodeImage` 不关闭调用方传入的 `io.Writer`。

## 错误

| 错误 | 含义 |
|---|---|
| `ErrInvalidLongEdge` | 长边超出 `1..4096`。 |
| `ErrInvalidMaxSourcePixels` | 源图片像素上限为负数。 |
| `ErrEmptyInput` | 输入为空路径、空字节或空读取器。 |
| `ErrInputTooLarge` | 字节或读取器输入超过 512 MiB。 |
| `ErrUnsupportedInput` | 输入类型不受支持。 |
| `ErrNoSupportedImage` | ZIP 中没有可解码的图片。 |
| `ErrInvalidImage` | 独立图片无法解码或超过像素预算。 |
| `ErrEncrypted` | OFD 已加密。 |
| `ErrNoPages` | OFD 没有页面。 |
| `ErrUnsafePage` | 页面尺寸无法在缩略图预算内安全渲染。 |
| `ErrOutputAlias` | 输出文件与输入文件相同。 |
| `ErrRenderFailed` | OFD 首页渲染没有产生图像。 |
| `ErrNilWriter` | `EncodeImage` 的写入器为空。 |
| `ErrNilImage` | `EncodeImage` 的图像为空。 |
| `ErrEmptyOutput` | `Generate` 的输出路径为空。 |

## 示例

可运行示例见 [example_test.go](example_test.go)：

```text
go test ./pkg/thumbnail -run '^Example' -v
go test ./pkg/thumbnail -count=1
go doc github.com/zc310/ofd/pkg/thumbnail
```