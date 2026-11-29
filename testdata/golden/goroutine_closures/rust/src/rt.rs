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

/// Go's map (RFC 0019): a HashMap with a fixed hasher, so every run of
/// the program is the same.
pub type Map<K, V> = std::collections::HashMap<
    K,
    V,
    std::hash::BuildHasherDefault<std::collections::hash_map::DefaultHasher>,
>;

/// %v of a map, as fmt prints it: map[k:v ...], its keys sorted.
pub fn show_map<K: Ord, V>(
    m: &Map<K, V>,
    key: impl Fn(&K) -> String,
    val: impl Fn(&V) -> String,
) -> String {
    let mut entries: Vec<(&K, &V)> = m.iter().collect();
    entries.sort_unstable_by_key(|e| e.0);
    let parts: Vec<String> = entries
        .iter()
        .map(|&(k, v)| format!("{}:{}", key(k), val(v)))
        .collect();
    format!("map[{}]", parts.join(" "))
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

/// Go's sync.Mutex owning the fields it guards (RFC 0002, step 3b,
/// decision 5): a handle, a clone of which is the same mutex and fields,
/// as goroutines share a Go struct through a pointer. Lock waits, asleep
/// for the deadlock check, while another goroutine holds it, as Go's does;
/// the fields are reached only through the guard Lock gives.
pub struct Mutex<T>(std::sync::Arc<MutexState<T>>);

pub struct MutexState<T> {
    // Whether a goroutine holds it; changed only while SCHED is held.
    locked: std::sync::Mutex<bool>,
    fields: std::sync::Mutex<T>,
}

impl<T> Clone for Mutex<T> {
    fn clone(&self) -> Self {
        Mutex(self.0.clone())
    }
}

impl<T: Default> Default for Mutex<T> {
    fn default() -> Self {
        Mutex::new(T::default())
    }
}

impl<T> Mutex<T> {
    /// The mutex, unlocked, guarding fields.
    pub fn new(fields: T) -> Self {
        Mutex(std::sync::Arc::new(MutexState {
            locked: std::sync::Mutex::new(false),
            fields: std::sync::Mutex::new(fields),
        }))
    }

    fn locked(&self) -> std::sync::MutexGuard<'_, bool> {
        self.0.locked.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// c.mu.Lock(): the guard, held until it is dropped, c.mu.Unlock().
    pub fn lock(&self) -> Guard<'_, T> {
        let mut g = sched();
        while *self.locked() {
            g = sleep_on(g, "sync.Mutex.Lock");
        }
        *self.locked() = true;
        drop(g);
        let fields = self.0.fields.lock().unwrap_or_else(|e| e.into_inner());
        Guard {
            mutex: self,
            fields: Some(fields),
        }
    }
}

/// A held Mutex: its fields, until it is dropped, which unlocks it and
/// wakes a goroutine waiting to Lock it.
pub struct Guard<'a, T> {
    mutex: &'a Mutex<T>,
    fields: Option<std::sync::MutexGuard<'a, T>>,
}

impl<T> std::ops::Deref for Guard<'_, T> {
    type Target = T;

    fn deref(&self) -> &T {
        self.fields.as_ref().expect("a held guard")
    }
}

impl<T> std::ops::DerefMut for Guard<'_, T> {
    fn deref_mut(&mut self) -> &mut T {
        self.fields.as_mut().expect("a held guard")
    }
}

impl<T> Drop for Guard<'_, T> {
    fn drop(&mut self) {
        self.fields = None;
        let mut g = sched();
        *self.mutex.locked() = false;
        changed(&mut g);
    }
}

/// Go's sync.WaitGroup (RFC 0002, step 1b): a handle, a clone of which is
/// the same group, as a *sync.WaitGroup shared by goroutines is. Wait is
/// asleep until the count is zero, for the deadlock check.
#[derive(Clone, Default)]
pub struct WaitGroup(std::sync::Arc<std::sync::Mutex<i64>>);

impl WaitGroup {
    /// Its count; taken only while SCHED is held.
    fn count(&self) -> std::sync::MutexGuard<'_, i64> {
        self.0.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// wg.Add(n); a negative count is Go's panic.
    pub fn add(&self, n: i64) {
        let mut g = sched();
        let mut c = self.count();
        *c += n;
        if *c < 0 {
            drop(c);
            drop(g);
            panic!("gopatina-user-panic:sync: negative WaitGroup counter");
        }
        if *c == 0 {
            drop(c);
            changed(&mut g);
        }
    }

    /// wg.Done().
    pub fn done(&self) {
        self.add(-1);
    }

    /// wg.Wait(): until the count is zero.
    pub fn wait(&self) {
        let mut g = sched();
        while *self.count() > 0 {
            g = sleep_on(g, "semacquire");
        }
    }

    /// wg.Go(f) (Go 1.25): Add(1), then f in a goroutine, then Done.
    pub fn go(&self, f: impl FnOnce() + Send + 'static) {
        self.add(1);
        let wg = self.clone();
        go(move || {
            f();
            wg.done();
        });
    }
}

/// The calls a function defers, run last first when it returns or as a
/// panic unwinds through it, as Go runs them.
#[derive(Default)]
pub struct Defers(Vec<Box<dyn FnOnce()>>);

impl Defers {
    /// Defers printing text, made when the defer statement runs, as Go
    /// evaluates a deferred call's arguments.
    pub fn print(&mut self, text: String) {
        self.0.push(Box::new(move || print!("{text}")));
    }
}

impl Drop for Defers {
    fn drop(&mut self) {
        while let Some(call) = self.0.pop() {
            call();
        }
    }
}

impl Defers {
    /// Defers calling f, a function literal that owns copies of what it
    /// uses (RFC 0018, step 5).
    pub fn call(&mut self, f: impl FnOnce() + 'static) {
        self.0.push(Box::new(f));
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

/// Runs main as Go does when the program defers calls: a panic unwinds,
/// running them, and then its message goes to standard error and the
/// program exits with status 2.
pub fn run_main(main: impl FnOnce()) {
    quiet_hook();
    if std::panic::catch_unwind(std::panic::AssertUnwindSafe(main)).is_err() {
        let _ = std::io::Write::flush(&mut std::io::stdout());
        eprintln!("panic: {}", go_panic_message(&panic_raw()));
        std::process::exit(2);
    }
}
