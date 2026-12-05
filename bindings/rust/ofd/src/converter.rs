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
use std::{
    io::{Cursor, Read},
    mem::size_of,
    path::Path,
};

/// 转换专用配置，默认处理全部页面、96 DPI。超时和取消使用 [`CallOptions`]。
#[derive(Clone, Debug, Default)]
#[non_exhaustive]
pub struct ConvertOptions {
    /// 全局页码，从 1 开始；0 表示全部。PNG/JPEG/WebP/SVG 未选页返回 ZIP，选页返回单图。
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
/// PNG/JPEG/WebP/SVG 在 page=0 时返回全部页面的 ZIP，正页码返回单张图片。
/// TIFF 返回单个多页文件。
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

/// 一次解析并转换 PNG/JPEG/WebP/SVG，按全局页序返回独立图片字节。
///
/// page=0 返回全部页面，正数只返回选中页。整次转换共用超时和取消令牌；
/// 输入和全部结果暂存在内存中，失败时不返回部分页面。需要配套原生库。
///
/// ```no_run
/// use gofd::{converter::{convert_pages, ConvertOptions}, CallOptions};
///
/// let input = std::fs::read("input.ofd")?;
/// let pages = convert_pages(&input, "ofd", "png",
///     &ConvertOptions::default().with_dpi(150.0), &CallOptions::default())?;
/// let output = std::path::Path::new("/tmp/ofd/rust-pages");
/// std::fs::create_dir_all(output)?;
/// for (index, png) in pages.iter().enumerate() {
///     std::fs::write(output.join(format!("page-{}.png", index + 1)), png)?;
/// }
/// # Ok::<(), Box<dyn std::error::Error>>(())
/// ```
pub fn convert_pages(
    input: &[u8],
    from: &str,
    to: &str,
    options: &ConvertOptions,
    call: &CallOptions,
) -> Result<Vec<Vec<u8>>, Error> {
    if !matches!(
        to.trim().to_ascii_lowercase().trim_start_matches('.'),
        "png" | "jpg" | "jpeg" | "webp" | "svg"
    ) {
        return Err(Error::new(
            ErrorKind::InvalidArgument,
            "批量页面仅支持 PNG、JPEG、WebP 和 SVG",
        ));
    }
    let data = convert(input, from, to, options, call)?;
    if options.page != 0 {
        return Ok(vec![data]);
    }
    let zip_error = |error| Error::new(ErrorKind::Internal, format!("页面 ZIP 无效：{error}"));
    let mut archive = zip::ZipArchive::new(Cursor::new(data)).map_err(zip_error)?;
    let mut pages = Vec::with_capacity(archive.len());
    for index in 0..archive.len() {
        let mut file = archive.by_index(index).map_err(zip_error)?;
        let mut page = Vec::new();
        file.read_to_end(&mut page).map_err(|error| {
            Error::new(ErrorKind::Internal, format!("读取页面图片失败：{error}"))
        })?;
        pages.push(page);
    }
    Ok(pages)
}

/// 转换文件并写入新路径，拒绝覆盖任何已有文件。
///
/// PNG/JPEG/WebP/SVG 未选页时写入全部页面的 ZIP，正页码写入单张图片。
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
