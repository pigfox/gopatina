//! Runtime support for this crate, written by GoPatina: the few pieces
//! of Go behaviour that have no direct Rust spelling.

use std::fmt;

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

/// Go's largest allocation, in bytes (runtime.maxAlloc).
#[cfg(target_pointer_width = "64")]
const MAX_ALLOC: u64 = 1 << 48;
#[cfg(not(target_pointer_width = "64"))]
const MAX_ALLOC: u64 = u32::MAX as u64;

/// Go's makeslice check for make([]T, len, cap) with elements of size
/// bytes: the same tests in the same order, and the same panics.
fn make_check(len: i64, cap: i64, size: u64) {
    let too_big = |n: i64| {
        let (mem, overflow) = (n as u64).overflowing_mul(size);
        overflow || mem > MAX_ALLOC
    };
    if too_big(cap) || len < 0 || len > cap {
        if too_big(len) || len < 0 {
            panic!("runtime error: makeslice: len out of range");
        }
        panic!("runtime error: makeslice: cap out of range");
    }
}

/// A float64 printed the way Go's fmt prints it: %v uses the shortest
/// digits that read back as the same number, with an exponent below 1e-4
/// and from 1e+06 up; a precision (%.2f) prints fixed digits.
pub struct Float(pub f64);

impl fmt::Display for Float {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let x = self.0;
        if x.is_nan() {
            return pad(f, "NaN");
        }
        if x.is_infinite() {
            return pad(f, if x > 0.0 { "+Inf" } else { "-Inf" });
        }
        if f.precision().is_some() {
            return fmt::Display::fmt(&x, f);
        }
        pad(f, &shortest(x))
    }
}

/// Pads s to the formatter's width with spaces, as Go does for a float
/// shown as text: on the left unless the - flag is given, ignoring the
/// precision and the 0 flag.
fn pad(f: &mut fmt::Formatter<'_>, s: &str) -> fmt::Result {
    let fill = " ".repeat(f.width().unwrap_or(0).saturating_sub(s.chars().count()));
    match f.align() {
        Some(fmt::Alignment::Left) => write!(f, "{s}{fill}"),
        _ => write!(f, "{fill}{s}"),
    }
}

/// Go's strconv.FormatFloat(x, 'g', -1, 64). Rust's {:e} gives the
/// shortest digit count, but where two strings of that length are equally
/// close to x it takes the upper one; Go takes the closest, ties to even,
/// which is x rounded to that many digits, whenever that reads back as x.
fn shortest(x: f64) -> String {
    let e = format!("{x:e}");
    let digits = e.split('e').next().unwrap_or("");
    let n = digits.bytes().filter(u8::is_ascii_digit).count();
    let rounded = format!("{x:.*e}", n.saturating_sub(1));
    let e = if rounded.parse::<f64>() == Ok(x) {
        rounded
    } else {
        e
    };
    layout(&e)
}

/// Lays out Rust's {:e} digits the way Go's %v does: an exponent below
/// 1e-4 and from 1e+06 up, plain digits between.
fn layout(e: &str) -> String {
    let (mantissa, exp) = e.split_once('e').unwrap_or((e, "0"));
    let exp: i32 = exp.parse().unwrap_or(0);
    let (sign, mantissa) = match mantissa.strip_prefix('-') {
        Some(m) => ("-", m),
        None => ("", mantissa),
    };
    let digits = mantissa.replace('.', "");
    let body = if !(-4..6).contains(&exp) {
        let (first, rest) = digits.split_at(1);
        let point = if rest.is_empty() { "" } else { "." };
        let exp_sign = if exp < 0 { '-' } else { '+' };
        format!("{first}{point}{rest}e{exp_sign}{:02}", exp.unsigned_abs())
    } else if exp < 0 {
        format!("0.{}{digits}", "0".repeat((-exp - 1) as usize))
    } else {
        let point = exp as usize + 1;
        if digits.len() <= point {
            format!("{digits}{}", "0".repeat(point - digits.len()))
        } else {
            format!("{}.{}", &digits[..point], &digits[point..])
        }
    };
    format!("{sign}{body}")
}

/// A slice printed the way Go's fmt prints one: [a b c].
pub struct Slice<'a, T>(pub &'a [T]);

impl<T: Show> fmt::Display for Slice<'_, T> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        slice_fmt(
            f,
            self.0.iter().map(|x| {
                let mut e = String::new();
                x.show(&mut e);
                e
            }),
        )
    }
}

/// Writes [a b c]. Go applies a width to each element, not to the whole
/// slice.
fn slice_fmt(f: &mut fmt::Formatter<'_>, elems: impl Iterator<Item = String>) -> fmt::Result {
    let mut s = String::from("[");
    for (i, e) in elems.enumerate() {
        if i > 0 {
            s.push(' ');
        }
        let fill = " ".repeat(f.width().unwrap_or(0).saturating_sub(e.chars().count()));
        match f.align() {
            Some(fmt::Alignment::Left) => {
                s.push_str(&e);
                s.push_str(&fill);
            }
            _ => {
                s.push_str(&fill);
                s.push_str(&e);
            }
        }
    }
    s.push(']');
    f.write_str(&s)
}

/// A value printed with Go's %v.
pub trait Show {
    fn show(&self, out: &mut String);
}

macro_rules! show_display {
    ($($t:ty),*) => {
        $(impl Show for $t {
            fn show(&self, out: &mut String) {
                out.push_str(&self.to_string());
            }
        })*
    };
}

show_display!(i64, i32, u8, bool, String);

impl Show for f64 {
    fn show(&self, out: &mut String) {
        out.push_str(&Float(*self).to_string());
    }
}

/// An array printed with Go's %v: [e1 e2 ...], each element by its %v.
impl<T: Show, const N: usize> Show for [T; N] {
    fn show(&self, out: &mut String) {
        out.push('[');
        for (i, x) in self.iter().enumerate() {
            if i > 0 {
                out.push(' ');
            }
            x.show(out);
        }
        out.push(']');
    }
}

/// Writes the parts one after the other, as Go's fmt does when it prints
/// a []byte with %s: the bytes as they are, valid UTF-8 or not.
pub fn write_bytes(w: &mut dyn std::io::Write, parts: &[&[u8]]) {
    for part in parts {
        let _ = w.write_all(part);
    }
}

// Go's allocator size classes, from internal/runtime/gc/sizeclasses.go of
// go1.28rc1 (generated by TestSizeClasses; do not edit): append grows a
// slice to a capacity whose bytes fill one of them (RFC 0021).
const SMALL_SIZE_DIV: usize = 8;
const SMALL_SIZE_MAX: usize = 1024;
const LARGE_SIZE_DIV: usize = 128;
const MAX_SMALL_SIZE: usize = 32768;
const PAGE_SHIFT: usize = 13;
const SIZE_CLASS_TO_SIZE: [u16; 68] = [
    0, 8, 16, 24, 32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208, 224, 240, 256, 288, 320,
    352, 384, 416, 448, 480, 512, 576, 640, 704, 768, 896, 1024, 1152, 1280, 1408, 1536, 1792,
    2048, 2304, 2688, 3072, 3200, 3456, 4096, 4864, 5376, 6144, 6528, 6784, 6912, 8192, 9472, 9728,
    10240, 10880, 12288, 13568, 14336, 16384, 18432, 19072, 20480, 21760, 24576, 27264, 28672,
    32768,
];
const SIZE_TO_SIZE_CLASS8: [u8; 129] = [
    0, 1, 2, 3, 4, 5, 5, 6, 6, 7, 7, 8, 8, 9, 9, 10, 10, 11, 11, 12, 12, 13, 13, 14, 14, 15, 15,
    16, 16, 17, 17, 18, 18, 19, 19, 19, 19, 20, 20, 20, 20, 21, 21, 21, 21, 22, 22, 22, 22, 23, 23,
    23, 23, 24, 24, 24, 24, 25, 25, 25, 25, 26, 26, 26, 26, 27, 27, 27, 27, 27, 27, 27, 27, 28, 28,
    28, 28, 28, 28, 28, 28, 29, 29, 29, 29, 29, 29, 29, 29, 30, 30, 30, 30, 30, 30, 30, 30, 31, 31,
    31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 31, 32, 32, 32, 32, 32, 32, 32, 32, 32, 32,
    32, 32, 32, 32, 32, 32,
];
const SIZE_TO_SIZE_CLASS128: [u8; 249] = [
    32, 33, 34, 35, 36, 37, 37, 38, 38, 39, 39, 40, 40, 40, 41, 41, 41, 42, 43, 43, 44, 44, 44, 44,
    44, 45, 45, 45, 45, 45, 45, 46, 46, 46, 46, 47, 47, 47, 47, 47, 47, 48, 48, 48, 49, 49, 50, 51,
    51, 51, 51, 51, 51, 51, 51, 51, 51, 52, 52, 52, 52, 52, 52, 52, 52, 52, 52, 53, 53, 54, 54, 54,
    54, 55, 55, 55, 55, 55, 56, 56, 56, 56, 56, 56, 56, 56, 56, 56, 56, 57, 57, 57, 57, 57, 57, 57,
    57, 57, 57, 58, 58, 58, 58, 58, 58, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59, 59,
    59, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 60, 61, 61, 61, 61, 61, 62, 62,
    62, 62, 62, 62, 62, 62, 62, 62, 62, 63, 63, 63, 63, 63, 63, 63, 63, 63, 63, 64, 64, 64, 64, 64,
    64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 64, 65, 65, 65, 65, 65, 65, 65,
    65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 65, 66, 66, 66, 66, 66, 66, 66, 66, 66, 66,
    66, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67, 67,
    67, 67, 67, 67, 67, 67, 67, 67, 67,
];

const MALLOC_HEADER_SIZE: usize = 8;
// PtrSize * PtrBits on the 64-bit targets patina mode builds for.
const MIN_SIZE_FOR_MALLOC_HEADER: usize = 8 * 64;

/// Go's roundupsize: the bytes an allocation of size takes, its size class
/// for a small object (a pointerful one above 512 bytes counting its malloc
/// header), whole pages for a large one.
fn roundupsize(size: usize, noscan: bool) -> usize {
    let mut req = size;
    if req <= MAX_SMALL_SIZE - MALLOC_HEADER_SIZE {
        if !noscan && req > MIN_SIZE_FOR_MALLOC_HEADER {
            req += MALLOC_HEADER_SIZE;
        }
        let class = if req <= SMALL_SIZE_MAX - 8 {
            SIZE_TO_SIZE_CLASS8[req.div_ceil(SMALL_SIZE_DIV)]
        } else {
            SIZE_TO_SIZE_CLASS128[(req - SMALL_SIZE_MAX).div_ceil(LARGE_SIZE_DIV)]
        };
        return SIZE_CLASS_TO_SIZE[class as usize] as usize - (req - size);
    }
    let page = 1 << PAGE_SHIFT;
    match req.checked_add(page - 1) {
        Some(r) => r & !(page - 1),
        None => size,
    }
}

/// Go's nextslicecap: the capacity append asks for before rounding, double
/// below 256 elements, then a quarter more plus 192 at a time.
fn nextslicecap(new_len: usize, old_cap: usize) -> usize {
    let mut newcap = old_cap;
    let doublecap = newcap + newcap;
    if new_len > doublecap {
        return new_len;
    }
    const THRESHOLD: usize = 256;
    if old_cap < THRESHOLD {
        return doublecap;
    }
    loop {
        newcap += (newcap + 3 * THRESHOLD) >> 2;
        if newcap >= new_len {
            return newcap;
        }
    }
}

/// The capacity Go's append gives a slice of capacity old_cap grown to
/// new_len elements of size bytes (noscan: holding no pointers), as Go's
/// growslice computes it for a heap slice (RFC 0021, decision 2).
pub fn grow_cap(old_cap: usize, new_len: usize, size: usize, noscan: bool) -> usize {
    if size == 0 {
        return new_len;
    }
    let newcap = nextslicecap(new_len, old_cap);
    roundupsize(newcap * size, noscan) / size
}

/// What Go's append growth depends on of an element type: its size in
/// bytes in Go, and whether it holds no pointers (RFC 0021).
pub trait GoElem: Clone + Default {
    const SIZE: usize;
    const NOSCAN: bool = true;
}

impl GoElem for i8 {
    const SIZE: usize = 1;
}
impl GoElem for i16 {
    const SIZE: usize = 2;
}
impl GoElem for i32 {
    const SIZE: usize = 4;
}
impl GoElem for i64 {
    const SIZE: usize = 8;
}
impl GoElem for u8 {
    const SIZE: usize = 1;
}
impl GoElem for u16 {
    const SIZE: usize = 2;
}
impl GoElem for u32 {
    const SIZE: usize = 4;
}
impl GoElem for u64 {
    const SIZE: usize = 8;
}
impl GoElem for f32 {
    const SIZE: usize = 4;
}
impl GoElem for f64 {
    const SIZE: usize = 8;
}
impl GoElem for bool {
    const SIZE: usize = 1;
}
impl GoElem for String {
    const SIZE: usize = 16;
    const NOSCAN: bool = false;
}

/// A Go slice whose capacity or nil-ness the program observes (RFC 0021):
/// buf is the whole backing array, zero past the elements appended, as Go's
/// is, and start..start+len the window of Go's slice header.
#[derive(Clone)]
pub struct GoSlice<T> {
    buf: Vec<T>,
    start: usize,
    len: usize,
    nil: bool,
}

impl<T: GoElem> GoSlice<T> {
    /// A nil slice: var s []T.
    pub fn nil() -> Self {
        GoSlice {
            buf: Vec::new(),
            start: 0,
            len: 0,
            nil: true,
        }
    }

    /// A slice of exactly the elements of v, its capacity its length: a
    /// literal, or make([]T, n).
    pub fn from(v: Vec<T>) -> Self {
        let len = v.len();
        GoSlice {
            buf: v,
            start: 0,
            len,
            nil: false,
        }
    }

    /// make([]T, len, cap), after Go's checks.
    pub fn make(len: i64, cap: i64) -> Self {
        make_check(len, cap, T::SIZE as u64);
        GoSlice {
            buf: vec![T::default(); cap as usize],
            start: 0,
            len: len as usize,
            nil: false,
        }
    }

    /// cap(s).
    pub fn cap(&self) -> usize {
        self.buf.len() - self.start
    }

    /// s == nil.
    pub fn is_nil(&self) -> bool {
        self.nil
    }

    /// s = s[low:high], or s[low:] when high is None, with Go's checks and
    /// panics: high may reach past the length up to the capacity.
    pub fn reslice(&mut self, low: i64, high: Option<i64>) {
        let cap = self.cap();
        let high = match high {
            Some(h) if h < 0 => panic!("runtime error: slice bounds out of range [:{h}]"),
            Some(h) if h as u64 > cap as u64 => {
                panic!("runtime error: slice bounds out of range [:{h}] with capacity {cap}")
            }
            Some(h) => h as usize,
            None => self.len,
        };
        if low < 0 {
            panic!("runtime error: slice bounds out of range [{low}:]");
        }
        if low as u64 > high as u64 {
            panic!("runtime error: slice bounds out of range [{low}:{high}]");
        }
        self.start += low as usize;
        self.len = high - low as usize;
    }

    /// s = append(s, xs...): into the capacity when they fit, else into a
    /// new array of the capacity Go's growslice gives a heap slice.
    pub fn append<I>(&mut self, xs: I)
    where
        I: IntoIterator<Item = T>,
        I::IntoIter: ExactSizeIterator,
    {
        let xs = xs.into_iter();
        let n = xs.len();
        if n == 0 {
            return; // append(s) is s, nil or not
        }
        let new_len = self.len + n;
        if new_len > self.cap() {
            let cap = grow_cap(self.cap(), new_len, T::SIZE, T::NOSCAN);
            let mut buf = Vec::with_capacity(cap);
            buf.extend_from_slice(&self.buf[self.start..self.start + self.len]);
            buf.resize(cap, T::default());
            self.buf = buf;
            self.start = 0;
        }
        for (i, x) in xs.enumerate() {
            self.buf[self.start + self.len + i] = x;
        }
        self.len = new_len;
        self.nil = false;
    }
}

impl<T> std::ops::Deref for GoSlice<T> {
    type Target = [T];
    fn deref(&self) -> &[T] {
        &self.buf[self.start..self.start + self.len]
    }
}

impl<T> std::ops::DerefMut for GoSlice<T> {
    fn deref_mut(&mut self) -> &mut [T] {
        &mut self.buf[self.start..self.start + self.len]
    }
}

impl<T: GoElem> GoSlice<T> {
    /// t := s[low:high]: a view of s's array (RFC 0021, step 2).
    pub fn view(&self, low: i64, high: Option<i64>) -> View<'_, T> {
        self.as_view().view(low, high)
    }

    /// s itself as a view, for a parameter that takes views.
    pub fn as_view(&self) -> View<'_, T> {
        View {
            buf: &self.buf,
            start: self.start,
            len: self.len,
            nil: self.nil,
        }
    }
}

/// The window s[low:high] of a slice of capacity cap and length len, as
/// an offset and a length, after Go's checks: high may reach past the
/// length up to the capacity.
fn window(cap: usize, len: usize, low: i64, high: Option<i64>) -> (usize, usize) {
    let high = match high {
        Some(h) if h < 0 => panic!("runtime error: slice bounds out of range [:{h}]"),
        Some(h) if h as u64 > cap as u64 => {
            panic!("runtime error: slice bounds out of range [:{h}] with capacity {cap}")
        }
        Some(h) => h as usize,
        None => len,
    };
    if low < 0 {
        panic!("runtime error: slice bounds out of range [{low}:]");
    }
    if low as u64 > high as u64 {
        panic!("runtime error: slice bounds out of range [{low}:{high}]");
    }
    (low as usize, high - low as usize)
}

/// A slice kept in a second variable, t := s[i:j], while s is still used
/// (RFC 0021, step 2): a shared borrow of s's whole array with a window of
/// its own, so t's capacity reaches to the end of s's array, as in Go.
/// Nothing writes the array while a view of it is used.
pub struct View<'a, T> {
    buf: &'a [T],
    start: usize,
    len: usize,
    nil: bool,
}

impl<T> Clone for View<'_, T> {
    fn clone(&self) -> Self {
        *self
    }
}

impl<T> Copy for View<'_, T> {}

impl<'a, T> View<'a, T> {
    /// cap(t).
    pub fn cap(&self) -> usize {
        self.buf.len() - self.start
    }

    /// t == nil: a view of a nil slice is nil.
    pub fn is_nil(&self) -> bool {
        self.nil
    }

    /// u := t[low:high]: a view of the same array.
    pub fn view(&self, low: i64, high: Option<i64>) -> View<'a, T> {
        let (off, len) = window(self.cap(), self.len, low, high);
        View {
            buf: self.buf,
            start: self.start + off,
            len,
            nil: self.nil,
        }
    }
}

impl<T> std::ops::Deref for View<'_, T> {
    type Target = [T];
    fn deref(&self) -> &[T] {
        &self.buf[self.start..self.start + self.len]
    }
}

/// The window s[low:high:max] of a slice of capacity cap, as an offset, a
/// length and a capacity, after Go's checks, in Go's order (RFC 0021,
/// step 3).
fn window3(cap: usize, low: i64, high: i64, max: i64) -> (usize, usize, usize) {
    if max < 0 {
        panic!("runtime error: slice bounds out of range [::{max}]");
    }
    if max as u64 > cap as u64 {
        panic!("runtime error: slice bounds out of range [::{max}] with capacity {cap}");
    }
    if high < 0 {
        panic!("runtime error: slice bounds out of range [:{high}:]");
    }
    if high > max {
        panic!("runtime error: slice bounds out of range [:{high}:{max}]");
    }
    if low < 0 {
        panic!("runtime error: slice bounds out of range [{low}::]");
    }
    if low > high {
        panic!("runtime error: slice bounds out of range [{low}:{high}:]");
    }
    (low as usize, (high - low) as usize, (max - low) as usize)
}

impl<T: GoElem> GoSlice<T> {
    /// s = s[low:high:max]: the window moves and the capacity ends at max.
    /// Nothing else holds the array past max (a view of it would be live,
    /// which the checker refuses), so dropping it changes nothing Go can
    /// see, and the next append that needs room reallocates, as in Go.
    pub fn reslice3(&mut self, low: i64, high: i64, max: i64) {
        let (off, len, cap) = window3(self.cap(), low, high, max);
        self.buf.truncate(self.start + off + cap);
        self.start += off;
        self.len = len;
    }

    /// t := s[low:high], written through while s is not used: a mutable
    /// view of s's array.
    pub fn view_mut(&mut self, low: i64, high: Option<i64>) -> ViewMut<'_, T> {
        let (off, len) = window(self.cap(), self.len, low, high);
        let start = self.start + off;
        ViewMut {
            buf: &mut self.buf[..],
            start,
            len,
            nil: self.nil,
        }
    }

    /// t := s[low:high:max], written through while s is not used.
    pub fn view3_mut(&mut self, low: i64, high: i64, max: i64) -> ViewMut<'_, T> {
        let (off, len, cap) = window3(self.cap(), low, high, max);
        let start = self.start + off;
        ViewMut {
            buf: &mut self.buf[..start + cap],
            start,
            len,
            nil: self.nil,
        }
    }

    /// t := s[low:high:max]: a view whose capacity ends at max.
    pub fn view3(&self, low: i64, high: i64, max: i64) -> View<'_, T> {
        self.as_view().view3(low, high, max)
    }
}

impl<'a, T> View<'a, T> {
    /// u := t[low:high:max].
    pub fn view3(&self, low: i64, high: i64, max: i64) -> View<'a, T> {
        let (off, len, cap) = window3(self.cap(), low, high, max);
        let start = self.start + off;
        View {
            buf: &self.buf[..start + cap],
            start,
            len,
            nil: self.nil,
        }
    }
}

/// A view written through (RFC 0021, step 3): a mutable borrow of a
/// slice's array with a window of its own, while nothing else uses the
/// array. Its writes are the array's, as in Go.
pub struct ViewMut<'a, T> {
    buf: &'a mut [T],
    start: usize,
    len: usize,
    nil: bool,
}

impl<T> ViewMut<'_, T> {
    /// cap(t).
    pub fn cap(&self) -> usize {
        self.buf.len() - self.start
    }

    /// t == nil.
    pub fn is_nil(&self) -> bool {
        self.nil
    }

    /// t lent as a view to a parameter that takes views, which only reads.
    pub fn as_view(&self) -> View<'_, T> {
        View {
            buf: &self.buf[..],
            start: self.start,
            len: self.len,
            nil: self.nil,
        }
    }
}

impl<T> std::ops::Deref for ViewMut<'_, T> {
    type Target = [T];
    fn deref(&self) -> &[T] {
        &self.buf[self.start..self.start + self.len]
    }
}

impl<T> std::ops::DerefMut for ViewMut<'_, T> {
    fn deref_mut(&mut self) -> &mut [T] {
        &mut self.buf[self.start..self.start + self.len]
    }
}

/// t := a[low:high], a view of an array (RFC 0021, step 3b): the array's
/// elements are the backing array, so t's capacity reaches its end.
pub fn array_view<T>(a: &[T], low: i64, high: Option<i64>) -> View<'_, T> {
    let all = View {
        buf: a,
        start: 0,
        len: a.len(),
        nil: false,
    };
    all.view(low, high)
}

/// t := a[low:high:max], a view of an array ending its capacity at max.
pub fn array_view3<T>(a: &[T], low: i64, high: i64, max: i64) -> View<'_, T> {
    let all = View {
        buf: a,
        start: 0,
        len: a.len(),
        nil: false,
    };
    all.view3(low, high, max)
}

/// t := a[low:high], a view of an array written through.
pub fn array_view_mut<T>(a: &mut [T], low: i64, high: Option<i64>) -> ViewMut<'_, T> {
    let (off, len) = window(a.len(), a.len(), low, high);
    ViewMut {
        buf: a,
        start: off,
        len,
        nil: false,
    }
}

/// t := a[low:high:max], a view of an array written through.
pub fn array_view3_mut<T>(a: &mut [T], low: i64, high: i64, max: i64) -> ViewMut<'_, T> {
    let (off, len, cap) = window3(a.len(), low, high, max);
    ViewMut {
        buf: &mut a[..off + cap],
        start: off,
        len,
        nil: false,
    }
}

/// s[low:high] of an ASCII string, or s[low:] when high is None, with Go's
/// checks.
pub fn substr(s: &str, low: i64, high: Option<i64>) -> &str {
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
    // s is ASCII (RFC 0024): every byte is a character boundary.
    &s[low as usize..high]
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
