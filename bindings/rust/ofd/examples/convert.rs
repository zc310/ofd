use gofd::{
    converter::{convert_file, ConvertOptions},
    CallOptions,
};
use std::{env, error::Error, time::Duration};

fn main() -> Result<(), Box<dyn Error>> {
    let args: Vec<_> = env::args().skip(1).collect();
    if args.len() != 3 {
        return Err("用法：convert <输入路径> <新输出路径> <输出格式>".into());
    }
    convert_file(
        &args[0],
        &args[1],
        "",
        &args[2],
        &ConvertOptions::default(),
        &CallOptions::default().with_timeout(Duration::from_secs(60)),
    )?;
    Ok(())
}
