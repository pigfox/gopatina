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
