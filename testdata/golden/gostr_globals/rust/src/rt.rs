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

/// Bytes in hexadecimal the way Go's %x prints a string or []byte: two
/// digits a byte, after 0x (0X) for the # flag unless there are none.
pub fn hex_bytes(b: &[u8], upper: bool, sharp: bool) -> String {
    let mut s = String::new();
    if sharp && !b.is_empty() {
        s.push_str(if upper { "0X" } else { "0x" });
    }
    for x in b {
        if upper {
            s.push_str(&format!("{x:02X}"));
        } else {
            s.push_str(&format!("{x:02x}"));
        }
    }
    s
}

/// Go's map (RFC 0019): a HashMap with a fixed hasher, so every run of
/// the program is the same.
pub type Map<K, V> = std::collections::HashMap<
    K,
    V,
    std::hash::BuildHasherDefault<std::collections::hash_map::DefaultHasher>,
>;

/// m[k] of a map: its value, or the zero value for a missing key.
pub fn map_get<K, V, Q>(m: &Map<K, V>, k: &Q) -> V
where
    K: std::borrow::Borrow<Q> + Eq + std::hash::Hash,
    Q: Eq + std::hash::Hash + ?Sized,
    V: Clone + Default,
{
    m.get(k).cloned().unwrap_or_default()
}

/// v, ok := m[k]: the value and true, or the zero value and false for a
/// missing key.
pub fn map_get_ok<K, V, Q>(m: &Map<K, V>, k: &Q) -> (V, bool)
where
    K: std::borrow::Borrow<Q> + Eq + std::hash::Hash,
    Q: Eq + std::hash::Hash + ?Sized,
    V: Clone + Default,
{
    match m.get(k) {
        Some(v) => (v.clone(), true),
        None => (V::default(), false),
    }
}

/// The goroutines that run, main's included; how many wait on a channel,
/// a select or a WaitGroup with nothing to wake them; and the timers still
/// to fire (RFC 0002, decision 6). All of them asleep, and no timer to
/// come, is Go's deadlock.
pub struct Sched {
    running: usize,
    asleep: usize,
    timers: usize,
    // Counts the changes, so a waiter woken by none of them (a spurious
    // wakeup) is still asleep.
    changes: u64,
}

/// One lock for every channel, select, WaitGroup and timer: a select sees
/// and takes a ready case at once, and a goroutine is asleep only while it
/// waits and nothing has changed since, so the deadlock check never fires
/// on one about to wake, nor on one that sleeps, computes or waits for a
/// timer or for input.
static SCHED: std::sync::Mutex<Sched> = std::sync::Mutex::new(Sched {
    running: 1,
    asleep: 0,
    timers: 0,
    changes: 0,
});

/// Woken on every change.
static WAKE: std::sync::Condvar = std::sync::Condvar::new();

fn sched() -> std::sync::MutexGuard<'static, Sched> {
    SCHED.lock().unwrap_or_else(|e| e.into_inner())
}

/// Something changed: every waiter wakes to look, and none is asleep.
fn changed(g: &mut Sched) {
    g.asleep = 0;
    g.changes += 1;
    WAKE.notify_all();
}

/// Waits for a change, asleep until one comes. When every goroutine is then
/// asleep and no timer is to fire, the program is deadlocked, as Go says.
fn sleep_on(
    mut g: std::sync::MutexGuard<'static, Sched>,
    what: &str,
) -> std::sync::MutexGuard<'static, Sched> {
    g.asleep += 1;
    if g.asleep == g.running && g.timers == 0 {
        deadlock(what);
    }
    let before = g.changes;
    let mut g = WAKE.wait(g).unwrap_or_else(|e| e.into_inner());
    if g.changes == before {
        g.asleep -= 1; // woken by nothing: it looks again, and sleeps again
    }
    g
}

/// Go's message when every goroutine is asleep, and its exit status.
fn deadlock(what: &str) -> ! {
    let _ = std::io::Write::flush(&mut std::io::stdout());
    eprintln!("fatal error: all goroutines are asleep - deadlock!\n\ngoroutine 1 [{what}]:");
    std::process::exit(2);
}

/// Go's channel (RFC 0002, decision 2): unbuffered (a hand-off) or
/// buffered, closed explicitly, with many senders and receivers. A clone of
/// the handle is the same channel, as a copy of a Go channel is.
pub struct Chan<T>(std::sync::Arc<std::sync::Mutex<ChanState<T>>>);

pub struct ChanState<T> {
    buf: std::collections::VecDeque<T>,
    cap: usize,
    closed: bool,
    // An unbuffered send waits in buf until a receiver takes it: sent and
    // taken count the hand-offs, so a sender knows when its own is taken.
    sent: u64,
    taken: u64,
    // The receivers waiting, for which an unbuffered send is ready; and
    // the selects waiting to send, which a receiver's arrival wakes.
    receivers: usize,
    select_senders: usize,
}

impl<T> Clone for Chan<T> {
    fn clone(&self) -> Self {
        Chan(std::sync::Arc::clone(&self.0))
    }
}

impl<T> Chan<T> {
    /// make(chan T, cap).
    pub fn new(cap: usize) -> Self {
        Chan(std::sync::Arc::new(std::sync::Mutex::new(ChanState {
            buf: std::collections::VecDeque::new(),
            cap,
            closed: false,
            sent: 0,
            taken: 0,
            receivers: 0,
            select_senders: 0,
        })))
    }

    /// Its state; taken only while SCHED is held.
    fn state(&self) -> std::sync::MutexGuard<'_, ChanState<T>> {
        self.0.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// ch <- v.
    pub fn send(&self, v: T) {
        let mut v = Some(v);
        let mut g = sched();
        loop {
            let mut s = self.state();
            if s.closed {
                drop(s);
                drop(g);
                panic!("gopatina-user-panic:send on closed channel");
            }
            if s.cap > 0 && s.buf.len() < s.cap {
                s.buf.extend(v.take());
                drop(s);
                changed(&mut g);
                return;
            }
            if s.cap == 0 && s.buf.is_empty() {
                // One value in flight, handed to one receiver; the send
                // returns once it is taken.
                s.buf.extend(v.take());
                s.sent += 1;
                let mine = s.sent;
                drop(s);
                changed(&mut g);
                while self.state().taken < mine {
                    g = sleep_on(g, "chan send");
                }
                return;
            }
            drop(s);
            g = sleep_on(g, "chan send");
        }
    }

    /// Takes a value or sees the channel closed, while SCHED is held.
    fn take(&self, g: &mut Sched) -> Option<(T, bool)>
    where
        T: Default,
    {
        let mut s = self.state();
        if let Some(v) = s.buf.pop_front() {
            if s.cap == 0 {
                s.taken += 1;
            }
            drop(s);
            changed(g);
            return Some((v, true));
        }
        if s.closed {
            return Some((T::default(), false));
        }
        None
    }

    /// A receiver starts or stops waiting. Its arrival makes an unbuffered
    /// send ready, so a select waiting to send wakes to take it.
    fn receiver_waits(&self, g: &mut Sched, on: bool) {
        let mut s = self.state();
        if !on {
            s.receivers -= 1;
            return;
        }
        s.receivers += 1;
        if s.cap == 0 && s.select_senders > 0 {
            drop(s);
            changed(g);
        }
    }

    /// v, ok := <-ch: the value and true, or the zero value and false once
    /// the channel is closed and empty.
    pub fn recv_ok(&self) -> (T, bool)
    where
        T: Default,
    {
        let mut g = sched();
        loop {
            if let Some(r) = self.take(&mut g) {
                return r;
            }
            self.receiver_waits(&mut g, true);
            g = sleep_on(g, "chan receive");
            self.receiver_waits(&mut g, false);
        }
    }

    /// <-ch.
    pub fn recv(&self) -> T
    where
        T: Default,
    {
        self.recv_ok().0
    }

    /// close(ch).
    pub fn close(&self) {
        let mut g = sched();
        let mut s = self.state();
        if s.closed {
            drop(s);
            drop(g);
            panic!("gopatina-user-panic:close of closed channel");
        }
        s.closed = true;
        drop(s);
        changed(&mut g);
    }

    /// len(ch): the values buffered.
    pub fn len(&self) -> i64 {
        let _g = sched();
        let s = self.state();
        if s.cap == 0 { 0 } else { s.buf.len() as i64 }
    }

    /// len(ch) == 0.
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// cap(ch).
    pub fn cap(&self) -> i64 {
        let _g = sched();
        self.state().cap as i64
    }

    /// for v := range ch: until it is closed and empty.
    pub fn iter(&self) -> impl Iterator<Item = T> + '_
    where
        T: Default,
    {
        std::iter::from_fn(move || match self.recv_ok() {
            (v, true) => Some(v),
            _ => None,
        })
    }
}

/// go f(): a thread that runs f (RFC 0002, decision 1). A panic in it ends
/// the program with Go's message and status 2 (decision 7); its end may
/// leave only goroutines asleep, which is Go's deadlock.
pub fn go(f: impl FnOnce() + Send + 'static) {
    sched().running += 1;
    std::thread::spawn(move || {
        if std::panic::catch_unwind(std::panic::AssertUnwindSafe(f)).is_err() {
            let _ = std::io::Write::flush(&mut std::io::stdout());
            eprintln!("panic: {}", go_panic_message(&panic_raw()));
            std::process::exit(2);
        }
        let mut g = sched();
        g.running -= 1;
        if g.asleep == g.running && g.timers == 0 {
            deadlock("chan receive");
        }
    });
}

/// A package-level variable goroutines share (RFC 0002, step 3c): one
/// value for every thread, as Go's goroutines share the variable, behind a
/// lock each read and write takes and releases within the call, so no
/// lock is held while other code runs. A race-free Go program orders its
/// accesses with channels or a WaitGroup; each one is then the same here.
pub struct Shared<T>(std::sync::Mutex<T>);

impl<T> Shared<T> {
    /// The variable, holding v.
    pub const fn new(v: T) -> Self {
        Shared(std::sync::Mutex::new(v))
    }

    fn value(&self) -> std::sync::MutexGuard<'_, T> {
        self.0.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// x = v.
    pub fn set(&self, v: T) {
        *self.value() = v;
    }
}

impl<T: Copy> Shared<T> {
    /// A read of x.
    pub fn get(&self) -> T {
        *self.value()
    }
}

impl<T: Clone> Shared<T> {
    /// f of a copy of x, read under the lock and used after it.
    pub fn with_borrow<R>(&self, f: impl FnOnce(&T) -> R) -> R {
        let v = self.value().clone();
        f(&v)
    }
}

/// The message of the latest panic, as quiet_hook records it.
static PANIC_RAW: std::sync::Mutex<String> = std::sync::Mutex::new(String::new());

/// Installs, once, a panic hook that records the panic's message and prints
/// nothing: Go prints a panic that is not recovered, when it ends the
/// program (rt::run_main), and never one that is (RFC 0020).
pub fn quiet_hook() {
    static ONCE: std::sync::Once = std::sync::Once::new();
    ONCE.call_once(|| {
        std::panic::set_hook(Box::new(|info| {
            let payload = info.payload();
            let raw = if let Some(s) = payload.downcast_ref::<&str>() {
                s.to_string()
            } else if let Some(s) = payload.downcast_ref::<String>() {
                s.clone()
            } else {
                String::from("unknown panic")
            };
            if let Ok(mut m) = PANIC_RAW.lock() {
                *m = raw;
            }
        }));
    });
}

/// The message of the latest panic, as the panic macro gave it.
fn panic_raw() -> String {
    PANIC_RAW.lock().map(|m| m.clone()).unwrap_or_default()
}

/// Go's strconv.Quote of s, which fmt's %q prints: s in double quotes, with
/// " and \ escaped, \a \b \f \n \r \t \v, and every rune strconv.IsPrint
/// rejects as \xNN (below a space, and DEL), \uNNNN or \UNNNNNNNN. A patina
/// string is valid UTF-8, so no byte is escaped on its own.
pub fn quote(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 2);
    out.push('"');
    for c in s.chars() {
        match c {
            '"' | '\\' => {
                out.push('\\');
                out.push(c);
            }
            _ if is_print(c as u32) => out.push(c),
            '\u{7}' => out.push_str("\\a"),
            '\u{8}' => out.push_str("\\b"),
            '\u{c}' => out.push_str("\\f"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            '\u{b}' => out.push_str("\\v"),
            _ if c < ' ' || c == '\u{7f}' => out.push_str(&format!("\\x{:02x}", c as u32)),
            _ if (c as u32) < 0x10000 => out.push_str(&format!("\\u{:04x}", c as u32)),
            _ => out.push_str(&format!("\\U{:08x}", c as u32)),
        }
    }
    out.push('"');
    out
}

/// Go's strconv.IsPrint: a letter, mark, number, punctuation, symbol or the
/// ASCII space, by the Unicode tables of the Go release the crate was made
/// with (strconv/isprint.go).
fn is_print(r: u32) -> bool {
    if r <= 0xff {
        if (0x20..=0x7e).contains(&r) {
            return true;
        }
        if (0xa1..=0xff).contains(&r) {
            return r != 0xad;
        }
        return false;
    }
    if r < 0x10000 {
        let rr = r as u16;
        let i = IS_PRINT16.partition_point(|&x| x < rr);
        if i >= IS_PRINT16.len() || rr < IS_PRINT16[i & !1] || IS_PRINT16[i | 1] < rr {
            return false;
        }
        let j = IS_NOT_PRINT16.partition_point(|&x| x < rr);
        return j >= IS_NOT_PRINT16.len() || IS_NOT_PRINT16[j] != rr;
    }
    let i = IS_PRINT32.partition_point(|&x| x < r);
    if i >= IS_PRINT32.len() || r < IS_PRINT32[i & !1] || IS_PRINT32[i | 1] < r {
        return false;
    }
    if r >= 0x20000 {
        return true;
    }
    let rr = (r - 0x10000) as u16;
    let j = IS_NOT_PRINT32.partition_point(|&x| x < rr);
    j >= IS_NOT_PRINT32.len() || IS_NOT_PRINT32[j] != rr
}

// strconv/isprint.go's tables, of the Go release the crate was made with:
// ranges of printable runes, and the unprintable ones inside them.
const IS_PRINT16: [u16; 412] = [
    0x0020, 0x007e, 0x00a1, 0x0377, 0x037a, 0x037f, 0x0384, 0x0556, 0x0559, 0x058a, 0x058d, 0x05c7,
    0x05d0, 0x05ea, 0x05ef, 0x05f4, 0x0606, 0x070d, 0x0710, 0x074a, 0x074d, 0x07b1, 0x07c0, 0x07fa,
    0x07fd, 0x082d, 0x0830, 0x085b, 0x085e, 0x086a, 0x0870, 0x088f, 0x0897, 0x098c, 0x098f, 0x0990,
    0x0993, 0x09b2, 0x09b6, 0x09b9, 0x09bc, 0x09c4, 0x09c7, 0x09c8, 0x09cb, 0x09ce, 0x09d7, 0x09d7,
    0x09dc, 0x09e3, 0x09e6, 0x09fe, 0x0a01, 0x0a0a, 0x0a0f, 0x0a10, 0x0a13, 0x0a39, 0x0a3c, 0x0a42,
    0x0a47, 0x0a48, 0x0a4b, 0x0a4d, 0x0a51, 0x0a51, 0x0a59, 0x0a5e, 0x0a66, 0x0a76, 0x0a81, 0x0ab9,
    0x0abc, 0x0acd, 0x0ad0, 0x0ad0, 0x0ae0, 0x0ae3, 0x0ae6, 0x0af1, 0x0af9, 0x0b0c, 0x0b0f, 0x0b10,
    0x0b13, 0x0b39, 0x0b3c, 0x0b44, 0x0b47, 0x0b48, 0x0b4b, 0x0b4d, 0x0b55, 0x0b57, 0x0b5c, 0x0b63,
    0x0b66, 0x0b77, 0x0b82, 0x0b8a, 0x0b8e, 0x0b95, 0x0b99, 0x0b9f, 0x0ba3, 0x0ba4, 0x0ba8, 0x0baa,
    0x0bae, 0x0bb9, 0x0bbe, 0x0bc2, 0x0bc6, 0x0bcd, 0x0bd0, 0x0bd0, 0x0bd7, 0x0bd7, 0x0be6, 0x0bfa,
    0x0c00, 0x0c39, 0x0c3c, 0x0c4d, 0x0c55, 0x0c5d, 0x0c60, 0x0c63, 0x0c66, 0x0c6f, 0x0c77, 0x0cb9,
    0x0cbc, 0x0ccd, 0x0cd5, 0x0cd6, 0x0cdc, 0x0ce3, 0x0ce6, 0x0cf3, 0x0d00, 0x0d4f, 0x0d54, 0x0d63,
    0x0d66, 0x0d96, 0x0d9a, 0x0dbd, 0x0dc0, 0x0dc6, 0x0dca, 0x0dca, 0x0dcf, 0x0ddf, 0x0de6, 0x0def,
    0x0df2, 0x0df4, 0x0e01, 0x0e3a, 0x0e3f, 0x0e5b, 0x0e81, 0x0ebd, 0x0ec0, 0x0ed9, 0x0edc, 0x0edf,
    0x0f00, 0x0f6c, 0x0f71, 0x0fda, 0x1000, 0x10c7, 0x10cd, 0x10cd, 0x10d0, 0x124d, 0x1250, 0x125d,
    0x1260, 0x128d, 0x1290, 0x12b5, 0x12b8, 0x12c5, 0x12c8, 0x1315, 0x1318, 0x135a, 0x135d, 0x137c,
    0x1380, 0x1399, 0x13a0, 0x13f5, 0x13f8, 0x13fd, 0x1400, 0x169c, 0x16a0, 0x16f8, 0x1700, 0x1715,
    0x171f, 0x1736, 0x1740, 0x1753, 0x1760, 0x1773, 0x1780, 0x17dd, 0x17e0, 0x17e9, 0x17f0, 0x17f9,
    0x1800, 0x1819, 0x1820, 0x1878, 0x1880, 0x18aa, 0x18b0, 0x18f5, 0x1900, 0x192b, 0x1930, 0x193b,
    0x1940, 0x1940, 0x1944, 0x196d, 0x1970, 0x1974, 0x1980, 0x19ab, 0x19b0, 0x19c9, 0x19d0, 0x19da,
    0x19de, 0x1a1b, 0x1a1e, 0x1a7c, 0x1a7f, 0x1a89, 0x1a90, 0x1a99, 0x1aa0, 0x1aad, 0x1ab0, 0x1add,
    0x1ae0, 0x1aeb, 0x1b00, 0x1bf3, 0x1bfc, 0x1c37, 0x1c3b, 0x1c49, 0x1c4d, 0x1c8a, 0x1c90, 0x1cba,
    0x1cbd, 0x1cc7, 0x1cd0, 0x1cfa, 0x1d00, 0x1f15, 0x1f18, 0x1f1d, 0x1f20, 0x1f45, 0x1f48, 0x1f4d,
    0x1f50, 0x1f7d, 0x1f80, 0x1fd3, 0x1fd6, 0x1fef, 0x1ff2, 0x1ffe, 0x2010, 0x2027, 0x2030, 0x205e,
    0x2070, 0x2071, 0x2074, 0x209c, 0x20a0, 0x20c1, 0x20d0, 0x20f0, 0x2100, 0x218b, 0x2190, 0x2429,
    0x2440, 0x244a, 0x2460, 0x2b73, 0x2b76, 0x2cf3, 0x2cf9, 0x2d27, 0x2d2d, 0x2d2d, 0x2d30, 0x2d67,
    0x2d6f, 0x2d70, 0x2d7f, 0x2d96, 0x2da0, 0x2e5d, 0x2e80, 0x2ef3, 0x2f00, 0x2fd5, 0x2ff0, 0x3096,
    0x3099, 0x30ff, 0x3105, 0x31e5, 0x31ef, 0xa48c, 0xa490, 0xa4c6, 0xa4d0, 0xa62b, 0xa640, 0xa6f7,
    0xa700, 0xa7dc, 0xa7f1, 0xa82c, 0xa830, 0xa839, 0xa840, 0xa877, 0xa880, 0xa8c5, 0xa8ce, 0xa8d9,
    0xa8e0, 0xa953, 0xa95f, 0xa97c, 0xa980, 0xa9d9, 0xa9de, 0xaa36, 0xaa40, 0xaa4d, 0xaa50, 0xaa59,
    0xaa5c, 0xaac2, 0xaadb, 0xaaf6, 0xab01, 0xab06, 0xab09, 0xab0e, 0xab11, 0xab16, 0xab20, 0xab6b,
    0xab70, 0xabed, 0xabf0, 0xabf9, 0xac00, 0xd7a3, 0xd7b0, 0xd7c6, 0xd7cb, 0xd7fb, 0xf900, 0xfa6d,
    0xfa70, 0xfad9, 0xfb00, 0xfb06, 0xfb13, 0xfb17, 0xfb1d, 0xfdcf, 0xfdf0, 0xfe19, 0xfe20, 0xfe6b,
    0xfe70, 0xfefc, 0xff01, 0xffbe, 0xffc2, 0xffc7, 0xffca, 0xffcf, 0xffd2, 0xffd7, 0xffda, 0xffdc,
    0xffe0, 0xffee, 0xfffc, 0xfffd,
];
const IS_NOT_PRINT16: [u16; 132] = [
    0x00ad, 0x038b, 0x038d, 0x03a2, 0x0530, 0x0590, 0x061c, 0x06dd, 0x083f, 0x085f, 0x08e2, 0x0984,
    0x09a9, 0x09b1, 0x09de, 0x0a04, 0x0a29, 0x0a31, 0x0a34, 0x0a37, 0x0a3d, 0x0a5d, 0x0a84, 0x0a8e,
    0x0a92, 0x0aa9, 0x0ab1, 0x0ab4, 0x0ac6, 0x0aca, 0x0b00, 0x0b04, 0x0b29, 0x0b31, 0x0b34, 0x0b5e,
    0x0b84, 0x0b91, 0x0b9b, 0x0b9d, 0x0bc9, 0x0c0d, 0x0c11, 0x0c29, 0x0c45, 0x0c49, 0x0c57, 0x0c5b,
    0x0c8d, 0x0c91, 0x0ca9, 0x0cb4, 0x0cc5, 0x0cc9, 0x0cdf, 0x0cf0, 0x0d0d, 0x0d11, 0x0d45, 0x0d49,
    0x0d80, 0x0d84, 0x0db2, 0x0dbc, 0x0dd5, 0x0dd7, 0x0e83, 0x0e85, 0x0e8b, 0x0ea4, 0x0ea6, 0x0ec5,
    0x0ec7, 0x0ecf, 0x0f48, 0x0f98, 0x0fbd, 0x0fcd, 0x10c6, 0x1249, 0x1257, 0x1259, 0x1289, 0x12b1,
    0x12bf, 0x12c1, 0x12d7, 0x1311, 0x1680, 0x176d, 0x1771, 0x180e, 0x191f, 0x1a5f, 0x1b4d, 0x1f58,
    0x1f5a, 0x1f5c, 0x1f5e, 0x1fb5, 0x1fc5, 0x1fdc, 0x1ff5, 0x208f, 0x2d26, 0x2da7, 0x2daf, 0x2db7,
    0x2dbf, 0x2dc7, 0x2dcf, 0x2dd7, 0x2ddf, 0x2e9a, 0x3000, 0x3040, 0x3130, 0x318f, 0x321f, 0xa9ce,
    0xa9ff, 0xab27, 0xab2f, 0xfb37, 0xfb3d, 0xfb3f, 0xfb42, 0xfb45, 0xfe53, 0xfe67, 0xfe75, 0xffe7,
];
const IS_PRINT32: [u32; 566] = [
    0x10000, 0x1004d, 0x10050, 0x1005d, 0x10080, 0x100fa, 0x10100, 0x10102, 0x10107, 0x10133,
    0x10137, 0x1019c, 0x101a0, 0x101a0, 0x101d0, 0x101fd, 0x10280, 0x1029c, 0x102a0, 0x102d0,
    0x102e0, 0x102fb, 0x10300, 0x10323, 0x1032d, 0x1034a, 0x10350, 0x1037a, 0x10380, 0x103c3,
    0x103c8, 0x103d5, 0x10400, 0x1049d, 0x104a0, 0x104a9, 0x104b0, 0x104d3, 0x104d8, 0x104fb,
    0x10500, 0x10527, 0x10530, 0x10563, 0x1056f, 0x105bc, 0x105c0, 0x105f3, 0x10600, 0x10736,
    0x10740, 0x10755, 0x10760, 0x10767, 0x10780, 0x107ba, 0x10800, 0x10805, 0x10808, 0x10838,
    0x1083c, 0x1083c, 0x1083f, 0x1089e, 0x108a7, 0x108af, 0x108e0, 0x108f5, 0x108fb, 0x1091b,
    0x1091f, 0x10939, 0x1093f, 0x10959, 0x10980, 0x109b7, 0x109bc, 0x109cf, 0x109d2, 0x10a06,
    0x10a0c, 0x10a35, 0x10a38, 0x10a3a, 0x10a3f, 0x10a48, 0x10a50, 0x10a58, 0x10a60, 0x10a9f,
    0x10ac0, 0x10ae6, 0x10aeb, 0x10af6, 0x10b00, 0x10b35, 0x10b39, 0x10b55, 0x10b58, 0x10b72,
    0x10b78, 0x10b91, 0x10b99, 0x10b9c, 0x10ba9, 0x10baf, 0x10c00, 0x10c48, 0x10c80, 0x10cb2,
    0x10cc0, 0x10cf2, 0x10cfa, 0x10d27, 0x10d30, 0x10d39, 0x10d40, 0x10d65, 0x10d69, 0x10d85,
    0x10d8e, 0x10d8f, 0x10e60, 0x10ead, 0x10eb0, 0x10eb1, 0x10ec2, 0x10ec7, 0x10ed0, 0x10ed8,
    0x10efa, 0x10f27, 0x10f30, 0x10f59, 0x10f70, 0x10f89, 0x10fb0, 0x10fcb, 0x10fe0, 0x10ff6,
    0x11000, 0x1104d, 0x11052, 0x11075, 0x1107f, 0x110c2, 0x110d0, 0x110e8, 0x110f0, 0x110f9,
    0x11100, 0x11147, 0x11150, 0x11176, 0x11180, 0x111f4, 0x11200, 0x11241, 0x11280, 0x112a9,
    0x112b0, 0x112ea, 0x112f0, 0x112f9, 0x11300, 0x1130c, 0x1130f, 0x11310, 0x11313, 0x11344,
    0x11347, 0x11348, 0x1134b, 0x1134d, 0x11350, 0x11350, 0x11357, 0x11357, 0x1135d, 0x11363,
    0x11366, 0x1136c, 0x11370, 0x11374, 0x11380, 0x1138b, 0x1138e, 0x113c2, 0x113c5, 0x113d8,
    0x113e1, 0x113e2, 0x11400, 0x11461, 0x11480, 0x114c7, 0x114d0, 0x114d9, 0x11580, 0x115b5,
    0x115b8, 0x115dd, 0x11600, 0x11644, 0x11650, 0x11659, 0x11660, 0x1166c, 0x11680, 0x116b9,
    0x116c0, 0x116c9, 0x116d0, 0x116e3, 0x11700, 0x1171a, 0x1171d, 0x1172b, 0x11730, 0x11746,
    0x11800, 0x1183b, 0x118a0, 0x118f2, 0x118ff, 0x11906, 0x11909, 0x11909, 0x1190c, 0x11938,
    0x1193b, 0x11946, 0x11950, 0x11959, 0x119a0, 0x119a7, 0x119aa, 0x119d7, 0x119da, 0x119e4,
    0x11a00, 0x11a47, 0x11a50, 0x11aa2, 0x11ab0, 0x11af8, 0x11b00, 0x11b09, 0x11b60, 0x11b67,
    0x11bc0, 0x11be1, 0x11bf0, 0x11bf9, 0x11c00, 0x11c45, 0x11c50, 0x11c6c, 0x11c70, 0x11c8f,
    0x11c92, 0x11cb6, 0x11d00, 0x11d36, 0x11d3a, 0x11d47, 0x11d50, 0x11d59, 0x11d60, 0x11d98,
    0x11da0, 0x11da9, 0x11db0, 0x11ddb, 0x11de0, 0x11de9, 0x11ee0, 0x11ef8, 0x11f00, 0x11f3a,
    0x11f3e, 0x11f5a, 0x11fb0, 0x11fb0, 0x11fc0, 0x11ff1, 0x11fff, 0x12399, 0x12400, 0x12474,
    0x12480, 0x12543, 0x12f90, 0x12ff2, 0x13000, 0x1342f, 0x13440, 0x13455, 0x13460, 0x143fa,
    0x14400, 0x14646, 0x16100, 0x16139, 0x16800, 0x16a38, 0x16a40, 0x16a69, 0x16a6e, 0x16ac9,
    0x16ad0, 0x16aed, 0x16af0, 0x16af5, 0x16b00, 0x16b45, 0x16b50, 0x16b77, 0x16b7d, 0x16b8f,
    0x16d40, 0x16d79, 0x16e40, 0x16e9a, 0x16ea0, 0x16eb8, 0x16ebb, 0x16ed3, 0x16f00, 0x16f4a,
    0x16f4f, 0x16f87, 0x16f8f, 0x16f9f, 0x16fe0, 0x16fe4, 0x16ff0, 0x16ff6, 0x17000, 0x18cd5,
    0x18cff, 0x18d1e, 0x18d80, 0x18df2, 0x1aff0, 0x1b122, 0x1b132, 0x1b132, 0x1b150, 0x1b152,
    0x1b155, 0x1b155, 0x1b164, 0x1b167, 0x1b170, 0x1b2fb, 0x1bc00, 0x1bc6a, 0x1bc70, 0x1bc7c,
    0x1bc80, 0x1bc88, 0x1bc90, 0x1bc99, 0x1bc9c, 0x1bc9f, 0x1cc00, 0x1ccfc, 0x1cd00, 0x1ceb3,
    0x1ceba, 0x1ced0, 0x1cee0, 0x1cef0, 0x1cf00, 0x1cf2d, 0x1cf30, 0x1cf46, 0x1cf50, 0x1cfc3,
    0x1d000, 0x1d0f5, 0x1d100, 0x1d126, 0x1d129, 0x1d172, 0x1d17b, 0x1d1ea, 0x1d200, 0x1d245,
    0x1d2c0, 0x1d2d3, 0x1d2e0, 0x1d2f3, 0x1d300, 0x1d356, 0x1d360, 0x1d378, 0x1d400, 0x1d49f,
    0x1d4a2, 0x1d4a2, 0x1d4a5, 0x1d4a6, 0x1d4a9, 0x1d50a, 0x1d50d, 0x1d546, 0x1d54a, 0x1d6a5,
    0x1d6a8, 0x1d7cb, 0x1d7ce, 0x1da8b, 0x1da9b, 0x1daaf, 0x1df00, 0x1df1e, 0x1df25, 0x1df2a,
    0x1e000, 0x1e018, 0x1e01b, 0x1e02a, 0x1e030, 0x1e06d, 0x1e08f, 0x1e08f, 0x1e100, 0x1e12c,
    0x1e130, 0x1e13d, 0x1e140, 0x1e149, 0x1e14e, 0x1e14f, 0x1e290, 0x1e2ae, 0x1e2c0, 0x1e2f9,
    0x1e2ff, 0x1e2ff, 0x1e4d0, 0x1e4f9, 0x1e5d0, 0x1e5fa, 0x1e5ff, 0x1e5ff, 0x1e6c0, 0x1e6f5,
    0x1e6fe, 0x1e6ff, 0x1e7e0, 0x1e8c4, 0x1e8c7, 0x1e8d6, 0x1e900, 0x1e94b, 0x1e950, 0x1e959,
    0x1e95e, 0x1e95f, 0x1ec71, 0x1ecb4, 0x1ed01, 0x1ed3d, 0x1ee00, 0x1ee24, 0x1ee27, 0x1ee3b,
    0x1ee42, 0x1ee42, 0x1ee47, 0x1ee54, 0x1ee57, 0x1ee64, 0x1ee67, 0x1ee9b, 0x1eea1, 0x1eebb,
    0x1eef0, 0x1eef1, 0x1f000, 0x1f02b, 0x1f030, 0x1f093, 0x1f0a0, 0x1f0ae, 0x1f0b1, 0x1f0f5,
    0x1f100, 0x1f1ad, 0x1f1e6, 0x1f202, 0x1f210, 0x1f23b, 0x1f240, 0x1f248, 0x1f250, 0x1f251,
    0x1f260, 0x1f265, 0x1f300, 0x1f6d8, 0x1f6dc, 0x1f6ec, 0x1f6f0, 0x1f6fc, 0x1f700, 0x1f7d9,
    0x1f7e0, 0x1f7eb, 0x1f7f0, 0x1f7f0, 0x1f800, 0x1f80b, 0x1f810, 0x1f847, 0x1f850, 0x1f859,
    0x1f860, 0x1f887, 0x1f890, 0x1f8ad, 0x1f8b0, 0x1f8bb, 0x1f8c0, 0x1f8c1, 0x1f8d0, 0x1f8d8,
    0x1f900, 0x1fa57, 0x1fa60, 0x1fa6d, 0x1fa70, 0x1fa7c, 0x1fa80, 0x1fa8a, 0x1fa8e, 0x1fac8,
    0x1facd, 0x1fadc, 0x1fadf, 0x1faea, 0x1faef, 0x1faf8, 0x1fb00, 0x1fbfa, 0x20000, 0x2a6df,
    0x2a700, 0x2b81d, 0x2b820, 0x2cead, 0x2ceb0, 0x2ebe0, 0x2ebf0, 0x2ee5d, 0x2f800, 0x2fa1d,
    0x30000, 0x3134a, 0x31350, 0x33479, 0xe0100, 0xe01ef,
];
const IS_NOT_PRINT32: [u16; 120] = [
    0x000c, 0x0027, 0x003b, 0x003e, 0x018f, 0x039e, 0x057b, 0x058b, 0x0593, 0x0596, 0x05a2, 0x05b2,
    0x05ba, 0x0786, 0x07b1, 0x0809, 0x0836, 0x0856, 0x08f3, 0x0a04, 0x0a14, 0x0a18, 0x0e7f, 0x0eaa,
    0x10bd, 0x1135, 0x11e0, 0x1212, 0x1287, 0x1289, 0x128e, 0x129e, 0x1304, 0x1329, 0x1331, 0x1334,
    0x133a, 0x138a, 0x138f, 0x13b6, 0x13c1, 0x13c6, 0x13cb, 0x13d6, 0x145c, 0x1914, 0x1917, 0x1936,
    0x1c09, 0x1c37, 0x1ca8, 0x1d07, 0x1d0a, 0x1d3b, 0x1d3e, 0x1d66, 0x1d69, 0x1d8f, 0x1d92, 0x1f11,
    0x246f, 0x6a5f, 0x6abf, 0x6b5a, 0x6b62, 0xaff4, 0xaffc, 0xafff, 0xd455, 0xd49d, 0xd4ad, 0xd4ba,
    0xd4bc, 0xd4c4, 0xd506, 0xd515, 0xd51d, 0xd53a, 0xd53f, 0xd545, 0xd551, 0xdaa0, 0xe007, 0xe022,
    0xe025, 0xe6df, 0xe7e7, 0xe7ec, 0xe7ef, 0xe7ff, 0xee04, 0xee20, 0xee23, 0xee28, 0xee33, 0xee38,
    0xee3a, 0xee48, 0xee4a, 0xee4c, 0xee50, 0xee53, 0xee58, 0xee5a, 0xee5c, 0xee5e, 0xee60, 0xee63,
    0xee6b, 0xee73, 0xee78, 0xee7d, 0xee7f, 0xee8a, 0xeea4, 0xeeaa, 0xf0c0, 0xf0d0, 0xfac7, 0xfb93,
];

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

/// Go's strconv.Quote of a string's bytes, which fmt's %q prints: as
/// quote, with each byte that does not begin a valid UTF-8 sequence
/// escaped as \xNN.
pub fn quote_bytes(b: &[u8]) -> String {
    let mut out = String::from("\"");
    let mut i = 0;
    while i < b.len() {
        let (r, w) = decode_rune(&b[i..]);
        if r == 0xfffd && w == 1 {
            out.push_str(&format!("\\x{:02x}", b[i]));
        } else {
            let q = quote(std::str::from_utf8(&b[i..i + w]).unwrap());
            out.push_str(&q[1..q.len() - 1]);
        }
        i += w;
    }
    out.push('"');
    out
}
