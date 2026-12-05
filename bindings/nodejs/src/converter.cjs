'use strict';

const { types } = require('node:util');
const { addAbortListener } = require('node:events');
const { unzipSync } = require('fflate');
const ffi = require('./ffi.cjs');
const { ErrorCode, OfdError } = require('./errors.cjs');

function invalid(message) { throw new OfdError(ErrorCode.INVALID_ARGUMENT, message); }

function string(value, label, empty = false) {
  if (typeof value !== 'string' || value.includes('\0') || (!empty && !value.trim())) {
    invalid(`${label} 必须是${empty ? '' : '非空且'}不含 NUL 的字符串`);
  }
  return value;
}

function validate(options) {
  if (!options || typeof options !== 'object' || Array.isArray(options)) invalid('options 必须是对象');
  // 提前复制参数，排队期间调用方修改原对象不能改变本次调用。
  const result = { ...options };
  string(result.to, 'to');
  result.from = result.from === undefined ? '' : string(result.from, 'from', true);
  if (result.page !== undefined &&
      (!Number.isInteger(result.page) || result.page < 0 || result.page > 0x7fffffff)) {
    invalid('page 必须是 0 到 2147483647 的整数');
  }
  if (result.dpi !== undefined &&
      (typeof result.dpi !== 'number' || !Number.isFinite(result.dpi) || result.dpi < 0)) {
    invalid('dpi 必须是有限非负数');
  }
  if (result.timeoutMs !== undefined &&
      (typeof result.timeoutMs !== 'number' || !Number.isFinite(result.timeoutMs) ||
       result.timeoutMs <= 0 || result.timeoutMs > Number.MAX_SAFE_INTEGER)) {
    invalid('timeoutMs 必须是正数且不超过安全整数上限');
  }
  if (result.signal !== undefined && !(result.signal instanceof AbortSignal)) {
    invalid('signal 必须是 AbortSignal');
  }
  if (result.signal?.aborted) throw new OfdError(ErrorCode.CANCELLED, '转换已取消');
  return result;
}

async function invoke(name, args, options) {
  const library = ffi.getLibrary();
  if (!(BigInt(library.capabilities()) & 1n)) {
    throw new OfdError(ErrorCode.UNSUPPORTED, '共享库未提供转换能力');
  }
  let token = 0;
  let listener;
  ffi.beginCall();
  try {
    if (options.signal) {
      token = library.cancelNew();
      if (!token) throw new OfdError(ErrorCode.INTERNAL_ERROR, '无法创建取消令牌');
      listener = addAbortListener(options.signal, () => library.cancel(token));
      if (options.signal.aborted) library.cancel(token);
    }
    const [convert, call] = ffi.rawOptions(options, token);
    return await new Promise((resolve, reject) => {
      const finish = (error, result) => {
        if (error) {
          reject(new OfdError(ErrorCode.INTERNAL_ERROR, error.message, { cause: error }));
          return;
        }
        try {
          resolve(ffi.decodeResult(library, result));
        } catch (cause) {
          reject(cause);
        }
      };
      try {
        library[name].async(...args, options.from, options.to, convert, call, finish);
      } catch (cause) {
        reject(new OfdError(ErrorCode.INTERNAL_ERROR, cause.message, { cause }));
      }
    });
  } finally {
    listener?.[Symbol.dispose]();
    // 原生回调完成前不得释放令牌，包括已发出 abort 的调用。
    if (token) library.cancelFree(token);
    ffi.endCall();
  }
}

async function convert(input, options) {
  const validated = validate(options);
  if (!types.isUint8Array(input)) invalid('input 必须是 Buffer 或 Uint8Array');
  const data = Buffer.from(input);
  return invoke('convert', [data, data.length], validated);
}

async function convertFile(input, output, options) {
  const validated = validate(options);
  string(input, 'input');
  string(output, 'output');
  await invoke('convertFile', [input, output], validated);
}

async function convertPages(input, options) {
  const validated = validate(options);
  if (!['png', 'jpg', 'jpeg', 'webp', 'svg'].includes(
    validated.to.trim().toLowerCase().replace(/^\./, ''),
  )) invalid('convertPages 仅支持 PNG、JPEG、WebP 和 SVG');
  const data = await convert(input, validated);
  if (validated.page) return [data];
  try {
    const entries = Object.entries(unzipSync(data));
    if (!entries.length || entries.some(([name], index) =>
      !/^page-\d{6,}\.(png|jpg|webp|svg)$/.test(name) ||
      Number(name.slice(5, name.lastIndexOf('.'))) !== index + 1)) {
      throw new Error('页面条目名称或顺序无效');
    }
    return entries.map(([, bytes]) => Buffer.from(bytes));
  } catch (cause) {
    throw new OfdError(ErrorCode.INTERNAL_ERROR, `无法解包图片 ZIP：${cause.message}`, { cause });
  }
}

module.exports = { convert, convertFile, convertPages };
