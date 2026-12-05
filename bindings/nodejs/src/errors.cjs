'use strict';

const ErrorCode = Object.freeze({
  INVALID_ARGUMENT: 'INVALID_ARGUMENT',
  PROCESSING_FAILED: 'PROCESSING_FAILED',
  CANCELLED: 'CANCELLED',
  DEADLINE_EXCEEDED: 'DEADLINE_EXCEEDED',
  IO_ERROR: 'IO_ERROR',
  INTERNAL_ERROR: 'INTERNAL_ERROR',
  UNSUPPORTED: 'UNSUPPORTED',
  LIBRARY_NOT_FOUND: 'LIBRARY_NOT_FOUND',
  ABI_MISMATCH: 'ABI_MISMATCH',
});

class OfdError extends Error {
  constructor(code, message, options) {
    super(message, options);
    this.name = 'OfdError';
    this.code = code;
  }
}

module.exports = { ErrorCode, OfdError };
