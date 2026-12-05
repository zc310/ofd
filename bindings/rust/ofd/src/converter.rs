//! 文档格式转换。格式名称、别名和输入自动识别复用 Go 转换注册表。
//!
//! ```no_run
//! use gofd::{converter::{convert, ConvertOptions}, CallOptions};
//!
//! let input = std::fs::read("input.ofd")?;
//! let pdf = convert(&input, "ofd", "pdf",
//!     &ConvertOptions::default(), &CallOptions::default())?;
//! # Ok::<(), Box<dyn std::error::Error>>(())
//! ```

use crate::{capabilities, ffi, CallOptions, Error, ErrorKind};
use std::{mem::size_of, path::Path};

/// 转换专用配置，默认处理全部页面、96 DPI。超时和取消使用 [`CallOptions`]。
#[derive(Clone, Debug, Default)]
#[non_exhaustive]
pub struct ConvertOptions {
    /// 全局页码，从 1 开始；0 表示全部。PNG/JPEG/WebP/SVG 必须指定页码。
    pub page: u32,
    /// 0 使用默认 DPI，其他值必须是有限正数。
    pub dpi: f64,
}

impl ConvertOptions {
    pub fn with_page(mut self, page: u32) -> Self {
        self.page = page;
        self
    }

    pub fn with_dpi(mut self, dpi: f64) -> Self {
        self.dpi = dpi;
        self
    }

    fn raw(&self) -> Result<gofd_sys::OfdConvertOptions, Error> {
        let page = i32::try_from(self.page)
            .map_err(|_| Error::new(ErrorKind::InvalidArgument, "页码过大"))?;
        Ok(gofd_sys::OfdConvertOptions {
            struct_size: size_of::<gofd_sys::OfdConvertOptions>() as u32,
            abi_version: gofd_sys::OFD_ABI_VERSION,
            page,
            dpi: self.dpi,
        })
    }
}

fn require_converter() -> Result<(), Error> {
    if !capabilities()?.supports_conversion() {
        return Err(Error::new(ErrorKind::Unsupported, "共享库未提供转换能力"));
    }
    Ok(())
}

/// 将内存中的文档转换为单个输出。from 为空时自动识别输入。
///
/// PNG/JPEG/WebP/SVG 必须通过 options.page 指定页码；多页图像可使用 TIFF。
/// 失败时不返回部分产物；输入和输出均使用内存。
pub fn convert(
    input: &[u8],
    from: &str,
    to: &str,
    options: &ConvertOptions,
    call: &CallOptions,
) -> Result<Vec<u8>, Error> {
    require_converter()?;
    let options = options.raw()?;
    let call = call.raw()?;
    let from = ffi::c_string(from)?;
    let to = ffi::c_string(to)?;
    // SAFETY: 所有指针均来自当前作用域，长度与切片一致；共享库同步完成调用。
    ffi::decode(unsafe {
        gofd_sys::ofd_convert(
            input.as_ptr(),
            input.len(),
            from.as_ptr(),
            to.as_ptr(),
            &options,
            &call,
        )
    })
}

/// 转换文件并写入新路径，拒绝覆盖任何已有文件。
///
/// 路径须为 UTF-8，父目录须已存在；转换完成后才创建输出文件。
/// 转换结果暂存在内存中；写入失败时清理本次创建的输出。
pub fn convert_file(
    input: impl AsRef<Path>,
    output: impl AsRef<Path>,
    from: &str,
    to: &str,
    options: &ConvertOptions,
    call: &CallOptions,
) -> Result<(), Error> {
    require_converter()?;
    let options = options.raw()?;
    let call = call.raw()?;
    let path_string = |path: &Path| {
        path.to_str()
            .ok_or_else(|| Error::new(ErrorKind::InvalidArgument, "文件路径必须为 UTF-8"))
            .and_then(ffi::c_string)
    };
    let input = path_string(input.as_ref())?;
    let output = path_string(output.as_ref())?;
    let from = ffi::c_string(from)?;
    let to = ffi::c_string(to)?;
    // SAFETY: 路径、格式和两组选项均在同步调用期间有效。
    ffi::decode(unsafe {
        gofd_sys::ofd_convert_file(
            input.as_ptr(),
            output.as_ptr(),
            from.as_ptr(),
            to.as_ptr(),
            &options,
            &call,
        )
    })?;
    Ok(())
}
