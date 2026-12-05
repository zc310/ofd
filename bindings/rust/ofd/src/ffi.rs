use crate::{Error, ErrorKind};
use gofd_sys as sys;
use std::{
    ffi::{CStr, CString},
    slice,
};

pub(crate) fn check_abi() -> Result<(), Error> {
    // SAFETY: 查询函数不接受指针。
    let actual = unsafe { sys::ofd_abi_version() };
    if actual != sys::OFD_ABI_VERSION {
        return Err(Error::new(
            ErrorKind::IncompatibleAbi,
            format!("共享库 ABI 版本为 {actual}，需要 {}", sys::OFD_ABI_VERSION),
        ));
    }
    Ok(())
}

pub(crate) fn c_string(value: &str) -> Result<CString, Error> {
    CString::new(value)
        .map_err(|_| Error::new(ErrorKind::InvalidArgument, "路径或格式不能含 NUL 字符"))
}

struct OwnedResult(sys::OfdResult);

impl Drop for OwnedResult {
    fn drop(&mut self) {
        // SAFETY: 结果由共享库返回，所有出口均由本守卫释放一次。
        unsafe { sys::ofd_result_free(self.0) };
    }
}

pub(crate) fn decode(raw: sys::OfdResult) -> Result<Vec<u8>, Error> {
    let result = OwnedResult(raw);
    if result.0.status != sys::OFD_OK {
        let kind = match result.0.status {
            sys::OFD_INVALID_ARGUMENT => ErrorKind::InvalidArgument,
            sys::OFD_UNSUPPORTED => ErrorKind::Unsupported,
            sys::OFD_PROCESSING_FAILED => ErrorKind::ProcessingFailed,
            sys::OFD_CANCELLED => ErrorKind::Cancelled,
            sys::OFD_DEADLINE_EXCEEDED => ErrorKind::DeadlineExceeded,
            sys::OFD_IO_ERROR => ErrorKind::Io,
            _ => ErrorKind::Internal,
        };
        let message = if result.0.message.is_null() {
            "共享库未返回错误详情".into()
        } else {
            // SAFETY: ABI 保证非空 message 是有效的 NUL 结尾字符串，守卫仍持有结果。
            unsafe { CStr::from_ptr(result.0.message) }
                .to_string_lossy()
                .into_owned()
        };
        return Err(Error::new(kind, message));
    }
    if result.0.len == 0 {
        return Ok(Vec::new());
    }
    if result.0.data.is_null() || result.0.len > isize::MAX as usize {
        return Err(Error::new(ErrorKind::Internal, "共享库返回无效的缓冲区"));
    }
    // SAFETY: ABI 保证 data 可读 len 字节，结果守卫在复制完成后释放 C 内存。
    Ok(unsafe { slice::from_raw_parts(result.0.data, result.0.len) }.to_vec())
}
