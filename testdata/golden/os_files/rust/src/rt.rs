//! Runtime support for this crate, written by GoPatina: the few pieces
//! of Go behaviour that have no direct Rust spelling.

use std::fmt;
use std::sync::atomic::AtomicU64;
use std::sync::atomic::Ordering;

/// Ends the program on a panic the way Go does: the message on standard
/// error, then exit status 2. (Rust's default status is 101.)
pub fn exit_on_panic() {
    std::panic::set_hook(Box::new(|info| {
        let payload = info.payload();
        let raw = if let Some(s) = payload.downcast_ref::<&str>() {
            s.to_string()
        } else if let Some(s) = payload.downcast_ref::<String>() {
            s.clone()
        } else {
            String::from("unknown panic")
        };
        let msg = go_panic_message(&raw);
        let _ = std::io::Write::flush(&mut std::io::stdout());
        eprintln!("panic: {msg}");
        std::process::exit(2);
    }));
}

/// Panics from a Go panic(...) call carry a marker and are printed verbatim.
/// Rust's own runtime panics carry no marker; the messages Go programs can
/// observe from them are translated to Go's wording here.
fn go_panic_message(msg: &str) -> String {
    const USER: &str = "gopatina-user-panic:";
    if let Some(rest) = msg.strip_prefix(USER) {
        // Go's runtime indents each line after the first.
        return rest.replace('\n', "\n\t");
    }
    match msg {
        "attempt to divide by zero"
        | "attempt to calculate the remainder with a divisor of zero" => {
            return String::from("runtime error: integer divide by zero");
        }
        // A nil owned pointer read through: Option::unwrap on None.
        "called `Option::unwrap()` on a `None` value" => {
            return String::from(
                "runtime error: invalid memory address or nil pointer dereference",
            );
        }
        _ => {}
    }
    const INDEX: &str = "index out of bounds: the len is ";
    let parts = || {
        let rest = msg.strip_prefix(INDEX)?;
        let (len, index) = rest.split_once(" but the index is ")?;
        Some((len.parse::<u64>().ok()?, index.parse::<u64>().ok()?))
    };
    if let Some((len, index)) = parts() {
        // Go's signed index reaches Rust as a wrapped usize.
        let signed = index as i64;
        if signed < 0 {
            return format!("runtime error: index out of range [{signed}]");
        }
        return format!("runtime error: index out of range [{index}] with length {len}");
    }
    msg.to_string()
}

/// A Go error value made by errors.New or fmt.Errorf. Functions that
/// return (T, error) in Go return Result<T, Error> here. Each one is a new
/// pointer in Go, equal only to itself and its copies; id stands for that
/// identity. Errors compare by that identity (id), never by message.
#[derive(Clone, Debug)]
pub struct Error {
    message: String,
    id: u64,
}

impl Error {
    pub fn new(message: impl Into<String>) -> Error {
        Error {
            message: message.into(),
            id: error_id(),
        }
    }

    pub fn id(&self) -> u64 {
        self.id
    }
}

/// A new error identity.
pub fn error_id() -> u64 {
    static NEXT: AtomicU64 = AtomicU64::new(0);
    NEXT.fetch_add(1, Ordering::Relaxed)
}

impl fmt::Display for Error {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.pad(&self.message)
    }
}

/// Writes the parts one after the other, as Go's fmt does when it prints
/// a []byte with %s: the bytes as they are, valid UTF-8 or not.
pub fn write_bytes(w: &mut dyn std::io::Write, parts: &[&[u8]]) {
    for part in parts {
        let _ = w.write_all(part);
    }
}

/// A Go string that may hold bytes that are not valid UTF-8, as Go has
/// them (RFC 0024): compared, ordered and hashed by its bytes.
#[derive(Clone, Default, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct GoStr(std::sync::Arc<[u8]>);

/// A GoStr is hashed and compared as its bytes, so a map with GoStr keys
/// can be searched by the bytes of a []byte without making a GoStr.
impl std::borrow::Borrow<[u8]> for GoStr {
    fn borrow(&self) -> &[u8] {
        &self.0
    }
}

impl GoStr {
    /// The bytes of a valid string.
    pub fn of(s: &str) -> GoStr {
        GoStr(s.as_bytes().into())
    }

    /// string(b) of a []byte: a copy of its bytes.
    pub fn from_bytes(b: &[u8]) -> GoStr {
        GoStr(b.into())
    }

    /// s[low:high] of a string's bytes, or s[low:] when high is None, with
    /// Go's checks.
    pub fn slice(s: &[u8], low: i64, high: Option<i64>) -> GoStr {
        let n = s.len();
        let high = match high {
            Some(h) if h < 0 => panic!("runtime error: slice bounds out of range [:{h}]"),
            Some(h) if h as u64 > n as u64 => {
                panic!("runtime error: slice bounds out of range [:{h}] with length {n}")
            }
            Some(h) => h as usize,
            None => n,
        };
        if low < 0 {
            panic!("runtime error: slice bounds out of range [{low}:]");
        }
        if low as u64 > high as u64 {
            panic!("runtime error: slice bounds out of range [{low}:{high}]");
        }
        GoStr(s[low as usize..high].into())
    }

    /// x + y + ...: a new string of the parts' bytes.
    pub fn concat(parts: &[&[u8]]) -> GoStr {
        GoStr(parts.concat().into())
    }

    /// The byte offset and code point of each rune, as Go's range decodes
    /// them: each byte that does not begin a valid UTF-8 sequence is
    /// U+FFFD, of width 1.
    pub fn runes(&self) -> impl Iterator<Item = (i64, i32)> + '_ {
        let b = self.as_bytes();
        let mut i = 0;
        std::iter::from_fn(move || {
            if i >= b.len() {
                return None;
            }
            let start = i;
            let (r, w) = decode_rune(&b[i..]);
            i += w;
            Some((start as i64, r))
        })
    }

    pub fn as_bytes(&self) -> &[u8] {
        &self.0
    }

    pub fn len(&self) -> usize {
        self.0.len()
    }

    pub fn is_empty(&self) -> bool {
        self.0.is_empty()
    }
}

/// The first rune of b and its width, as Go's utf8.DecodeRune gives them:
/// U+FFFD of width 1 for a byte that does not begin a valid sequence.
pub fn decode_rune(b: &[u8]) -> (i32, usize) {
    let n = match b[0] {
        0x00..=0x7f => 1,
        0xc2..=0xdf => 2,
        0xe0..=0xef => 3,
        0xf0..=0xf4 => 4,
        _ => return (0xfffd, 1),
    };
    match b.get(..n).map(std::str::from_utf8) {
        Some(Ok(s)) => (s.chars().next().unwrap() as i32, n),
        _ => (0xfffd, 1),
    }
}

/// os.Args: the program's arguments, their bytes as it was given them.
pub fn os_args() -> &'static [GoStr] {
    static ARGS: std::sync::OnceLock<Vec<GoStr>> = std::sync::OnceLock::new();
    ARGS.get_or_init(|| {
        use std::os::unix::ffi::OsStrExt;
        std::env::args_os()
            .map(|a| GoStr::from_bytes(a.as_bytes()))
            .collect()
    })
}

/// Go's syscall.Errno.Error(): the text of errno e, "errno N" when Go
/// has none. The tables are syscall/zerrors_<goos>_<goarch>.go's
/// (generated by TestErrnos; do not edit).
pub fn errno_text(e: i32) -> String {
    #[cfg(all(target_os = "linux", target_arch = "x86_64"))]
    const ERRORS: &[&str] = &[
        "",
        "operation not permitted",
        "no such file or directory",
        "no such process",
        "interrupted system call",
        "input/output error",
        "no such device or address",
        "argument list too long",
        "exec format error",
        "bad file descriptor",
        "no child processes",
        "resource temporarily unavailable",
        "cannot allocate memory",
        "permission denied",
        "bad address",
        "block device required",
        "device or resource busy",
        "file exists",
        "invalid cross-device link",
        "no such device",
        "not a directory",
        "is a directory",
        "invalid argument",
        "too many open files in system",
        "too many open files",
        "inappropriate ioctl for device",
        "text file busy",
        "file too large",
        "no space left on device",
        "illegal seek",
        "read-only file system",
        "too many links",
        "broken pipe",
        "numerical argument out of domain",
        "numerical result out of range",
        "resource deadlock avoided",
        "file name too long",
        "no locks available",
        "function not implemented",
        "directory not empty",
        "too many levels of symbolic links",
        "",
        "no message of desired type",
        "identifier removed",
        "channel number out of range",
        "level 2 not synchronized",
        "level 3 halted",
        "level 3 reset",
        "link number out of range",
        "protocol driver not attached",
        "no CSI structure available",
        "level 2 halted",
        "invalid exchange",
        "invalid request descriptor",
        "exchange full",
        "no anode",
        "invalid request code",
        "invalid slot",
        "",
        "bad font file format",
        "device not a stream",
        "no data available",
        "timer expired",
        "out of streams resources",
        "machine is not on the network",
        "package not installed",
        "object is remote",
        "link has been severed",
        "advertise error",
        "srmount error",
        "communication error on send",
        "protocol error",
        "multihop attempted",
        "RFS specific error",
        "bad message",
        "value too large for defined data type",
        "name not unique on network",
        "file descriptor in bad state",
        "remote address changed",
        "can not access a needed shared library",
        "accessing a corrupted shared library",
        ".lib section in a.out corrupted",
        "attempting to link in too many shared libraries",
        "cannot exec a shared library directly",
        "invalid or incomplete multibyte or wide character",
        "interrupted system call should be restarted",
        "streams pipe error",
        "too many users",
        "socket operation on non-socket",
        "destination address required",
        "message too long",
        "protocol wrong type for socket",
        "protocol not available",
        "protocol not supported",
        "socket type not supported",
        "operation not supported",
        "protocol family not supported",
        "address family not supported by protocol",
        "address already in use",
        "cannot assign requested address",
        "network is down",
        "network is unreachable",
        "network dropped connection on reset",
        "software caused connection abort",
        "connection reset by peer",
        "no buffer space available",
        "transport endpoint is already connected",
        "transport endpoint is not connected",
        "cannot send after transport endpoint shutdown",
        "too many references: cannot splice",
        "connection timed out",
        "connection refused",
        "host is down",
        "no route to host",
        "operation already in progress",
        "operation now in progress",
        "stale file handle",
        "structure needs cleaning",
        "not a XENIX named type file",
        "no XENIX semaphores available",
        "is a named type file",
        "remote I/O error",
        "disk quota exceeded",
        "no medium found",
        "wrong medium type",
        "operation canceled",
        "required key not available",
        "key has expired",
        "key has been revoked",
        "key was rejected by service",
        "owner died",
        "state not recoverable",
        "operation not possible due to RF-kill",
    ];
    #[cfg(all(target_os = "linux", target_arch = "aarch64"))]
    const ERRORS: &[&str] = &[
        "",
        "operation not permitted",
        "no such file or directory",
        "no such process",
        "interrupted system call",
        "input/output error",
        "no such device or address",
        "argument list too long",
        "exec format error",
        "bad file descriptor",
        "no child processes",
        "resource temporarily unavailable",
        "cannot allocate memory",
        "permission denied",
        "bad address",
        "block device required",
        "device or resource busy",
        "file exists",
        "invalid cross-device link",
        "no such device",
        "not a directory",
        "is a directory",
        "invalid argument",
        "too many open files in system",
        "too many open files",
        "inappropriate ioctl for device",
        "text file busy",
        "file too large",
        "no space left on device",
        "illegal seek",
        "read-only file system",
        "too many links",
        "broken pipe",
        "numerical argument out of domain",
        "numerical result out of range",
        "resource deadlock avoided",
        "file name too long",
        "no locks available",
        "function not implemented",
        "directory not empty",
        "too many levels of symbolic links",
        "",
        "no message of desired type",
        "identifier removed",
        "channel number out of range",
        "level 2 not synchronized",
        "level 3 halted",
        "level 3 reset",
        "link number out of range",
        "protocol driver not attached",
        "no CSI structure available",
        "level 2 halted",
        "invalid exchange",
        "invalid request descriptor",
        "exchange full",
        "no anode",
        "invalid request code",
        "invalid slot",
        "",
        "bad font file format",
        "device not a stream",
        "no data available",
        "timer expired",
        "out of streams resources",
        "machine is not on the network",
        "package not installed",
        "object is remote",
        "link has been severed",
        "advertise error",
        "srmount error",
        "communication error on send",
        "protocol error",
        "multihop attempted",
        "RFS specific error",
        "bad message",
        "value too large for defined data type",
        "name not unique on network",
        "file descriptor in bad state",
        "remote address changed",
        "can not access a needed shared library",
        "accessing a corrupted shared library",
        ".lib section in a.out corrupted",
        "attempting to link in too many shared libraries",
        "cannot exec a shared library directly",
        "invalid or incomplete multibyte or wide character",
        "interrupted system call should be restarted",
        "streams pipe error",
        "too many users",
        "socket operation on non-socket",
        "destination address required",
        "message too long",
        "protocol wrong type for socket",
        "protocol not available",
        "protocol not supported",
        "socket type not supported",
        "operation not supported",
        "protocol family not supported",
        "address family not supported by protocol",
        "address already in use",
        "cannot assign requested address",
        "network is down",
        "network is unreachable",
        "network dropped connection on reset",
        "software caused connection abort",
        "connection reset by peer",
        "no buffer space available",
        "transport endpoint is already connected",
        "transport endpoint is not connected",
        "cannot send after transport endpoint shutdown",
        "too many references: cannot splice",
        "connection timed out",
        "connection refused",
        "host is down",
        "no route to host",
        "operation already in progress",
        "operation now in progress",
        "stale file handle",
        "structure needs cleaning",
        "not a XENIX named type file",
        "no XENIX semaphores available",
        "is a named type file",
        "remote I/O error",
        "disk quota exceeded",
        "no medium found",
        "wrong medium type",
        "operation canceled",
        "required key not available",
        "key has expired",
        "key has been revoked",
        "key was rejected by service",
        "owner died",
        "state not recoverable",
        "operation not possible due to RF-kill",
        "memory page has hardware error",
    ];
    #[cfg(all(target_os = "macos", target_arch = "x86_64"))]
    const ERRORS: &[&str] = &[
        "",
        "operation not permitted",
        "no such file or directory",
        "no such process",
        "interrupted system call",
        "input/output error",
        "device not configured",
        "argument list too long",
        "exec format error",
        "bad file descriptor",
        "no child processes",
        "resource deadlock avoided",
        "cannot allocate memory",
        "permission denied",
        "bad address",
        "block device required",
        "resource busy",
        "file exists",
        "cross-device link",
        "operation not supported by device",
        "not a directory",
        "is a directory",
        "invalid argument",
        "too many open files in system",
        "too many open files",
        "inappropriate ioctl for device",
        "text file busy",
        "file too large",
        "no space left on device",
        "illegal seek",
        "read-only file system",
        "too many links",
        "broken pipe",
        "numerical argument out of domain",
        "result too large",
        "resource temporarily unavailable",
        "operation now in progress",
        "operation already in progress",
        "socket operation on non-socket",
        "destination address required",
        "message too long",
        "protocol wrong type for socket",
        "protocol not available",
        "protocol not supported",
        "socket type not supported",
        "operation not supported",
        "protocol family not supported",
        "address family not supported by protocol family",
        "address already in use",
        "can't assign requested address",
        "network is down",
        "network is unreachable",
        "network dropped connection on reset",
        "software caused connection abort",
        "connection reset by peer",
        "no buffer space available",
        "socket is already connected",
        "socket is not connected",
        "can't send after socket shutdown",
        "too many references: can't splice",
        "operation timed out",
        "connection refused",
        "too many levels of symbolic links",
        "file name too long",
        "host is down",
        "no route to host",
        "directory not empty",
        "too many processes",
        "too many users",
        "disc quota exceeded",
        "stale NFS file handle",
        "too many levels of remote in path",
        "RPC struct is bad",
        "RPC version wrong",
        "RPC prog. not avail",
        "program version wrong",
        "bad procedure for program",
        "no locks available",
        "function not implemented",
        "inappropriate file type or format",
        "authentication error",
        "need authenticator",
        "device power is off",
        "device error",
        "value too large to be stored in data type",
        "bad executable (or shared library)",
        "bad CPU type in executable",
        "shared library version mismatch",
        "malformed Mach-o file",
        "operation canceled",
        "identifier removed",
        "no message of desired type",
        "illegal byte sequence",
        "attribute not found",
        "bad message",
        "EMULTIHOP (Reserved)",
        "no message available on STREAM",
        "ENOLINK (Reserved)",
        "no STREAM resources",
        "not a STREAM",
        "protocol error",
        "STREAM ioctl timeout",
        "operation not supported on socket",
        "policy not found",
        "state not recoverable",
        "previous owner died",
    ];
    #[cfg(all(target_os = "macos", target_arch = "aarch64"))]
    const ERRORS: &[&str] = &[
        "",
        "operation not permitted",
        "no such file or directory",
        "no such process",
        "interrupted system call",
        "input/output error",
        "device not configured",
        "argument list too long",
        "exec format error",
        "bad file descriptor",
        "no child processes",
        "resource deadlock avoided",
        "cannot allocate memory",
        "permission denied",
        "bad address",
        "block device required",
        "resource busy",
        "file exists",
        "cross-device link",
        "operation not supported by device",
        "not a directory",
        "is a directory",
        "invalid argument",
        "too many open files in system",
        "too many open files",
        "inappropriate ioctl for device",
        "text file busy",
        "file too large",
        "no space left on device",
        "illegal seek",
        "read-only file system",
        "too many links",
        "broken pipe",
        "numerical argument out of domain",
        "result too large",
        "resource temporarily unavailable",
        "operation now in progress",
        "operation already in progress",
        "socket operation on non-socket",
        "destination address required",
        "message too long",
        "protocol wrong type for socket",
        "protocol not available",
        "protocol not supported",
        "socket type not supported",
        "operation not supported",
        "protocol family not supported",
        "address family not supported by protocol family",
        "address already in use",
        "can't assign requested address",
        "network is down",
        "network is unreachable",
        "network dropped connection on reset",
        "software caused connection abort",
        "connection reset by peer",
        "no buffer space available",
        "socket is already connected",
        "socket is not connected",
        "can't send after socket shutdown",
        "too many references: can't splice",
        "operation timed out",
        "connection refused",
        "too many levels of symbolic links",
        "file name too long",
        "host is down",
        "no route to host",
        "directory not empty",
        "too many processes",
        "too many users",
        "disc quota exceeded",
        "stale NFS file handle",
        "too many levels of remote in path",
        "RPC struct is bad",
        "RPC version wrong",
        "RPC prog. not avail",
        "program version wrong",
        "bad procedure for program",
        "no locks available",
        "function not implemented",
        "inappropriate file type or format",
        "authentication error",
        "need authenticator",
        "device power is off",
        "device error",
        "value too large to be stored in data type",
        "bad executable (or shared library)",
        "bad CPU type in executable",
        "shared library version mismatch",
        "malformed Mach-o file",
        "operation canceled",
        "identifier removed",
        "no message of desired type",
        "illegal byte sequence",
        "attribute not found",
        "bad message",
        "EMULTIHOP (Reserved)",
        "no message available on STREAM",
        "ENOLINK (Reserved)",
        "no STREAM resources",
        "not a STREAM",
        "protocol error",
        "STREAM ioctl timeout",
        "operation not supported on socket",
        "policy not found",
        "state not recoverable",
        "previous owner died",
        "interface output queue is full",
    ];
    match usize::try_from(e).ok().and_then(|i| ERRORS.get(i)) {
        Some(s) if !s.is_empty() => s.to_string(),
        _ => format!("errno {e}"),
    }
}

/// os.ReadFile's error, an *fs.PathError: the operation, the name as Go
/// was given it, and the errno. Each is a new pointer in Go, equal only
/// to itself and its copies, as an Error is.
#[derive(Clone, Debug)]
pub struct PathError {
    op: &'static str,
    path: Vec<u8>,
    errno: i32,
    id: u64,
}

impl PathError {
    pub fn id(&self) -> u64 {
        self.id
    }

    /// Error(), as bytes, since the name may not be valid UTF-8.
    pub fn bytes(&self) -> Vec<u8> {
        let mut b = self.op.as_bytes().to_vec();
        b.push(b' ');
        b.extend_from_slice(&self.path);
        b.extend_from_slice(b": ");
        b.extend_from_slice(errno_text(self.errno).as_bytes());
        b
    }
}

impl std::fmt::Display for PathError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        // A name that may not be valid UTF-8 makes an error printed only
        // through bytes (the subset's osfiles.go), so this one is valid.
        let b = self.bytes();
        f.pad(std::str::from_utf8(&b).expect("an os.ReadFile error printed as a string"))
    }
}

/// Go's os.ReadFile: the file's bytes, and the error, with what was read
/// before a failed read, as Go returns them.
pub fn read_file(name: &[u8]) -> (Vec<u8>, Option<PathError>) {
    use std::io::Read;
    use std::os::unix::ffi::OsStrExt;
    let err = |op, errno| {
        Some(PathError {
            op,
            path: name.to_vec(),
            errno,
            id: error_id(),
        })
    };
    if name.contains(&0) {
        return (Vec::new(), err("open", 22)); // EINVAL, as syscall.ByteSliceFromString
    }
    let mut f = match std::fs::File::open(std::ffi::OsStr::from_bytes(name)) {
        Ok(f) => f,
        Err(e) => return (Vec::new(), err("open", e.raw_os_error().unwrap_or(5))),
    };
    let mut data = Vec::new();
    match f.read_to_end(&mut data) {
        Ok(_) => (data, None),
        Err(e) => (data, err("read", e.raw_os_error().unwrap_or(5))),
    }
}
