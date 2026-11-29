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
