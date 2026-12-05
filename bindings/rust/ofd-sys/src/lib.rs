//! OFD C ABI 原始绑定。通常应使用提供资源自动释放的 `gofd` 包。
//!
//! 所有布局和常量与 `cmd/ofd-shared/ofd.h` 对应。

use std::ffi::{c_char, c_uchar};

pub const OFD_ABI_VERSION: u32 = 1;
pub const OFD_OK: i32 = 0;
pub const OFD_INVALID_ARGUMENT: i32 = 1;
pub const OFD_PROCESSING_FAILED: i32 = 2;
pub const OFD_CANCELLED: i32 = 3;
pub const OFD_DEADLINE_EXCEEDED: i32 = 4;
pub const OFD_IO_ERROR: i32 = 5;
pub const OFD_INTERNAL_ERROR: i32 = 6;
pub const OFD_UNSUPPORTED: i32 = 7;
pub const OFD_CAP_CONVERTER: u64 = 1;

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct OfdCallOptions {
    pub struct_size: u32,
    pub abi_version: u32,
    pub timeout_ms: u64,
    pub cancel_token: u64,
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct OfdConvertOptions {
    pub struct_size: u32,
    pub abi_version: u32,
    pub page: i32,
    pub dpi: f64,
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct OfdResult {
    pub status: i32,
    pub data: *mut c_uchar,
    pub len: usize,
    pub message: *mut c_char,
}

extern "C" {
    pub fn ofd_abi_version() -> u32;
    pub fn ofd_capabilities() -> u64;
    pub fn ofd_version() -> OfdResult;
    /// # Safety
    ///
    /// 所有指针须在调用期间有效。input 至少可读 len 字节；字符串须以 NUL
    /// 结尾；from、options 和 call 可为 NULL。非空选项须正确填写结构大小和 ABI 版本。
    /// 结果须且只能释放一次。
    pub fn ofd_convert(
        input: *const c_uchar,
        len: usize,
        from: *const c_char,
        to: *const c_char,
        options: *const OfdConvertOptions,
        call: *const OfdCallOptions,
    ) -> OfdResult;
    /// # Safety
    ///
    /// 路径和格式须为有效的 NUL 结尾 UTF-8 字符串，from、options 和 call 可为 NULL。
    /// 指针在调用期间有效；结果须且只能释放一次。
    pub fn ofd_convert_file(
        input: *const c_char,
        output: *const c_char,
        from: *const c_char,
        to: *const c_char,
        options: *const OfdConvertOptions,
        call: *const OfdCallOptions,
    ) -> OfdResult;
    /// # Safety
    ///
    /// result 必须由本库返回，且此前没有被释放；释放后不得使用其中的指针。
    pub fn ofd_result_free(result: OfdResult);
    pub fn ofd_cancel_new() -> u64;
    pub fn ofd_cancel(token: u64);
    pub fn ofd_cancel_free(token: u64);
}
