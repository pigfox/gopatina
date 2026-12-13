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

/// Writes the parts one after the other, as Go's fmt does when it prints
/// a []byte with %s: the bytes as they are, valid UTF-8 or not.
pub fn write_bytes(w: &mut dyn std::io::Write, parts: &[&[u8]]) {
    for part in parts {
        let _ = w.write_all(part);
    }
}

/// sort.Slice's order: Go's pdqsort_func (sort/zsortfunc.go) run over the
/// positions of a slice of n elements, so less is called with the same
/// indexes, in the same order, as Go's sort.Slice calls it. Go swaps the
/// elements as it goes; here idx[p] is the element at position p, and less
/// is asked about the original elements there, which is what Go's less
/// reads. The result is the original index of each position, in order.
pub fn sort_order(n: usize, less: impl FnMut(i64, i64) -> bool) -> Vec<usize> {
    let mut data = PdqData {
        less,
        idx: (0..n).collect(),
    };
    let length = n as isize;
    let limit = (usize::BITS - n.leading_zeros()) as isize;
    pdq_sort(&mut data, 0, length, limit);
    data.idx
}

/// Puts the elements of s in order, the original index of each position
/// (sort_order), by swaps along the permutation's cycles.
pub fn apply_order<T>(order: Vec<usize>, s: &mut [T]) {
    let mut done = vec![false; order.len()];
    for start in 0..order.len() {
        let mut p = start;
        while !done[p] {
            done[p] = true;
            let q = order[p];
            if q == start {
                break;
            }
            s.swap(p, q);
            p = q;
        }
    }
}

struct PdqData<F: FnMut(i64, i64) -> bool> {
    less: F,
    idx: Vec<usize>,
}

impl<F: FnMut(i64, i64) -> bool> PdqData<F> {
    fn less(&mut self, i: isize, j: isize) -> bool {
        (self.less)(self.idx[i as usize] as i64, self.idx[j as usize] as i64)
    }

    fn swap(&mut self, i: isize, j: isize) {
        self.idx.swap(i as usize, j as usize);
    }
}

#[derive(PartialEq)]
enum PdqHint {
    Unknown,
    Increasing,
    Decreasing,
}

fn pdq_insertion_sort<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    for i in a + 1..b {
        let mut j = i;
        while j > a && data.less(j, j - 1) {
            data.swap(j, j - 1);
            j -= 1;
        }
    }
}

fn pdq_sift_down<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    lo: isize,
    hi: isize,
    first: isize,
) {
    let mut root = lo;
    loop {
        let mut child = 2 * root + 1;
        if child >= hi {
            break;
        }
        if child + 1 < hi && data.less(first + child, first + child + 1) {
            child += 1;
        }
        if !data.less(first + root, first + child) {
            return;
        }
        data.swap(first + root, first + child);
        root = child;
    }
}

fn pdq_heap_sort<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    let first = a;
    let lo = 0;
    let hi = b - a;
    let mut i = (hi - 1) / 2;
    while i >= 0 {
        pdq_sift_down(data, i, hi, first);
        i -= 1;
    }
    let mut i = hi - 1;
    while i >= 0 {
        data.swap(first, first + i);
        pdq_sift_down(data, lo, i, first);
        i -= 1;
    }
}

fn pdq_sort<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    mut a: isize,
    mut b: isize,
    mut limit: isize,
) {
    const MAX_INSERTION: isize = 12;
    let mut was_balanced = true;
    let mut was_partitioned = true;
    loop {
        let length = b - a;
        if length <= MAX_INSERTION {
            pdq_insertion_sort(data, a, b);
            return;
        }
        if limit == 0 {
            pdq_heap_sort(data, a, b);
            return;
        }
        if !was_balanced {
            pdq_break_patterns(data, a, b);
            limit -= 1;
        }
        let (mut pivot, mut hint) = pdq_choose_pivot(data, a, b);
        if hint == PdqHint::Decreasing {
            pdq_reverse_range(data, a, b);
            pivot = (b - 1) - (pivot - a);
            hint = PdqHint::Increasing;
        }
        if was_balanced
            && was_partitioned
            && hint == PdqHint::Increasing
            && pdq_partial_insertion_sort(data, a, b)
        {
            return;
        }
        if a > 0 && !data.less(a - 1, pivot) {
            a = pdq_partition_equal(data, a, b, pivot);
            continue;
        }
        let (mid, already_partitioned) = pdq_partition(data, a, b, pivot);
        was_partitioned = already_partitioned;
        let (left_len, right_len) = (mid - a, b - mid);
        let balance_threshold = length / 8;
        if left_len < right_len {
            was_balanced = left_len >= balance_threshold;
            pdq_sort(data, a, mid, limit);
            a = mid + 1;
        } else {
            was_balanced = right_len >= balance_threshold;
            pdq_sort(data, mid + 1, b, limit);
            b = mid;
        }
    }
}

fn pdq_partition<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    pivot: isize,
) -> (isize, bool) {
    data.swap(a, pivot);
    let (mut i, mut j) = (a + 1, b - 1);
    while i <= j && data.less(i, a) {
        i += 1;
    }
    while i <= j && !data.less(j, a) {
        j -= 1;
    }
    if i > j {
        data.swap(j, a);
        return (j, true);
    }
    data.swap(i, j);
    i += 1;
    j -= 1;
    loop {
        while i <= j && data.less(i, a) {
            i += 1;
        }
        while i <= j && !data.less(j, a) {
            j -= 1;
        }
        if i > j {
            break;
        }
        data.swap(i, j);
        i += 1;
        j -= 1;
    }
    data.swap(j, a);
    (j, false)
}

fn pdq_partition_equal<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    pivot: isize,
) -> isize {
    data.swap(a, pivot);
    let (mut i, mut j) = (a + 1, b - 1);
    loop {
        while i <= j && !data.less(a, i) {
            i += 1;
        }
        while i <= j && data.less(a, j) {
            j -= 1;
        }
        if i > j {
            break;
        }
        data.swap(i, j);
        i += 1;
        j -= 1;
    }
    i
}

fn pdq_partial_insertion_sort<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
) -> bool {
    const MAX_STEPS: usize = 5;
    const SHORTEST_SHIFTING: isize = 50;
    let mut i = a + 1;
    for _ in 0..MAX_STEPS {
        while i < b && !data.less(i, i - 1) {
            i += 1;
        }
        if i == b {
            return true;
        }
        if b - a < SHORTEST_SHIFTING {
            return false;
        }
        data.swap(i, i - 1);
        if i - a >= 2 {
            let mut j = i - 1;
            while j >= 1 {
                if !data.less(j, j - 1) {
                    break;
                }
                data.swap(j, j - 1);
                j -= 1;
            }
        }
        if b - i >= 2 {
            let mut j = i + 1;
            while j < b {
                if !data.less(j, j - 1) {
                    break;
                }
                data.swap(j, j - 1);
                j += 1;
            }
        }
    }
    false
}

fn pdq_break_patterns<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    let length = b - a;
    if length >= 8 {
        let mut random = length as u64;
        let modulus = 1u64 << (u64::BITS - (length as u64).leading_zeros());
        let mut idx = a + (length / 4) * 2 - 1;
        while idx <= a + (length / 4) * 2 + 1 {
            random ^= random << 13;
            random ^= random >> 7;
            random ^= random << 17;
            let mut other = (random & (modulus - 1)) as isize;
            if other >= length {
                other -= length;
            }
            data.swap(idx, a + other);
            idx += 1;
        }
    }
}

fn pdq_choose_pivot<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
) -> (isize, PdqHint) {
    const SHORTEST_NINTHER: isize = 50;
    const MAX_SWAPS: usize = 4 * 3;
    let l = b - a;
    let mut swaps = 0;
    let mut i = a + l / 4;
    let mut j = a + l / 4 * 2;
    let mut k = a + l / 4 * 3;
    if l >= 8 {
        if l >= SHORTEST_NINTHER {
            i = pdq_median(data, i - 1, i, i + 1, &mut swaps);
            j = pdq_median(data, j - 1, j, j + 1, &mut swaps);
            k = pdq_median(data, k - 1, k, k + 1, &mut swaps);
        }
        j = pdq_median(data, i, j, k, &mut swaps);
    }
    match swaps {
        0 => (j, PdqHint::Increasing),
        MAX_SWAPS => (j, PdqHint::Decreasing),
        _ => (j, PdqHint::Unknown),
    }
}

fn pdq_order2<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    swaps: &mut usize,
) -> (isize, isize) {
    if data.less(b, a) {
        *swaps += 1;
        return (b, a);
    }
    (a, b)
}

fn pdq_median<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    c: isize,
    swaps: &mut usize,
) -> isize {
    let (a, b) = pdq_order2(data, a, b, swaps);
    let (b, _) = pdq_order2(data, b, c, swaps);
    let (_, b) = pdq_order2(data, a, b, swaps);
    b
}

fn pdq_reverse_range<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    let (mut i, mut j) = (a, b - 1);
    while i < j {
        data.swap(i, j);
        i += 1;
        j -= 1;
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
