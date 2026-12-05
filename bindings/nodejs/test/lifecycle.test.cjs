'use strict';

const { test, mock } = require('node:test');
const assert = require('node:assert/strict');
const ffi = require('../src/ffi.cjs');
const { converter, setLibraryPath } = require('@zc310/gofd');

function fakeLibrary(t, asyncCall) {
  const native = {
    capabilities: () => 1,
    cancelNew: mock.fn(() => 123n),
    cancel: mock.fn(),
    cancelFree: mock.fn(),
    free: mock.fn(),
    convert: { async: asyncCall },
  };
  const replacement = mock.method(ffi, 'getLibrary', () => native);
  t.after(() => replacement.mock.restore());
  return native;
}

test('排队及取消后仍持有令牌，原生结果释放后才释放令牌', async (t) => {
  let finish;
  const native = fakeLibrary(t, (...args) => { finish = args.at(-1); });
  const controller = new AbortController();
  // 普通 abort 监听器不能阻止内部取消监听器。
  controller.signal.addEventListener('abort', (event) => event.stopImmediatePropagation());
  const task = converter.convert(Buffer.from('input'), {
    to: 'pdf', signal: controller.signal,
  });
  controller.abort();
  assert.equal(native.cancel.mock.callCount(), 1);
  assert.equal(native.cancelFree.mock.callCount(), 0);
  assert.throws(() => setLibraryPath(null), { code: 'INVALID_ARGUMENT' });
  finish(null, { status: 3, data: null, len: 0, message: null });
  await assert.rejects(task, { code: 'CANCELLED' });
  assert.equal(native.free.mock.callCount(), 1);
  assert.equal(native.cancelFree.mock.callCount(), 1);
  setLibraryPath(null);
});

test('转换成功后解除 abort 监听器，不再访问已释放令牌', async (t) => {
  let finish;
  const native = fakeLibrary(t, (...args) => { finish = args.at(-1); });
  const controller = new AbortController();
  const task = converter.convert(Buffer.from('input'), { to: 'pdf', signal: controller.signal });
  finish(null, { status: 0, data: null, len: 0, message: null });
  assert.equal((await task).length, 0);
  controller.abort();
  assert.equal(native.cancel.mock.callCount(), 0);
  assert.equal(native.cancelFree.mock.callCount(), 1);
});

test('原生异步提交失败也释放令牌并恢复加载器状态', async (t) => {
  const native = fakeLibrary(t, () => { throw new Error('提交失败'); });
  await assert.rejects(converter.convert(Buffer.from('input'), {
    to: 'pdf', signal: new AbortController().signal,
  }), { code: 'INTERNAL_ERROR', message: '提交失败' });
  assert.equal(native.cancelFree.mock.callCount(), 1);
  assert.equal(native.free.mock.callCount(), 0);
  setLibraryPath(null);
});

test('令牌创建失败不会启动转换，且不遗留在途状态', async (t) => {
  const submitted = mock.fn();
  const native = fakeLibrary(t, submitted);
  native.cancelNew = () => 0;
  await assert.rejects(converter.convert(Buffer.from('input'), {
    to: 'pdf', signal: new AbortController().signal,
  }), { code: 'INTERNAL_ERROR' });
  assert.equal(submitted.mock.callCount(), 0);
  assert.equal(native.cancelFree.mock.callCount(), 0);
  setLibraryPath(null);
});
