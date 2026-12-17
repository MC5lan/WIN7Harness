use std::env;

#[link(wasm_import_module = "harness")]
extern "C" {
    fn log(level: i32, ptr: i32, len: i32);
    fn read_file(path_ptr: i32, path_len: i32, out_ptr: i32, out_cap: i32) -> i32;
    fn write_file(path_ptr: i32, path_len: i32, data_ptr: i32, data_len: i32) -> i32;
    fn http_get(url_ptr: i32, url_len: i32, out_ptr: i32, out_cap: i32) -> i32;
    fn config(key_ptr: i32, key_len: i32, out_ptr: i32, out_cap: i32) -> i32;
}

fn log_str(level: i32, s: &str) {
    unsafe { log(level, s.as_ptr() as i32, s.len() as i32) };
}

fn main() {
    let args: Vec<String> = env::args().collect();
    let input = args.get(1).cloned().unwrap_or_else(|| "input.txt".to_string());
    let output = args.get(2).cloned().unwrap_or_else(|| "output.txt".to_string());
    let http_output = args.get(3).cloned().unwrap_or_else(|| "http.txt".to_string());
    let http_url = args.get(4).cloned().unwrap_or_default();
    log_str(1, "capability fixture");
    let key = "test_key";
    let mut cbuf = [0u8; 128];
    let cn = unsafe {
        config(
            key.as_ptr() as i32,
            key.len() as i32,
            cbuf.as_mut_ptr() as i32,
            cbuf.len() as i32,
        )
    };
    let cfg = if cn > 0 {
        std::str::from_utf8(&cbuf[..cn as usize]).unwrap_or("?")
    } else {
        ""
    };
    log_str(1, &format!("config={}:{}", cn, cfg));
    let unknown = "not_declared";
    let un = unsafe {
        config(
            unknown.as_ptr() as i32,
            unknown.len() as i32,
            cbuf.as_mut_ptr() as i32,
            cbuf.len() as i32,
        )
    };
    log_str(1, &format!("config_unknown={}", un));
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
    if !http_url.is_empty() {
        let mut hbuf = [0u8; 128];
        let hn = unsafe {
            http_get(
                http_url.as_ptr() as i32,
                http_url.len() as i32,
                hbuf.as_mut_ptr() as i32,
                hbuf.len() as i32,
            )
        };
        log_str(1, &format!("http={}", hn));
        if hn > 0 {
            let w = unsafe {
                write_file(
                    http_output.as_ptr() as i32,
                    http_output.len() as i32,
                    hbuf.as_ptr() as i32,
                    hn,
                )
            };
            log_str(1, &format!("write_http={}", w));
        }
    }
}
