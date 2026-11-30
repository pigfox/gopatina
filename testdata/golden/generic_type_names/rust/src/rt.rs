//! Runtime support for this crate, written by GoPatina: the few pieces
//! of Go behaviour that have no direct Rust spelling.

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

/// %v of a slice inside another value (a struct's field, an interface's
/// dynamic value): its elements' %v, in brackets.
pub fn show_slice<T>(v: &[T], show: impl Fn(&T) -> String) -> String {
    let parts: Vec<String> = v.iter().map(show).collect();
    format!("[{}]", parts.join(" "))
}

/// A pointer to a struct of the program, in any of the forms patina mode
/// gives one (RFC 0013, RFC 0017): the struct it points to, or None for
/// nil.
pub trait PtrShow<T> {
    fn shown(&self) -> Option<&T>;
}

impl<T> PtrShow<T> for &T {
    fn shown(&self) -> Option<&T> {
        Some(self)
    }
}

impl<T> PtrShow<T> for &mut T {
    fn shown(&self) -> Option<&T> {
        Some(self)
    }
}

impl<T> PtrShow<T> for Box<T> {
    fn shown(&self) -> Option<&T> {
        Some(self)
    }
}

impl<T> PtrShow<T> for Option<Box<T>> {
    fn shown(&self) -> Option<&T> {
        self.as_deref()
    }
}

impl<T> PtrShow<T> for Option<&T> {
    fn shown(&self) -> Option<&T> {
        self.as_deref()
    }
}

impl<T> PtrShow<T> for Option<&mut T> {
    fn shown(&self) -> Option<&T> {
        self.as_deref()
    }
}

impl<T> PtrShow<T> for Option<T> {
    fn shown(&self) -> Option<&T> {
        self.as_ref()
    }
}

/// %v of a pointer to a struct with no String or Error method, at the top
/// level of what fmt prints: & and the struct's %v, or <nil> for nil.
pub fn show_ptr<T, P: PtrShow<T>>(p: &P, show: impl FnOnce(&T) -> String) -> String {
    match p.shown() {
        Some(v) => format!("&{}", show(v)),
        None => String::from("<nil>"),
    }
}
