# OFD 内置 scanx

本目录是供 OFD 使用的源码副本，随主模块编译，不是独立 Go 模块。

- 原始上游：https://github.com/srwiley/scanx
- 上游版本：`v0.0.0-20190309010443-e94503791388`。
- 许可：FreeType License 或 GPL-2.0-or-later，二者择一。上游模块未附 LICENSE 文件，
  声明见 `scan.go` 文件头。
- `span.go` 对较长的不透明实色 span 使用批量复制；amd64 支持 AVX2 时对长实色 span
  使用向量填充和半透明合成，保持上游像素结果。
- `scan.go` 在 OFD 仓库内重写了扫描行累积，接口保持不变：
  - 边的单行片段按行分桶，`Draw` 时逐行稠密累积 area/cover，不再维护按 x 排序的 cell 链表；
  - 稠密行缓冲配合 x 位图，按 x 顺序回放且无需排序；
  - `Clear` 只清理实际使用过的行，`Draw` 只遍历使用过的行。
- 未迁移上游的测试样例和 SVG 测试资源；OFD 自身的回归测试位于 `scan_test.go`。
