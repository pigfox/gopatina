/// A Go string that may hold bytes that are not valid UTF-8, as Go has
/// them (RFC 0024): compared, ordered and hashed by its bytes.
#[derive(Clone, Default, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct GoStr(std::sync::Arc<[u8]>);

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
