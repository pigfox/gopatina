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

/// The byte offset and code point of each character of s, as Go's
/// for i, r := range s produces them.
pub fn runes(s: &str) -> impl Iterator<Item = (i64, i32)> + '_ {
    s.char_indices().map(|(i, c)| (i as i64, c as i32))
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

/// A case of a select (RFC 0002, step 2): whether it can go now, and
/// doing it, both while SCHED is held; and whether its goroutine waits on
/// it, for an unbuffered send that is ready only when a receiver waits.
pub trait Case {
    fn ready(&self) -> bool;
    fn fire(&mut self, g: &mut Sched);
    fn waiting(&self, g: &mut Sched, on: bool);
}

/// case v, ok := <-ch.
pub struct Recv<'a, T> {
    ch: &'a Chan<T>,
    got: Option<(T, bool)>,
}

impl<'a, T: Default> Recv<'a, T> {
    pub fn new(ch: &'a Chan<T>) -> Self {
        Recv { ch, got: None }
    }

    /// The value received.
    pub fn take(&mut self) -> T {
        self.got.take().map(|(v, _)| v).unwrap_or_default()
    }

    /// The value received, and whether the channel was open.
    pub fn take_ok(&mut self) -> (T, bool) {
        self.got.take().unwrap_or_default()
    }
}

impl<T: Default> Case for Recv<'_, T> {
    fn ready(&self) -> bool {
        let s = self.ch.state();
        !s.buf.is_empty() || s.closed
    }

    fn fire(&mut self, g: &mut Sched) {
        self.got = self.ch.take(g);
    }

    fn waiting(&self, g: &mut Sched, on: bool) {
        self.ch.receiver_waits(g, on);
    }
}

/// case ch <- v.
pub struct Sending<'a, T> {
    ch: &'a Chan<T>,
    v: Option<T>,
}

impl<'a, T> Sending<'a, T> {
    pub fn new(ch: &'a Chan<T>, v: T) -> Self {
        Sending { ch, v: Some(v) }
    }
}

impl<T> Case for Sending<'_, T> {
    fn ready(&self) -> bool {
        let s = self.ch.state();
        s.closed || s.cap > 0 && s.buf.len() < s.cap || s.cap == 0 && s.buf.len() < s.receivers
    }

    fn fire(&mut self, g: &mut Sched) {
        let mut s = self.ch.state();
        if s.closed {
            drop(s);
            panic!("gopatina-user-panic:send on closed channel");
        }
        s.buf.extend(self.v.take());
        if s.cap == 0 {
            s.sent += 1;
        }
        drop(s);
        changed(g);
    }

    fn waiting(&self, _g: &mut Sched, on: bool) {
        let mut s = self.ch.state();
        if on {
            s.select_senders += 1;
        } else {
            s.select_senders -= 1;
        }
    }
}

/// select: one of the cases that can go, chosen at random as Go chooses
/// (decision 4), its index; or cases.len() for default when none can and
/// there is one. Without default, it is asleep until one can.
pub fn select(cases: &mut [&mut dyn Case], default: bool) -> usize {
    let mut g = sched();
    loop {
        let ready: Vec<usize> = (0..cases.len()).filter(|&i| cases[i].ready()).collect();
        if !ready.is_empty() {
            let i = ready[pick(ready.len())];
            cases[i].fire(&mut g);
            return i;
        }
        if default {
            return cases.len();
        }
        for c in cases.iter() {
            c.waiting(&mut g, true);
        }
        g = sleep_on(g, "select");
        for c in cases.iter() {
            c.waiting(&mut g, false);
        }
    }
}

/// A number below n, from a generator seeded by the clock: select's choice.
fn pick(n: usize) -> usize {
    static SEED: std::sync::atomic::AtomicU64 = std::sync::atomic::AtomicU64::new(0);
    let mut x = SEED.load(std::sync::atomic::Ordering::Relaxed);
    if x == 0 {
        x = std::time::SystemTime::now()
            .duration_since(std::time::UNIX_EPOCH)
            .map_or(1, |d| d.as_nanos() as u64)
            | 1;
    }
    x ^= x << 13;
    x ^= x >> 7;
    x ^= x << 17;
    SEED.store(x, std::sync::atomic::Ordering::Relaxed);
    (x % n as u64) as usize
}

/// Go's time.Timer (RFC 0002, step 2): its channel gets one value when it
/// fires, unless it was stopped first. A timer still to fire keeps the
/// program from being deadlocked: a goroutine waiting for it will wake.
#[derive(Clone)]
pub struct Timer {
    pub c: Chan<()>,
    state: std::sync::Arc<std::sync::Mutex<TimerState>>,
}

#[derive(Default)]
struct TimerState {
    fired: bool,
    stopped: bool,
}

/// time.NewTimer(d).
pub fn new_timer(d: i64) -> Timer {
    let c = Chan::new(1);
    let state = std::sync::Arc::new(std::sync::Mutex::new(TimerState::default()));
    sched().timers += 1;
    let (fire, st) = (c.clone(), std::sync::Arc::clone(&state));
    std::thread::spawn(move || {
        std::thread::sleep(std::time::Duration::from_nanos(d.max(0) as u64));
        let mut g = sched();
        let mut s = st.lock().unwrap_or_else(|e| e.into_inner());
        if !s.stopped {
            s.fired = true;
            g.timers -= 1;
            fire.state().buf.push_back(());
            changed(&mut g);
        }
    });
    Timer { c, state }
}

impl Timer {
    /// t.Stop(): true if it stopped the timer before it fired.
    pub fn stop(&self) -> bool {
        let mut g = sched();
        let mut s = self.state.lock().unwrap_or_else(|e| e.into_inner());
        if s.fired || s.stopped {
            return false;
        }
        s.stopped = true;
        g.timers -= 1;
        true
    }
}

/// time.After(d): the channel of a new timer.
pub fn after(d: i64) -> Chan<()> {
    new_timer(d).c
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
