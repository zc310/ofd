'use strict';

const { test, mock } = require('node:test');
const assert = require('node:assert/strict');
const koffi = require('koffi');
const ffi = require('../src/ffi.cjs');
const gofd = require('@zc310/gofd');

test('成功、失败及非法缓冲区的结果均只释放一次', () => {
  const native = { free: mock.fn() };
  const bytes = Buffer.from('copied');
  const pointer = koffi.address(bytes);
  const result = { status: 0, len: bytes.length, data: pointer, message: null };
  const output = ffi.decodeResult(native, result);
  bytes.fill(0);
  assert.equal(output.toString(), 'copied');
  assert.equal(native.free.mock.callCount(), 1);
  const message = Buffer.from('failed\0');
  assert.throws(() => ffi.decodeResult(native,
    { status: 5, len: 0, data: null, message: koffi.address(message) }),
  { code: 'IO_ERROR', message: 'failed' });
  assert.equal(native.free.mock.callCount(), 2);
  assert.throws(() => ffi.decodeResult(native,
    { status: 0, len: 1, data: null, message: null }), { code: 'INTERNAL_ERROR' });
  assert.equal(native.free.mock.callCount(), 3);
});

test('原生结构体尺寸和毫秒向上取整保持 C ABI', () => {
  const [convert, call] = ffi.rawOptions({ timeoutMs: 0.01 }, 123n);
  assert.equal(convert.struct_size, 24);
  assert.equal(call.struct_size, 24);
  assert.equal(convert.abi_version, 1);
  assert.equal(call.timeout_ms, 1);
  assert.equal(call.cancel_token, 123n);
});

test('缺少库和 ABI 不兼容使用独立错误，失败后可重新加载', () => {
  gofd.setLibraryPath('/nonexistent/gofd/libofd.so');
  assert.throws(gofd.version, { code: 'LIBRARY_NOT_FOUND' });
  const load = mock.method(koffi, 'load', () => ({
    func: () => () => 99,
  }));
  try {
    assert.throws(gofd.version, { code: 'ABI_MISMATCH' });
  } finally {
    load.mock.restore();
    gofd.setLibraryPath(null);
  }
});
