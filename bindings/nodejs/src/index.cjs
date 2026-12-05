'use strict';

const ffi = require('./ffi.cjs');
const { ErrorCode, OfdError } = require('./errors.cjs');
const converter = require('./converter.cjs');

function version() {
  const library = ffi.getLibrary();
  return ffi.decodeResult(library, library.version()).toString('utf8');
}

function capabilities() {
  const bits = BigInt(ffi.getLibrary().capabilities());
  return { bits, supportsConversion: Boolean(bits & 1n) };
}

function libraryPath() { return ffi.getLibrary().path; }

module.exports = {
  converter, ErrorCode, OfdError, version, capabilities, libraryPath,
  setLibraryPath: ffi.setLibraryPath,
};
