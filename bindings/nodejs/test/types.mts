import { converter, ErrorCode, OfdError, capabilities, setLibraryPath } from '@zc310/gofd';
import { convert, type ConvertOptions } from '@zc310/gofd/converter';
import type { Buffer } from 'node:buffer';

const options: ConvertOptions = { to: 'png', signal: new AbortController().signal, timeoutMs: 1000 };
const pages: Buffer[] = await converter.convertPages(new Uint8Array(), options);
const output: Buffer = await convert(pages[0], { from: 'ofd', to: 'pdf' });
const done: void = await converter.convertFile('in.ofd', 'out.pdf', { to: 'pdf' });
const bits: bigint = capabilities().bits;
setLibraryPath(null);
const error: OfdError = new OfdError(ErrorCode.CANCELLED, '取消');
void [output, done, bits, error];
// @ts-expect-error 输出格式必须明确指定。
converter.convert(new Uint8Array(), {});
// @ts-expect-error 内存输入不能是文件路径。
converter.convert('input.ofd', { to: 'pdf' });
