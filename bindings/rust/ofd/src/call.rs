use crate::{ffi, Error, ErrorKind};
use std::{mem::size_of, sync::Arc, time::Duration};

/// 各业务模块共用的调用配置，默认无超时且不绑定取消令牌。
///
/// 可使用构建方法设置选项，新增业务模块继续复用此类型。
#[derive(Clone, Debug, Default)]
#[non_exhaustive]
pub struct CallOptions {
    /// 超时按毫秒向上取整；None 表示无超时，Some(ZERO) 无效。
    pub timeout: Option<Duration>,
    /// 可选的跨线程取消令牌。
    pub cancellation: Option<CancellationToken>,
}

impl CallOptions {
    pub fn with_timeout(mut self, timeout: Duration) -> Self {
        self.timeout = Some(timeout);
        self
    }

    pub fn with_cancellation(mut self, token: CancellationToken) -> Self {
        self.cancellation = Some(token);
        self
    }

    pub(crate) fn raw(&self) -> Result<gofd_sys::OfdCallOptions, Error> {
        let timeout_ms = match self.timeout {
            None => 0,
            Some(duration) if duration.is_zero() => {
                return Err(Error::new(ErrorKind::InvalidArgument, "超时时间必须大于 0"));
            }
            Some(duration) => {
                let millis = duration.as_nanos().div_ceil(1_000_000);
                u64::try_from(millis)
                    .map_err(|_| Error::new(ErrorKind::InvalidArgument, "超时时间过大"))?
            }
        };
        Ok(gofd_sys::OfdCallOptions {
            struct_size: size_of::<gofd_sys::OfdCallOptions>() as u32,
            abi_version: gofd_sys::OFD_ABI_VERSION,
            timeout_ms,
            cancel_token: self.cancellation.as_ref().map_or(0, |token| token.0.id),
        })
    }
}

#[derive(Debug)]
struct Token {
    id: u64,
}

impl Drop for Token {
    fn drop(&mut self) {
        // SAFETY: 编号由本库创建，Arc 保证最后一个引用消失时只释放一次。
        unsafe { gofd_sys::ofd_cancel_free(self.id) };
    }
}

/// 可克隆、可跨线程共享的取消令牌。取消会影响使用它的所有操作，不能复位。
#[derive(Clone, Debug)]
pub struct CancellationToken(Arc<Token>);

impl CancellationToken {
    pub fn new() -> Result<Self, Error> {
        ffi::check_abi()?;
        // SAFETY: 创建函数不接受指针。
        let id = unsafe { gofd_sys::ofd_cancel_new() };
        if id == 0 {
            return Err(Error::new(ErrorKind::Internal, "无法创建取消令牌"));
        }
        Ok(Self(Arc::new(Token { id })))
    }

    pub fn cancel(&self) {
        // SAFETY: self 持有 Arc，调用期间不会释放令牌。
        unsafe { gofd_sys::ofd_cancel(self.0.id) };
    }
}
