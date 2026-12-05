//! Go OFD 引擎的安全 Rust 接口。
//!
//! 当前提供 [`converter`] 格式转换模块，各模块共用 [`CallOptions`]、
//! [`CancellationToken`] 和 [`Error`]。调用是同步的，在异步运行时中请放入
//! `spawn_blocking`。

mod call;
pub mod converter;
mod error;
mod ffi;

pub use call::{CallOptions, CancellationToken};
pub use error::{Error, ErrorKind};

/// 当前共享库的能力集合；未知能力位保留，方便后续扩展。
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct Capabilities {
    bits: u64,
}

impl Capabilities {
    pub fn bits(self) -> u64 {
        self.bits
    }

    pub fn supports_conversion(self) -> bool {
        self.bits & gofd_sys::OFD_CAP_CONVERTER != 0
    }
}

/// 查询共享库实际提供的能力，转换模块也会在调用前检查。
pub fn capabilities() -> Result<Capabilities, Error> {
    ffi::check_abi()?;
    // SAFETY: 已确认 ABI 兼容；查询不接受指针。
    Ok(Capabilities {
        bits: unsafe { gofd_sys::ofd_capabilities() },
    })
}

/// 查询共享库的发行版本，值来自 Makefile 的 VERSION。
pub fn version() -> Result<String, Error> {
    ffi::check_abi()?;
    // SAFETY: 已确认 ABI 兼容；结果立即交给资源守卫。
    let data = ffi::decode(unsafe { gofd_sys::ofd_version() })?;
    String::from_utf8(data).map_err(|_| Error::new(ErrorKind::Internal, "版本号不是 UTF-8"))
}
