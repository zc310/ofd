import type { converter } from './index.js';

export type { ConvertOptions } from './index.js';
export const convert: typeof converter.convert;
export const convertFile: typeof converter.convertFile;
export const convertPages: typeof converter.convertPages;
