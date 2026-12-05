'use strict';

// 在隔离应用中安装实际 tarball，验证平台库自动发现；不使用源码依赖或 OFD_LIB_DIR。
const assert = require('node:assert/strict');
const fs = require('node:fs/promises');
const os = require('node:os');
const path = require('node:path');
const { spawnSync } = require('node:child_process');
const version = require('../package.json').version;

async function main() {
  const output = path.resolve(process.argv[2] ?? '/tmp/ofd/dist');
  const directory = await fs.mkdtemp(path.join(os.tmpdir(), 'gofd-installed-'));
  try {
    const packages = [
      path.join(output, `zc310-gofd-${version}.tgz`),
      `gofd-${process.platform}-${process.arch}@file:${
        path.join(output, `zc310-gofd-${process.platform}-${process.arch}-${version}.tgz`)}`,
    ];
    const env = { ...process.env };
    for (const key of ['OFD_LIB_DIR', 'OFD_LIB_PATH', 'NODE_PATH',
      'LD_LIBRARY_PATH', 'DYLD_LIBRARY_PATH']) delete env[key];
    await fs.writeFile(path.join(directory, 'package.json'), '{"private":true}\n');
    let result = spawnSync('npm', [
      'install', '--ignore-scripts', '--no-audit', '--no-fund', ...packages,
    ], { cwd: directory, env, encoding: 'utf8' });
    assert.equal(result.status, 0, `${result.stdout}\n${result.stderr}`);
    const source = `
      const assert = require('node:assert/strict');
      const fs = require('node:fs/promises');
      const gofd = require('@zc310/gofd');
      (async () => {
        assert.equal(gofd.version(), ${JSON.stringify(version)});
        const expected = 'gofd-' + process.platform + '-' + process.arch;
        assert.ok(gofd.libraryPath().includes('/node_modules/' + expected + '/'));
        const esm = await import('@zc310/gofd');
        const subpath = await import('@zc310/gofd/converter');
        assert.equal(esm.converter, gofd.converter);
        assert.equal(subpath.convert, gofd.converter.convert);
        const ofd = await gofd.converter.convert(
          Buffer.from('Name,Value\\n' + 'Hello,42\\n'.repeat(120)),
          { from: 'csv', to: 'ofd' });
        const pages = await gofd.converter.convertPages(ofd, { to: 'png', dpi: 24 });
        assert.ok(pages.length > 1);
        for (const page of pages) assert.equal(page.subarray(0, 8).toString('hex'), '89504e470d0a1a0a');
        const selected = await subpath.convert(ofd, { to: 'png', page: 2, dpi: 24 });
        assert.ok(selected.equals(pages[1]));
        await fs.writeFile('input.ofd', ofd);
        await gofd.converter.convertFile('input.ofd', 'pages.zip', { to: 'png', dpi: 24 });
        assert.equal((await fs.readFile('pages.zip')).subarray(0, 2).toString(), 'PK');
        console.log('隔离 npm 安装、平台库发现、ESM/CommonJS 和多页转换通过，共 ' + pages.length + ' 页');
      })().catch(error => { console.error(error); process.exitCode = 1; });
    `;
    result = spawnSync(process.execPath, ['-'], {
      input: source, cwd: directory, env, encoding: 'utf8',
    });
    assert.equal(result.status, 0, `${result.stdout}\n${result.stderr}`);
    process.stdout.write(result.stdout);
  } finally {
    await fs.rm(directory, { recursive: true, force: true });
  }
}

main().catch(error => { console.error(error); process.exitCode = 1; });
