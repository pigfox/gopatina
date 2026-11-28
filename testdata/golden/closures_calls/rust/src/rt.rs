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

/// The goroutines that run, main's included, and how many wait on a
/// channel with nothing to wake them (RFC 0002, decision 6): all of them is
/// Go's deadlock.
struct Sched {
    running: usize,
    asleep: usize,
}

/// One lock for the scheduler's counts: a goroutine is asleep only while
/// it waits and no one has made its channel ready since, which the lock
/// keeps exact, so the deadlock check never fires on one about to wake, nor
/// on one that sleeps, computes or waits for input.
static SCHED: std::sync::Mutex<Sched> = std::sync::Mutex::new(Sched {
    running: 1,
    asleep: 0,
});

fn sched() -> std::sync::MutexGuard<'static, Sched> {
    SCHED.lock().unwrap_or_else(|e| e.into_inner())
}

/// Go's channel (RFC 0002, decision 2): unbuffered (a hand-off) or
/// buffered, closed explicitly, with many senders and receivers. A clone of
/// the handle is the same channel, as a copy of a Go channel is.
pub struct Chan<T>(std::sync::Arc<ChanInner<T>>);

pub struct ChanInner<T> {
    state: std::sync::Mutex<ChanState<T>>,
    ready: std::sync::Condvar,
}

struct ChanState<T> {
    buf: std::collections::VecDeque<T>,
    cap: usize,
    closed: bool,
    // An unbuffered send waits in buf until a receiver takes it: sent and
    // taken count the hand-offs, so a sender knows when its own is taken.
    sent: u64,
    taken: u64,
    // The goroutines asleep on this channel, woken when it changes.
    sleepers: usize,
}

impl<T> Clone for Chan<T> {
    fn clone(&self) -> Self {
        Chan(std::sync::Arc::clone(&self.0))
    }
}

impl<T> Chan<T> {
    /// make(chan T, cap).
    pub fn new(cap: usize) -> Self {
        Chan(std::sync::Arc::new(ChanInner {
            state: std::sync::Mutex::new(ChanState {
                buf: std::collections::VecDeque::new(),
                cap,
                closed: false,
                sent: 0,
                taken: 0,
                sleepers: 0,
            }),
            ready: std::sync::Condvar::new(),
        }))
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, ChanState<T>> {
        self.0.state.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// Wakes every goroutine waiting on the channel, which is then no
    /// longer asleep, before the lock is released.
    fn wake(&self, s: &mut ChanState<T>) {
        if s.sleepers > 0 {
            sched().asleep -= s.sleepers;
            s.sleepers = 0;
            self.0.ready.notify_all();
        }
    }

    /// Waits for the channel to change, asleep until woken. When every
    /// goroutine is then asleep, the program is deadlocked, as Go says.
    fn wait<'a>(
        &self,
        mut s: std::sync::MutexGuard<'a, ChanState<T>>,
        what: &str,
    ) -> std::sync::MutexGuard<'a, ChanState<T>> {
        s.sleepers += 1;
        {
            let mut g = sched();
            g.asleep += 1;
            if g.asleep == g.running {
                deadlock(what);
            }
        }
        self.0.ready.wait(s).unwrap_or_else(|e| e.into_inner())
    }

    /// ch <- v.
    pub fn send(&self, v: T) {
        let mut s = self.lock();
        if s.closed {
            drop(s);
            panic!("gopatina-user-panic:send on closed channel");
        }
        if s.cap > 0 {
            while s.buf.len() == s.cap && !s.closed {
                s = self.wait(s, "chan send");
            }
            if s.closed {
                drop(s);
                panic!("gopatina-user-panic:send on closed channel");
            }
            s.buf.push_back(v);
            self.wake(&mut s);
            return;
        }
        // Unbuffered: one value in flight, handed to one receiver; the
        // send returns once it is taken.
        while !s.buf.is_empty() {
            s = self.wait(s, "chan send");
        }
        s.buf.push_back(v);
        s.sent += 1;
        let mine = s.sent;
        self.wake(&mut s);
        while s.taken < mine {
            s = self.wait(s, "chan send");
        }
    }

    /// v, ok := <-ch: the value and true, or the zero value and false once
    /// the channel is closed and empty.
    pub fn recv_ok(&self) -> (T, bool)
    where
        T: Default,
    {
        let mut s = self.lock();
        loop {
            if let Some(v) = s.buf.pop_front() {
                if s.cap == 0 {
                    s.taken += 1;
                }
                self.wake(&mut s);
                return (v, true);
            }
            if s.closed {
                return (T::default(), false);
            }
            s = self.wait(s, "chan receive");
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
        let mut s = self.lock();
        if s.closed {
            drop(s);
            panic!("gopatina-user-panic:close of closed channel");
        }
        s.closed = true;
        self.wake(&mut s);
    }

    /// len(ch): the values buffered.
    pub fn len(&self) -> i64 {
        let s = self.lock();
        if s.cap == 0 { 0 } else { s.buf.len() as i64 }
    }

    /// len(ch) == 0.
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// cap(ch).
    pub fn cap(&self) -> i64 {
        self.lock().cap as i64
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

/// Go's message when every goroutine is asleep, and its exit status.
fn deadlock(what: &str) -> ! {
    let _ = std::io::Write::flush(&mut std::io::stdout());
    eprintln!("fatal error: all goroutines are asleep - deadlock!\n\ngoroutine 1 [{what}]:");
    std::process::exit(2);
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
        if g.asleep == g.running {
            deadlock("chan receive");
        }
    });
}

/// Go's sync.WaitGroup (RFC 0002, step 1b): a handle, a clone of which is
/// the same group, as *sync.WaitGroup shared by goroutines is. Wait is
/// asleep until the count is zero, for the deadlock check.
pub struct WaitGroup(std::sync::Arc<WaitInner>);

pub struct WaitInner {
    state: std::sync::Mutex<WaitState>,
    zero: std::sync::Condvar,
}

struct WaitState {
    count: i64,
    sleepers: usize,
}

impl Clone for WaitGroup {
    fn clone(&self) -> Self {
        WaitGroup(std::sync::Arc::clone(&self.0))
    }
}

impl Default for WaitGroup {
    fn default() -> Self {
        WaitGroup(std::sync::Arc::new(WaitInner {
            state: std::sync::Mutex::new(WaitState {
                count: 0,
                sleepers: 0,
            }),
            zero: std::sync::Condvar::new(),
        }))
    }
}

impl WaitGroup {
    fn lock(&self) -> std::sync::MutexGuard<'_, WaitState> {
        self.0.state.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// wg.Add(n); a negative count is Go's panic.
    pub fn add(&self, n: i64) {
        let mut s = self.lock();
        s.count += n;
        if s.count < 0 {
            drop(s);
            panic!("gopatina-user-panic:sync: negative WaitGroup counter");
        }
        if s.count == 0 && s.sleepers > 0 {
            sched().asleep -= s.sleepers;
            s.sleepers = 0;
            self.0.zero.notify_all();
        }
    }

    /// wg.Done().
    pub fn done(&self) {
        self.add(-1);
    }

    /// wg.Wait(): until the count is zero.
    pub fn wait(&self) {
        let mut s = self.lock();
        while s.count > 0 {
            s.sleepers += 1;
            {
                let mut g = sched();
                g.asleep += 1;
                if g.asleep == g.running {
                    deadlock("semacquire");
                }
            }
            s = self.0.zero.wait(s).unwrap_or_else(|e| e.into_inner());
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
