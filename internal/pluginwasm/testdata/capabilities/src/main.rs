use std::env;

#[link(wasm_import_module = "harness")]
extern "C" {
    fn log(level: i32, ptr: i32, len: i32);
    fn read_file(path_ptr: i32, path_len: i32, out_ptr: i32, out_cap: i32) -> i32;
    fn write_file(path_ptr: i32, path_len: i32, data_ptr: i32, data_len: i32) -> i32;
}

fn log_str(level: i32, s: &str) {
    unsafe { log(level, s.as_ptr() as i32, s.len() as i32) };
}

fn main() {
    let args: Vec<String> = env::args().collect();
    let input = args.get(1).cloned().unwrap_or_else(|| "input.txt".to_string());
    let output = args.get(2).cloned().unwrap_or_else(|| "output.txt".to_string());
    log_str(1, "capability fixture");
    let mut buf = [0u8; 128];
    let n = unsafe {
        read_file(
            input.as_ptr() as i32,
            input.len() as i32,
            buf.as_mut_ptr() as i32,
            buf.len() as i32,
        )
    };
    log_str(1, &format!("read={}", n));
    if n > 0 {
        let w = unsafe {
            write_file(
                output.as_ptr() as i32,
                output.len() as i32,
                buf.as_ptr() as i32,
                n,
            )
        };
        log_str(1, &format!("write={}", w));
    }
}
