# 内嵌字体修复

本包负责 SFNT 字体修复、Unicode/字形映射补充，以及裸 CFF 到 OTF 的封装。
Go 版本以根目录 [go.mod](../../go.mod) 为准。

## 入口与输入约定

| 入口 | 用途 |
|---|---|
| `Repair` | 保留已有 SFNT 表，补齐缺失的 `OS/2`、`name`、`post` 和字形寻址 cmap；将裸 CFF 封装为 OTF |
| `ExtractCollectionFace(data, index)` | 从 TTC/OTC 提取字体面，索引从 0 开始，输出独立 TTF/OTF |
| `RepairWithGlyphs`、`NewRepairer(...).WithGlyphs` | 应用文档给出的 Unicode→实际 GID 映射 |
| `Repairer.WithGlyphReferences` | 解析 OFD 的字形引用，兼容保留原 CID 的稀疏子集 |

输入字节只读；使用 `Repairer` 时，调用方须在其存活期间保持输入不变。
修复器缓存只读目录和字符映射，支持并发补字，缓存随实例释放。
`Repair` 对未知格式原样返回，对已识别但结构损坏的输入返回原数据和错误。

`Repair` 不直接解析集合，调用方须先提取字体面，再修复和测量。提取时处理集合的
绝对表偏移和共享表，重算输出的偏移与校验和；保留字形编号、轮廓、度量和 CFF
子程序。负索引、越界、截断、表越界和重复表会报错。

## cmap 与字形映射

`Repair` 保留原 cmap 子表，在 Windows Unicode 全字符集子表中补入
`U+F0000 + GID` 字形地址。补字时，显式 Unicode/GID 映射优先于自动私有地址，
同一 GID 的旧 Unicode 别名被移除；保留 variation selector 子表，其他编码合并为
format 12，避免字体消费者通过旧编码重新命中错误别名。

字符表读取与补字共用有序映射，减少整表分配和排序：

- 有效的 Unicode format 4/12 按段顺序读取，再按既有编码优先级线性合并。
  高优先级子表覆盖全部已有映射时直接复用其字符表；缺失映射从低优先级子表补充。
- format 4 检查段顺序、末尾哨兵和字形数组偏移，处理 `idDelta` 的 16 位回绕及
  零字形；不支持的 Unicode 格式或损坏子表使用原有 map 解析路径。
- 连续私有字形地址直接生成 format 12 段。后续补字只排序本次覆盖映射，
  再与基础字符表线性合并；需要 map 解析的基础表仅在首次补字时排序一次。
  字符表和排序缓存均属于当前修复器，不放入全局缓存。

优化保持输出字体字节、编码优先级、旧别名移除和已有 CID 地址保留规则，
由原算法的字节级差分及并发测试保护。

## CFF 封装与度量

裸 CFF 保留完整字体程序，不重排字形、FD 或子程序。`unitsPerEm` 从 FontMatrix
首项的倒数得到，缺省为 1000，限制在 OpenType 的 16–16384 范围；水平度量使用
相同设计单位。

字宽按每个字形的 FDSelect、Private 的 `defaultWidthX` / `nominalWidthX` 和首个
清栈操作数求得；解析子程序有深度、栈和总指令预算。异常轮廓无法求出宽度时，
采用所属 Private 的缺省宽度，轮廓错误留给字体消费者处理。
本包不实现完整的字体有效性认证，也不对 FontMatrix 做一般仿射归一化。

## OFD 兼容策略

以下行为用于兼容实际文档，独立于字体格式要求。

### CID 与 Unicode

稀疏 CID 子集使用 `U+F0000 + CID` 指向实际 GID。`WithGlyphs` 只接受实际 GID
范围内的显式引用；`WithGlyphReferences` 若发现超出 GID 范围、但能由原私有 cmap
定位的引用，则将该字体的引用统一按原 CID 地址解释。所有可定位的 CID 先转为
实际 GID，再建立 Unicode 映射，避免错字或误判缺字。

回归样例包括 `intro.ofd` 的字体 128，以及 `zsbk.ofd` 页脚：后者的 CID18/19
是数字 1/2，不能当成子集内 GID18/19 对应的“时/使”。自动 GID 地址保留已有
CID 地址，显式码位覆盖仍优先。

Adobe-GB1 的字体 Unicode 映射来自 [internal/cidmap](../cidmap/README.md)，
与 PDF 文字提取的标点、异体序列语义分开；命名字形通过现有 textlayout 依赖的
glyphsnames 数据查询 Unicode。`intro.ofd` 中标记为 Adobe-Identity 的 GB1 子集
仍使用 GB1 映射作为兼容回退，显式文档映射优先；不能从 Identity 名称推导此规则。

### CFF 后端兼容

- 将裸 CFF 的 `cntrmask` 转成同长度 `hintmask`，保留掩码字节、轮廓坐标和子程序
  偏移，仅修改字体副本。此处理适配当前轮廓后端，可能改变小字号提示效果。
- 清理浏览器 OTS 不接受的旧式 Type1 私有字段 `ForceBoldThreshold`、`lenIV`。
  按 Adobe 5176 表 23，将新 Private DICT 及原 Local Subrs 追加至表尾，并在原编码
  容量足够时重定向引用；保留字形编号、轮廓程序和度量。无法保留引用编码长度或
  超出复制预算时保留原表。此处理作用于裸 CFF 封装及已有 OTF，由 PDF 导入和
  OFD 渲染共用；合成字体测试覆盖旧字段清理，`intro.ofd` 核对真实字体的度量和字形程序。

调用方按修复后的内嵌字体、原始字体、外部回退的顺序尝试加载；
校验器保留 `semantic.font_repaired` 警告语义。

## 规范依据

| 实现 | 格式依据 |
|---|---|
| SFNT 目录、排序、对齐、校验和及集合提取 | [OpenType 1.9.1 Font File](https://learn.microsoft.com/en-us/typography/opentype/spec/otff)、[head](https://learn.microsoft.com/en-us/typography/opentype/spec/head) |
| Unicode 映射、format 4/12 和字形地址 | [OpenType cmap](https://learn.microsoft.com/en-us/typography/opentype/spec/cmap) |
| 补齐表及 OTF 度量 | OpenType [OS/2](https://learn.microsoft.com/en-us/typography/opentype/spec/os2)、[name](https://learn.microsoft.com/en-us/typography/opentype/spec/name)、[post](https://learn.microsoft.com/en-us/typography/opentype/spec/post)、[hhea](https://learn.microsoft.com/en-us/typography/opentype/spec/hhea)、[hmtx](https://learn.microsoft.com/en-us/typography/opentype/spec/hmtx)、[maxp](https://learn.microsoft.com/en-us/typography/opentype/spec/maxp) |
| CFF INDEX/DICT、charset、Private、CID/FDSelect | [Adobe Technical Note 5176](https://adobe-type-tools.github.io/font-tech-notes/pdfs/5176.CFF.pdf)，§4–5、§9–10、§13–16、§18–19 |
| 首字宽、子程序、提示掩码 | [Adobe Technical Note 5177](https://adobe-type-tools.github.io/font-tech-notes/pdfs/5177.Type2.pdf)，§2.3、§4.1 注4、§4.3、§4.5 |

## 验证与维护

在仓库根目录运行：

```sh
go test ./internal/fontrepair ./internal/cidmap
```

测试使用 Go 自带字体、合成二进制样例及 `testdata/ofdrw` 中的真实文档。
`FuzzRepair` 和 `FuzzOrderedCmapMatchesLegacyMappings` 覆盖解析边界；
跨渲染、PDF、校验与 WASM 的回归由各调用包负责。

独立基准用于比较原算法与当前实现，不代表完整文档转换耗时：

| 基准 | 输入与关注点 |
|---|---|
| `BenchmarkCmapMappingUpdates` | 合成 32768 个码位，比较补字合并 |
| `BenchmarkGlyphAddressConstruction` | 合成 51834 个私有地址，比较连续段构造 |
| `BenchmarkCmapInitialCharacterLoading` | 合成 51834 个私有地址，比较首次字符表加载 |
| `BenchmarkAnoCmapCharacterLoading` | `ano.ofd` 的真实 format 4 字体及修复后的 format 4/12 混合字符表 |

```sh
go test ./internal/fontrepair -run '^$' \
  -bench 'Benchmark(CmapMappingUpdates|GlyphAddressConstruction|CmapInitialCharacterLoading|AnoCmapCharacterLoading)$' \
  -benchmem
```

`cff_identifiers.go` 仅记录 Adobe 5176 附录 A/C 的标准字符串和预定义 charset
标识数据。取得该规范的 `5176.CFF.pdf` 后，可在仓库根目录重新生成：

```sh
mkdir -p /tmp/ofd/fontrepair
pdftotext -layout 5176.CFF.pdf /tmp/ofd/fontrepair/5176.CFF.txt
python3 internal/fontrepair/generate_cff.py /tmp/ofd/fontrepair/5176.CFF.txt
gofmt -w internal/fontrepair/cff_identifiers.go
```
