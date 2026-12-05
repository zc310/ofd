use gofd::{
    capabilities,
    converter::{convert, convert_file, convert_pages, ConvertOptions},
    version, CallOptions, CancellationToken, ErrorKind,
};
use std::{
    fs,
    mem::size_of,
    path::PathBuf,
    ptr,
    sync::atomic::{AtomicU64, Ordering},
    thread,
    time::Duration,
};

const CSV: &[u8] = b"Name,Value\nHelloRust,42\n";

fn document() -> Vec<u8> {
    convert(
        CSV,
        "csv",
        "ofd",
        &ConvertOptions::default(),
        &CallOptions::default(),
    )
    .expect("CSV 导入 OFD")
}

#[test]
fn memory_conversion_reuses_call_options_with_distinct_conversion_options() {
    let input = document();
    assert!(input.starts_with(b"PK"));
    let call = CallOptions::default().with_timeout(Duration::from_secs(30));
    let options = ConvertOptions::default();
    let pdf = convert(&input, "", ".pdf", &options, &call).unwrap();
    assert!(pdf.starts_with(b"%PDF-"));
    let text = convert(&input, "ofd", "txt", &options, &call).unwrap();
    assert!(String::from_utf8(text).unwrap().contains("HelloRust"));
    let png = convert(
        &input,
        "ofd",
        "png",
        &ConvertOptions::default().with_page(1).with_dpi(24.0),
        &call,
    )
    .unwrap();
    assert!(png.starts_with(b"\x89PNG\r\n\x1a\n"));
    assert!(!version().unwrap().is_empty());
    assert!(capabilities().unwrap().supports_conversion());
}

#[test]
fn all_png_pages_are_returned_in_order_and_match_individual_conversion() {
    let csv = format!("Name,Value\n{}", "HelloRust,42\n".repeat(120));
    let call = CallOptions::default();
    let input = convert(
        csv.as_bytes(),
        "csv",
        "ofd",
        &ConvertOptions::default(),
        &call,
    )
    .unwrap();
    let options = ConvertOptions::default().with_dpi(24.0);
    let pages = convert_pages(&input, "", "png", &options, &call).unwrap();
    assert!(pages.len() > 1);
    let raw = convert(&input, "", "png", &options, &call).unwrap();
    assert!(raw.starts_with(b"PK"));
    let archive = zip::ZipArchive::new(std::io::Cursor::new(raw)).unwrap();
    assert_eq!(archive.len(), pages.len());
    for (index, png) in pages.iter().enumerate() {
        assert!(png.starts_with(b"\x89PNG\r\n\x1a\n"));
        let selected = options.clone().with_page(index as u32 + 1);
        assert_eq!(
            *png,
            convert(&input, "ofd", "png", &selected, &call).unwrap()
        );
    }
    let selected = convert_pages(&input, "ofd", "png", &options.with_page(2), &call).unwrap();
    assert_eq!(selected, vec![pages[1].clone()]);
}

#[test]
fn page_conversion_supports_imports_formats_and_distinct_errors() {
    let options = ConvertOptions::default().with_dpi(24.0);
    let call = CallOptions::default();
    for (format, magic) in [
        ("png", b"\x89PNG".as_slice()),
        ("jpg", b"\xff\xd8".as_slice()),
        ("webp", b"RIFF".as_slice()),
    ] {
        let pages = convert_pages(CSV, "csv", format, &options, &call).unwrap();
        assert_eq!(pages.len(), 1);
        assert!(pages[0].starts_with(magic));
    }
    let svg = convert_pages(CSV, "csv", "svg", &options, &call).unwrap();
    assert!(String::from_utf8_lossy(&svg[0]).contains("<svg"));
    for format in ["pdf", "tiff", "ofd", ""] {
        assert_eq!(
            convert_pages(CSV, "csv", format, &options, &call)
                .unwrap_err()
                .kind(),
            ErrorKind::InvalidArgument,
        );
    }
    assert_eq!(
        convert_pages(b"invalid", "ofd", "png", &options, &call)
            .unwrap_err()
            .kind(),
        ErrorKind::ProcessingFailed,
    );
    let token = CancellationToken::new().unwrap();
    token.cancel();
    assert_eq!(
        convert_pages(CSV, "csv", "png", &options, &call.with_cancellation(token))
            .unwrap_err()
            .kind(),
        ErrorKind::Cancelled,
    );
}

#[test]
fn invalid_arguments_unsupported_formats_and_processing_errors_are_distinct() {
    for (to, options, call) in [
        ("p\0df", ConvertOptions::default(), CallOptions::default()),
        ("", ConvertOptions::default(), CallOptions::default()),
        (
            "pdf",
            ConvertOptions::default().with_dpi(f64::NAN),
            CallOptions::default(),
        ),
        (
            "pdf",
            ConvertOptions::default().with_page(u32::MAX),
            CallOptions::default(),
        ),
        (
            "pdf",
            ConvertOptions::default(),
            CallOptions::default().with_timeout(Duration::ZERO),
        ),
        (
            "pdf",
            ConvertOptions::default(),
            CallOptions::default().with_timeout(Duration::MAX),
        ),
    ] {
        assert_eq!(
            convert(b"invalid", "ofd", to, &options, &call)
                .unwrap_err()
                .kind(),
            ErrorKind::InvalidArgument
        );
    }
    let options = ConvertOptions::default();
    let call = CallOptions::default();
    for (from, to) in [("ofd", "unknown"), ("unknown", "pdf")] {
        assert_eq!(
            convert(b"invalid", from, to, &options, &call)
                .unwrap_err()
                .kind(),
            ErrorKind::Unsupported
        );
    }
    assert_eq!(
        convert(b"invalid", "ofd", "pdf", &options, &call)
            .unwrap_err()
            .kind(),
        ErrorKind::ProcessingFailed
    );
    assert_eq!(
        convert(b"", "ofd", "pdf", &options, &call)
            .unwrap_err()
            .kind(),
        ErrorKind::InvalidArgument
    );
}

#[test]
fn cloned_tokens_cancel_from_another_thread_and_remain_owned_by_call_options() {
    let token = CancellationToken::new().unwrap();
    let call = CallOptions::default().with_cancellation(token.clone());
    thread::spawn(move || token.cancel()).join().unwrap();
    assert_eq!(
        convert(b"invalid", "ofd", "pdf", &ConvertOptions::default(), &call)
            .unwrap_err()
            .kind(),
        ErrorKind::Cancelled
    );
}

#[test]
fn conversion_timeout_survives_the_c_abi_as_a_distinct_error() {
    let input = format!("Name,Value\n{}", "HelloRust,42\n".repeat(20_000));
    let error = convert(
        input.as_bytes(),
        "csv",
        "ofd",
        &ConvertOptions::default(),
        &CallOptions::default().with_timeout(Duration::from_millis(1)),
    )
    .unwrap_err();
    assert_eq!(error.kind(), ErrorKind::DeadlineExceeded);
}

#[test]
fn concurrent_calls_keep_results_and_errors_separate() {
    thread::scope(|scope| {
        for _ in 0..4 {
            scope.spawn(|| {
                for _ in 0..4 {
                    let options = ConvertOptions::default();
                    let call = CallOptions::default();
                    let output = convert(CSV, "csv", "text", &options, &call).unwrap();
                    assert!(String::from_utf8(output).unwrap().contains("HelloRust"));
                    assert_eq!(
                        convert(b"invalid", "ofd", "pdf", &options, &call)
                            .unwrap_err()
                            .kind(),
                        ErrorKind::ProcessingFailed
                    );
                }
            });
        }
    });
}

struct TestDirectory(PathBuf);

impl TestDirectory {
    fn new() -> Self {
        static NEXT: AtomicU64 = AtomicU64::new(0);
        let parent = std::env::temp_dir().join("ofd");
        fs::create_dir_all(&parent).unwrap();
        loop {
            let path = parent.join(format!(
                "rust-test-{}-{}",
                std::process::id(),
                NEXT.fetch_add(1, Ordering::Relaxed)
            ));
            match fs::create_dir(&path) {
                Ok(()) => return Self(path),
                Err(error) if error.kind() == std::io::ErrorKind::AlreadyExists => continue,
                Err(error) => panic!("创建测试目录失败：{error}"),
            }
        }
    }
}

impl Drop for TestDirectory {
    fn drop(&mut self) {
        fs::remove_dir_all(&self.0).unwrap();
    }
}

#[test]
fn file_conversion_uses_utf8_paths_and_preserves_existing_files() {
    let directory = TestDirectory::new();
    let input = directory.0.join("输入.ofd");
    let output = directory.0.join("输出.pdf");
    let source = document();
    fs::write(&input, &source).unwrap();
    let options = ConvertOptions::default();
    let call = CallOptions::default();
    convert_file(&input, &output, "", "pdf", &options, &call).unwrap();
    let pdf = fs::read(&output).unwrap();
    assert!(pdf.starts_with(b"%PDF-"));
    assert_eq!(
        convert_file(&input, &output, "", "pdf", &options, &call)
            .unwrap_err()
            .kind(),
        ErrorKind::Io
    );
    assert_eq!(fs::read(&output).unwrap(), pdf);
    assert_eq!(
        convert_file(&input, &input, "", "pdf", &options, &call)
            .unwrap_err()
            .kind(),
        ErrorKind::Io
    );
    assert_eq!(fs::read(&input).unwrap(), source);
    let missing = directory.0.join("missing.ofd");
    let failed = directory.0.join("failed.pdf");
    assert_eq!(
        convert_file(&missing, &failed, "ofd", "pdf", &options, &call)
            .unwrap_err()
            .kind(),
        ErrorKind::Io
    );
    assert!(!failed.exists());
    let zip_path = directory.0.join("pages.zip");
    convert_file(
        &input,
        &zip_path,
        "",
        "png",
        &ConvertOptions::default().with_dpi(24.0),
        &call,
    )
    .unwrap();
    let archive = zip::ZipArchive::new(std::io::Cursor::new(fs::read(zip_path).unwrap())).unwrap();
    assert_eq!(archive.len(), 1);
}

fn raw_convert(
    options: Option<&gofd_sys::OfdConvertOptions>,
    call: Option<&gofd_sys::OfdCallOptions>,
) -> (i32, Vec<u8>) {
    // SAFETY: 输入及 NUL 结尾字符串在同步调用期间有效，配置均为有效引用或 NULL。
    // 测试复制结果后，只通过库提供的函数释放一次。
    unsafe {
        let result = gofd_sys::ofd_convert(
            CSV.as_ptr(),
            CSV.len(),
            b"csv\0".as_ptr().cast(),
            b"ofd\0".as_ptr().cast(),
            options.map_or(ptr::null(), |value| value as *const _),
            call.map_or(ptr::null(), |value| value as *const _),
        );
        let bytes = if result.len == 0 {
            Vec::new()
        } else {
            std::slice::from_raw_parts(result.data, result.len).to_vec()
        };
        let status = result.status;
        if status != gofd_sys::OFD_OK {
            assert!(result.data.is_null());
            assert_eq!(result.len, 0);
            assert!(!result.message.is_null());
        }
        gofd_sys::ofd_result_free(result);
        (status, bytes)
    }
}

#[test]
fn c_abi_validates_each_options_header_and_defaults_null_independently() {
    let options = gofd_sys::OfdConvertOptions {
        struct_size: size_of::<gofd_sys::OfdConvertOptions>() as u32,
        abi_version: gofd_sys::OFD_ABI_VERSION,
        page: 0,
        dpi: 0.0,
    };
    let call = gofd_sys::OfdCallOptions {
        struct_size: size_of::<gofd_sys::OfdCallOptions>() as u32,
        abi_version: gofd_sys::OFD_ABI_VERSION,
        timeout_ms: 0,
        cancel_token: 0,
    };
    for (options, call) in [
        (None, None),
        (Some(&options), None),
        (None, Some(&call)),
        (Some(&options), Some(&call)),
    ] {
        let (status, bytes) = raw_convert(options, call);
        assert_eq!(status, gofd_sys::OFD_OK);
        assert!(bytes.starts_with(b"PK"));
    }
    for invalid in [
        gofd_sys::OfdConvertOptions {
            struct_size: 0,
            ..options
        },
        gofd_sys::OfdConvertOptions {
            abi_version: 99,
            ..options
        },
    ] {
        assert_eq!(
            raw_convert(Some(&invalid), Some(&call)).0,
            gofd_sys::OFD_INVALID_ARGUMENT
        );
    }
    for invalid in [
        gofd_sys::OfdCallOptions {
            struct_size: 0,
            ..call
        },
        gofd_sys::OfdCallOptions {
            abi_version: 99,
            ..call
        },
    ] {
        assert_eq!(
            raw_convert(Some(&options), Some(&invalid)).0,
            gofd_sys::OFD_INVALID_ARGUMENT
        );
    }
}

#[test]
fn c_abi_ignores_unknown_trailing_fields_within_the_same_abi_version() {
    #[repr(C)]
    struct ExtendedConvert {
        base: gofd_sys::OfdConvertOptions,
        future: u64,
    }
    #[repr(C)]
    struct ExtendedCall {
        base: gofd_sys::OfdCallOptions,
        future: u64,
    }
    let options = ExtendedConvert {
        base: gofd_sys::OfdConvertOptions {
            struct_size: size_of::<ExtendedConvert>() as u32,
            abi_version: gofd_sys::OFD_ABI_VERSION,
            page: 0,
            dpi: 0.0,
        },
        future: u64::MAX,
    };
    let call = ExtendedCall {
        base: gofd_sys::OfdCallOptions {
            struct_size: size_of::<ExtendedCall>() as u32,
            abi_version: gofd_sys::OFD_ABI_VERSION,
            timeout_ms: 0,
            cancel_token: 0,
        },
        future: u64::MAX,
    };
    let (status, bytes) = raw_convert(Some(&options.base), Some(&call.base));
    assert_eq!(status, gofd_sys::OFD_OK);
    assert!(bytes.starts_with(b"PK"));
}
