'use strict';

const fs = require('node:fs');
const path = require('node:path');
const { constants } = require('node:buffer');
const koffi = require('koffi');
const { ErrorCode, OfdError } = require('./errors.cjs');

// 布局、状态码及能力位以 cmd/ofd-shared/ofd.h 为唯一契约。
const ABI_VERSION = 1;
const Result = koffi.struct({
  status: 'int32_t',
  data: 'void *',
  len: 'size_t',
  message: 'void *',
});
const ConvertOptions = koffi.struct({
  struct_size: 'uint32_t',
  abi_version: 'uint32_t',
  page: 'int32_t',
  dpi: 'double',
});
const CallOptions = koffi.struct({
  struct_size: 'uint32_t',
  abi_version: 'uint32_t',
  timeout_ms: 'uint64_t',
  cancel_token: 'uint64_t',
});
const statusCodes = [
  null, ErrorCode.INVALID_ARGUMENT, ErrorCode.PROCESSING_FAILED,
  ErrorCode.CANCELLED, ErrorCode.DEADLINE_EXCEEDED, ErrorCode.IO_ERROR,
  ErrorCode.INTERNAL_ERROR, ErrorCode.UNSUPPORTED,
];
const filename = process.platform === 'win32' ? 'libofd.dll'
  : process.platform === 'darwin' ? 'libofd.dylib' : 'libofd.so';

let override;
let cached;
let active = 0;
// Go 共享库按进程生命周期保留，切换路径或 ABI 检查失败也不能卸载。
const retained = [];

function setLibraryPath(value) {
  if (value !== null && (typeof value !== 'string' || !value || value.includes('\0'))) {
    throw new TypeError('共享库路径必须是非空且不含 NUL 的字符串，或 null');
  }
  if (active) throw new OfdError(ErrorCode.INVALID_ARGUMENT, '转换在途时不能切换共享库');
  override = value ?? undefined;
  cached = undefined;
}

function candidates() {
  const explicit = override ?? process.env.OFD_LIB_PATH;
  if (explicit) return [explicit];
  if (process.env.OFD_LIB_DIR) return [path.join(process.env.OFD_LIB_DIR, filename)];
  const paths = [path.join(__dirname, '../native', filename)];
  try {
    paths.push(require.resolve(`gofd-${process.platform}-${process.arch}/${filename}`));
  } catch (error) {
    if (error.code !== 'MODULE_NOT_FOUND') throw error;
  }
  paths.push(filename);
  return paths;
}

function bind(library, loadedPath) {
  try {
    const abi = library.func('ofd_abi_version', 'uint32_t', []);
    const actual = abi();
    if (actual !== ABI_VERSION) {
      throw new Error(`共享库 ABI 版本为 ${actual}，需要 ${ABI_VERSION}`);
    }
    return {
      path: loadedPath,
      version: library.func('ofd_version', Result, []),
      capabilities: library.func('ofd_capabilities', 'uint64_t', []),
      free: library.func('ofd_result_free', 'void', [Result]),
      convert: library.func('ofd_convert', Result, [
        'void *', 'size_t', 'str', 'str',
        koffi.pointer(ConvertOptions), koffi.pointer(CallOptions),
      ]),
      convertFile: library.func('ofd_convert_file', Result, [
        'str', 'str', 'str', 'str',
        koffi.pointer(ConvertOptions), koffi.pointer(CallOptions),
      ]),
      cancelNew: library.func('ofd_cancel_new', 'uint64_t', []),
      cancel: library.func('ofd_cancel', 'void', ['uint64_t']),
      cancelFree: library.func('ofd_cancel_free', 'void', ['uint64_t']),
    };
  } catch (cause) {
    throw new OfdError(ErrorCode.ABI_MISMATCH, `共享库接口不兼容：${cause.message}`, { cause });
  }
}

function getLibrary() {
  if (cached) return cached;
  const failures = [];
  for (let candidate of candidates()) {
    if (fs.existsSync(candidate) && fs.statSync(candidate).isDirectory()) {
      candidate = path.join(candidate, filename);
    }
    let library;
    try {
      library = koffi.load(candidate);
    } catch (error) {
      failures.push(`${candidate}: ${error.message}`);
      continue;
    }
    retained.push(library);
    cached = bind(library, candidate);
    return cached;
  }
  throw new OfdError(
    ErrorCode.LIBRARY_NOT_FOUND,
    `无法加载 OFD 共享库，请安装对应平台包或设置 OFD_LIB_DIR。\n${failures.join('\n')}`,
  );
}

function decodeResult(library, result) {
  try {
    if (result.status !== 0) {
      const message = result.message ? koffi.decode.string(result.message) : '共享库未返回错误详情';
      throw new OfdError(statusCodes[result.status] ?? ErrorCode.INTERNAL_ERROR, message);
    }
    const length = Number(result.len);
    if (!Number.isSafeInteger(length) || length < 0 || length > constants.MAX_LENGTH ||
        (length > 0 && !result.data)) {
      throw new OfdError(ErrorCode.INTERNAL_ERROR, '共享库返回无效的缓冲区');
    }
    // decode 后再复制为宿主 Buffer，不能把即将释放的 C 内存作为外部视图返回。
    return length ? Buffer.from(koffi.decode(result.data, 'uint8_t', length)) : Buffer.alloc(0);
  } finally {
    library.free(result);
  }
}

function rawOptions(options, token) {
  return [
    { struct_size: koffi.sizeof(ConvertOptions), abi_version: ABI_VERSION,
      page: options.page ?? 0, dpi: options.dpi ?? 0 },
    { struct_size: koffi.sizeof(CallOptions), abi_version: ABI_VERSION,
      timeout_ms: options.timeoutMs === undefined ? 0 : Math.ceil(options.timeoutMs),
      cancel_token: token },
  ];
}

function beginCall() { active++; }
function endCall() { active--; }

module.exports = {
  getLibrary, decodeResult, rawOptions, setLibraryPath, beginCall, endCall,
};
