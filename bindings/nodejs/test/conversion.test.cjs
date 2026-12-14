'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { unzipSync } = require('fflate');
const gofd = require('@zc310/gofd');
const { convert, convertFile, convertPages } = gofd.converter;
const csv = Buffer.from('Name,Value\nHello Node,42\n');

// 仅真正缺少原生库时跳过；ABI、加载依赖及转换失败都必须暴露。
let skip = false;
try {
  gofd.version();
} catch (error) {
  if (error.code !== gofd.ErrorCode.LIBRARY_NOT_FOUND || process.env.OFD_LIB_DIR ||
      process.env.OFD_LIB_PATH || process.env.GOFD_REQUIRE_NATIVE) throw error;
  skip = '未提供 OFD 原生共享库';
}

test('包版本与 Makefile 一致，ESM 和 CommonJS 共用接口', async () => {
  const source = await fs.readFile(path.join(__dirname, '../../../Makefile'), 'utf8');
  const version = /^VERSION\s*\?=\s*(\S+)/m.exec(source)[1];
  assert.equal(require('@zc310/gofd/package.json').version, version);
  const esm = await import('@zc310/gofd');
  const subpath = await import('@zc310/gofd/converter');
  assert.equal(esm.converter, gofd.converter);
  assert.equal(subpath.convert, convert);
  assert.equal(require('@zc310/gofd/converter').convertPages, convertPages);
  if (!skip) assert.equal(gofd.version(), version);
});

test('参数错误在进入原生调用前返回 Promise 拒绝', async () => {
  for (const options of [
    null, {}, { to: 'pdf\0' }, { to: 'pdf', page: -1 }, { to: 'pdf', page: 1.5 },
    { to: 'pdf', page: 2 ** 31 }, { to: 'pdf', dpi: NaN }, { to: 'pdf', dpi: -1 },
    { to: 'pdf', timeoutMs: 0 }, { to: 'pdf', timeoutMs: Infinity },
    { to: 'pdf', timeoutMs: Number.MAX_SAFE_INTEGER + 1 },
    { to: 'pdf', signal: {} }, { to: 'pdf', from: null },
  ]) {
    const promise = convert(csv, options);
    assert.ok(promise instanceof Promise);
    await assert.rejects(promise, { code: 'INVALID_ARGUMENT' });
  }
  await assert.rejects(convert('text', { to: 'pdf' }), { code: 'INVALID_ARGUMENT' });
  await assert.rejects(convertFile('input\0', 'out', { to: 'pdf' }), { code: 'INVALID_ARGUMENT' });
  await assert.rejects(convertPages(csv, { to: 'pdf' }), { code: 'INVALID_ARGUMENT' });
  await assert.rejects(convert(csv, { to: 'ofd', signal: AbortSignal.abort() }), { code: 'CANCELLED' });
});

test('内存转换复制输入，并区分处理失败与不支持格式', { skip }, async () => {
  assert.equal(gofd.capabilities().supportsConversion, true);
  const input = new Uint8Array(csv);
  const task = convert(input, { from: 'csv', to: 'ofd' });
  input.fill(0);
  const ofd = await task;
  const pdf = await convert(ofd, { to: 'pdf' });
  assert.equal(pdf.subarray(0, 5).toString(), '%PDF-');
  await assert.rejects(convert(Buffer.from('invalid'), { from: 'ofd', to: 'pdf' }),
    { code: 'PROCESSING_FAILED' });
  await assert.rejects(convert(csv, { from: 'csv', to: 'unknown' }), { code: 'UNSUPPORTED' });
});

test('多页图片、ZIP 和选页输出保持页数与页序', { skip }, async () => {
  const input = await convert(Buffer.from('Name,Value\n' + 'Hello,42\n'.repeat(120)),
    { from: 'csv', to: 'ofd' });
  for (const to of ['png', '.PNG', 'jpeg', 'webp', 'svg']) {
    const pages = await convertPages(input, { to, dpi: 24 });
    assert.ok(pages.length > 1);
    const zip = await convert(input, { to, dpi: 24 });
    const entries = Object.entries(unzipSync(zip));
    assert.equal(entries.length, pages.length);
    for (let index = 0; index < pages.length; index++) {
      assert.match(entries[index][0], new RegExp(`^page-${String(index + 1).padStart(6, '0')}\\.`));
      const selected = await convert(input, { to, page: index + 1, dpi: 24 });
      if (to === 'svg') {
        // SVG 字体子集的声明顺序可能变化，不能跨独立转换比较完整字节。
        for (const bytes of [entries[index][1], pages[index], selected]) {
          assert.match(Buffer.from(bytes).toString(), /^<svg\b/);
        }
      } else {
        assert.ok(Buffer.from(entries[index][1]).equals(pages[index]), `${to} ZIP 第 ${index + 1} 页`);
        assert.ok(selected.equals(pages[index]), `${to} 选中第 ${index + 1} 页`);
      }
    }
    const selectedPages = await convertPages(input, { to, page: 2, dpi: 24 });
    assert.equal(selectedPages.length, 1);
    if (to !== 'svg') assert.ok(selectedPages[0].equals(pages[1]));
  }
});

test('文件转换支持中文路径、单页 ZIP 并拒绝覆盖', { skip }, async () => {
  const root = await fs.mkdtemp(path.join(os.tmpdir(), 'gofd-node-'));
  const directory = path.join(root, '中文目录');
  try {
    await fs.mkdir(directory);
    // CSV 文件名会成为文档标题；保持 basename 为 ASCII，避免此路径测试依赖系统字体。
    const input = path.join(directory, 'input.csv');
    const ofd = path.join(directory, 'output.ofd');
    const zip = path.join(directory, 'pages.zip');
    await fs.writeFile(input, csv);
    assert.equal(await convertFile(input, ofd, { from: 'csv', to: 'ofd' }), undefined);
    await convertFile(ofd, zip, { to: 'png', dpi: 24 });
    const entries = unzipSync(await fs.readFile(zip));
    assert.deepEqual(Object.keys(entries), ['page-000001.png']);
    assert.equal(Buffer.from(entries['page-000001.png']).subarray(0, 8).toString('hex'), '89504e470d0a1a0a');
    const original = await fs.readFile(ofd);
    await assert.rejects(convertFile(input, ofd, { from: 'csv', to: 'ofd' }), { code: 'IO_ERROR' });
    assert.deepEqual(await fs.readFile(ofd), original);
    await assert.rejects(convertFile(ofd, ofd, { to: 'pdf' }), { code: 'IO_ERROR' });
    const failed = path.join(directory, 'failed.pdf');
    await assert.rejects(convertFile(path.join(directory, 'missing.ofd'), failed, { to: 'pdf' }),
      { code: 'IO_ERROR' });
    await assert.rejects(fs.stat(failed), { code: 'ENOENT' });
  } finally {
    await fs.rm(root, { recursive: true, force: true });
  }
});

test('在途取消不阻塞事件循环，完成后释放资源并允许切换库', { skip }, async () => {
  const controller = new AbortController();
  // 大量 CSV 行保证转换跨越事件循环的一次调度；立即 abort 同时覆盖原生排队阶段。
  const input = Buffer.from('Name,Value\n' + 'Hello,42\n'.repeat(100_000));
  const task = convert(input, { from: 'csv', to: 'ofd', signal: controller.signal });
  assert.throws(() => gofd.setLibraryPath(null), { code: 'INVALID_ARGUMENT' });
  setImmediate(() => controller.abort());
  await assert.rejects(task, { code: 'CANCELLED' });
  gofd.setLibraryPath(null);
  assert.ok((await convert(csv, { from: 'csv', to: 'ofd' })).length);
});

test('整次转换超时返回独立错误，并发调用互不干扰', { skip }, async () => {
  const input = Buffer.from('Name,Value\n' + 'Hello,42\n'.repeat(100_000));
  await assert.rejects(convert(input, { from: 'csv', to: 'ofd', timeoutMs: 0.1 }),
    { code: 'DEADLINE_EXCEEDED' });
  const results = await Promise.allSettled([
    convert(csv, { from: 'csv', to: 'ofd' }),
    convert(Buffer.from('invalid'), { from: 'ofd', to: 'pdf' }),
    convert(csv, { from: 'csv', to: 'ofd' }),
  ]);
  assert.equal(results[0].status, 'fulfilled');
  assert.equal(results[1].reason.code, 'PROCESSING_FAILED');
  assert.equal(results[2].status, 'fulfilled');
});
