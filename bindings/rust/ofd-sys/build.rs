use std::{env, path::PathBuf};

fn main() {
    println!("cargo:rerun-if-env-changed=DOCS_RS");
    println!("cargo:rerun-if-env-changed=OFD_LIB_DIR");
    // 文档构建只需要 Rust 声明，不探测或链接原生库。
    if env::var_os("DOCS_RS").is_some() {
        return;
    }
    let target = env::var("TARGET").expect("Cargo 未设置 TARGET");
    assert!(
        !target.contains("windows-msvc"),
        "Windows 当前支持 GNU 工具链，请使用 x86_64-pc-windows-gnu 和 MinGW-w64 构建共享库"
    );
    let directory = PathBuf::from(
        env::var_os("OFD_LIB_DIR")
            .expect("请先执行 make build-shared，再将 OFD_LIB_DIR 设置为共享库目录"),
    )
    .canonicalize()
    .expect("OFD_LIB_DIR 必须指向已存在的共享库目录");
    let filename = if target.contains("windows") {
        "libofd.dll"
    } else if target.contains("apple") {
        "libofd.dylib"
    } else {
        "libofd.so"
    };
    let library = directory.join(filename);
    assert!(library.is_file(), "找不到共享库：{}", library.display());
    println!("cargo:rerun-if-changed={}", library.display());
    println!("cargo:rustc-link-search=native={}", directory.display());
    println!("cargo:rustc-link-lib=dylib=ofd");
}
