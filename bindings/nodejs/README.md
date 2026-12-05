# @zc310/gofd：Node.js SDK

通过 Koffi 调用与 Python/Rust 共用的 `libofd` C ABI，提供异步文档转换、
多页图片、超时及 `AbortSignal` 取消。支持 Node.js 22+、TypeScript、ESM 与 CommonJS。

## 安装和平台

发布到 npm 后：

```bash
npm install @zc310/gofd
```

主包通过同版本的 `optionalDependencies` 自动安装当前平台的共享库；
Koffi 也使用平台依赖，安装时不能使用 `--omit=optional`。
用户使用预编译包不需要安装 Go 或 C 编译器。

| 平台包 | 系统要求 |
|---|---|
| `@zc310/gofd-linux-x64` | Linux x86_64，glibc 2.34+ |
| `@zc310/gofd-linux-arm64` | Linux ARM64，glibc 2.34+ |
| `@zc310/gofd-darwin-x64` | macOS Intel，macOS 13+ |
| `@zc310/gofd-darwin-arm64` | macOS Apple Silicon，macOS 13+ |

主包通过 npm 依赖别名将上述包安装到 `gofd-<系统>-<架构>` 路径，
绑定层按此路径加载共享库。

暂不发布 Windows 和 musl 平台包。自行提供原生库时可通过 `OFD_LIB_DIR`、
`OFD_LIB_PATH` 或 `setLibraryPath()` 指定；Windows DLL 的运行时依赖仍需验证。
浏览器使用仓库的 WASM 阅读器。

共享库查找顺序：`setLibraryPath()`、`OFD_LIB_PATH`、`OFD_LIB_DIR`、
包内 `native/`、对应平台 npm 包、系统加载器。显式指定路径时不回退到其他库。
路径覆盖可以是文件或目录；`setLibraryPath(null)` 恢复默认查找。
共享库按进程生命周期加载；转换在途时不能切换库。

## 使用

```js
import { readFile, mkdir, writeFile } from 'node:fs/promises';
import { converter, OfdError, ErrorCode } from '@zc310/gofd';

const input = await readFile('input.ofd');
const pdf = await converter.convert(input, { to: 'pdf' });
await mkdir('/tmp/ofd/nodejs-example', { recursive: true });
await writeFile('/tmp/ofd/nodejs-example/output.pdf', pdf);

// 一次解析整份文档，按全局页序返回每一页的 Buffer。
const pages = await converter.convertPages(input, { to: 'png', dpi: 150 });
for (let index = 0; index < pages.length; index++) {
  await writeFile(`/tmp/ofd/nodejs-example/page-${index + 1}.png`, pages[index]);
}

// 未选页的 PNG/JPEG/WebP/SVG 文件输出为 ZIP。
await converter.convertFile('input.ofd', '/tmp/ofd/nodejs-example/pages.zip', {
  to: 'png',
  dpi: 150,
});

const controller = new AbortController();
const task = converter.convert(input, {
  to: 'pdf',
  timeoutMs: 30_000,
  signal: controller.signal,
});
controller.abort();
try {
  await task;
} catch (error) {
  if (!(error instanceof OfdError) || error.code !== ErrorCode.CANCELLED) throw error;
}
```

CommonJS 使用 `const { converter } = require('@zc310/gofd')`。
也可以通过 `import { convert, convertPages } from '@zc310/gofd/converter'` 导入转换函数。
文件输出拒绝覆盖任何已有文件，重复执行示例前请更换输出路径。

## API 与输出约定

```ts
interface ConvertOptions {
  from?: string;
  to: string;
  page?: number;
  dpi?: number;
  timeoutMs?: number;
  signal?: AbortSignal;
}

converter.convert(input: Uint8Array, options: ConvertOptions): Promise<Buffer>;
converter.convertPages(input: Uint8Array, options: ConvertOptions): Promise<Buffer[]>;
converter.convertFile(input: string, output: string, options: ConvertOptions): Promise<void>;

version(): string;
capabilities(): { bits: bigint; supportsConversion: boolean };
libraryPath(): string;
setLibraryPath(path: string | null): void;
```

- `Buffer` 也是 `Uint8Array`。内存输入在提交原生调用前复制，调用方随后修改输入
  不影响已提交转换。所有转换接口，包括参数错误，都通过 Promise 返回结果。
- `from` 省略或空串时自动识别。内存自动识别主要用于 OFD/PDF；
  CSV、Office 等输入建议明确指定格式。格式名及别名沿用 Go 格式注册表。
- `page` 从 1 开始；0 或省略表示全部页面。PNG/JPEG/WebP/SVG 未选页时，
  `convert` 返回 ZIP，`convertFile` 写入 ZIP，单页文档也如此；正页码输出单张图片。
  TIFF 始终输出单个文件，PDF 等文档格式输出单个文档。
  文件内容由参数决定，输出 ZIP 时使用 `.zip` 文件名。
- `convertPages` 仅支持 PNG/JPEG/WebP/SVG（含 `jpg`、`.png` 等别名），
  默认返回全部页，指定正页码时返回只有该页的数组。ZIP 条目按全局页序排列，
  名称为 `page-000001.png` 等；包装层只在内存解包。
- `dpi` 必须是有限非负数；0 或省略使用 96。`timeoutMs` 必须为有限正数，
  不超过 `Number.MAX_SAFE_INTEGER`，向上取整为毫秒；省略表示不设超时。
- 转换在 Koffi 工作线程执行；超时作用于原生调用开始后的整次转换。
  `AbortSignal` 接到原生取消令牌，取消采用协作方式；
  Promise 在原生调用结束并释放资源后完成，不返回部分页面或 ZIP。
- 成功和失败的原生结果都只释放一次，返回值为 Node 独立持有的 `Buffer`。
  输入、ZIP 及返回图片均保存在内存中；ZIP 解包及结果复制会占用 JavaScript 执行时间，
  大文档需预留内存和调度余量。文件转换也在内存完成后写入新文件。
- `version()` 等运行时查询是同步轻量调用；`version()` 返回实际加载的原生库版本，
  包版本见 `@zc310/gofd/package.json`。应部署同版本的主包、平台包和原生库。

`OfdError.code` 为 `INVALID_ARGUMENT`、`PROCESSING_FAILED`、`CANCELLED`、
`DEADLINE_EXCEEDED`、`IO_ERROR`、`INTERNAL_ERROR`、`UNSUPPORTED`、
`LIBRARY_NOT_FOUND` 或 `ABI_MISMATCH`。取消与超时保持独立错误码，
可通过 `error instanceof OfdError` 后检查 `code`。

## 开发和本地打包

在仓库根目录执行，测试通过 CSV 导入构造文档，不依赖外部 OFD/PDF fixture：

```bash
npm ci --ignore-scripts --prefix bindings/nodejs
make test-nodejs
python3 -B .github/ci/test_npm.py
```

`make test-nodejs` 构建共享库、运行原生集成测试并检查 ESM/CommonJS 类型声明。
测试覆盖多页图片、选页、并发、取消、超时、文件保护、输入复制、结果释放及 ABI 检查。
单独执行 `npm --prefix bindings/nodejs test` 时，仅缺少库且未显式配置库路径才跳过原生测试；
CI 的 `GOFD_REQUIRE_NATIVE=1` 强制原生测试执行。

```bash
make package-nodejs
node bindings/nodejs/test/package-smoke.cjs /tmp/ofd/dist
```

生成主包和当前平台包到 `/tmp/ofd/dist`；随后在隔离应用中安装 tarball，
验证自动发现平台库及实际转换。也可使用 `.github/ci/npm.py package`
的 `--tag v<版本>`、`--platform linux-amd64`、`--library <共享库路径>`、
`--output-dir /tmp/ofd/npm-packages` 指定输入；版本以 Makefile 的 `VERSION` 为准。
未发布时，可运行上述 `package-smoke.cjs`，在隔离应用中按依赖别名安装平台
tarball，并验证主包。

## 发布维护

主包版本、平台依赖版本及 `package-lock.json` 必须与 Makefile 的 `VERSION` 一致。
平台包名称及元数据以 `.github/ci/npm.py` 的 `PLATFORMS` 为准。

[npm 发布工作流](../../.github/workflows/npm.yml) 在 GitHub Release 原生包全部公开后，
下载并校验 SHA-256，构建四个平台包，先上传平台包再上传主包。
重复运行跳过已有版本；网络、认证、限流和服务端错误会中止发布。
上传返回 `E409` 时先查询目标版本，已存在则跳过；仅当版本仍不存在时，
按 10、20、40 秒间隔重试，最多上传四次。持续冲突会中止，不会继续上传主包；
可稍后使用相同 `release_tag` 补发，无需因此升级版本或删除已发布的平台包。
工作流支持通过 `release_tag` 补发已有 tag，发布工具取自本次工作流提交，
被打包的绑定源码取自指定 tag。
发布工具会把主包名统一写为 `@zc310/gofd`，把平台依赖写为 `@zc310/gofd-*` 的
npm 别名，并同步旧文档中的安装及导入示例。因此也支持补发仍使用无 scope 包名
及依赖的旧 tag，源码的库加载路径无需调整。
已发布的无 scope 平台包可以保留，新的主包不再依赖它们。

需在仓库 Actions Secrets 配置 `NPM_TOKEN`，使用具有 `@zc310/gofd` 及上述四个平台包
发布权限的 granular access token，四个平台包位于 `@zc310` scope。
首次发布前需确认该 scope 的发布权限也已授予 token。在 npm 创建 token 时，选择包的
**Read and write (publish and stage)** 权限，并勾选
**Bypass two-factor authentication**；该选项默认未开启，未开启时无人值守发布可能
返回 `EOTP`。配置方式见 [npm token 文档](https://docs.npmjs.com/creating-and-viewing-access-tokens)。
对于已存在的包，还需检查各包 Settings 中的 Publishing access，允许使用带
bypass 2FA 的 granular token；若选择 **Require two-factor authentication and disallow tokens**，
即使 token 开启 bypass 2FA 也无法发布。

遇到 `EOTP` 时，按上述要求重新创建 token 并更新仓库的 `NPM_TOKEN` Secret，
检查包的发布设置后，重新运行工作流；也可手动触发 **Publish npm package**，
将 `release_tag` 设置为需要补发的已有 tag。脚本会跳过已成功发布的版本。
一次性验证码不适合作为持续发布凭据。

包名首次发布前需确认可用及账户权限。配置发布凭据不会自动发布本地改动；
实际发布由 Release 或手动工作流触发。预检可以使用
`.github/ci/npm.py check --tag v<版本>` 和 `dry-run --tag v<版本>`；
后者下载并构建，跳过上传。
