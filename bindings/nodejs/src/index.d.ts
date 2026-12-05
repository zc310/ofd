import type { Buffer } from 'node:buffer';

/** 转换选项；page=0 的 PNG/JPEG/WebP/SVG 输出为全部页的 ZIP。 */
export interface ConvertOptions {
  /** 输入格式；省略或空串时自动识别。 */
  from?: string;
  to: string;
  /** 全局页码，从 1 开始；0 或省略表示全部页面。 */
  page?: number;
  /** 0 或省略时使用默认 96 DPI。 */
  dpi?: number;
  /** 整次原生转换的超时毫秒数；必须为正数，向上取整。 */
  timeoutMs?: number;
  signal?: AbortSignal;
}

export type ErrorCode =
  | 'INVALID_ARGUMENT' | 'PROCESSING_FAILED' | 'CANCELLED'
  | 'DEADLINE_EXCEEDED' | 'IO_ERROR' | 'INTERNAL_ERROR' | 'UNSUPPORTED'
  | 'LIBRARY_NOT_FOUND' | 'ABI_MISMATCH';
export const ErrorCode: { readonly [K in ErrorCode]: K };

export class OfdError extends Error {
  readonly code: ErrorCode;
  constructor(code: ErrorCode, message: string, options?: ErrorOptions);
}

export const converter: {
  /** 异步转换，输入会在提交原生调用前复制；失败不返回部分结果。 */
  convert(input: Uint8Array, options: ConvertOptions): Promise<Buffer>;
  /** 写入新文件；父目录须已存在，拒绝覆盖任何已有文件。 */
  convertFile(input: string, output: string, options: ConvertOptions): Promise<void>;
  /** 一次解析并返回按页序排列的图片；指定正页码时只返回该页。 */
  convertPages(input: Uint8Array, options: ConvertOptions): Promise<Buffer[]>;
};

/** 查询实际加载的原生库版本。 */
export function version(): string;
export function capabilities(): { bits: bigint; supportsConversion: boolean };
export function libraryPath(): string;
/** 指定共享库文件或目录；null 恢复默认查找，转换在途时不能切换。 */
export function setLibraryPath(path: string | null): void;
