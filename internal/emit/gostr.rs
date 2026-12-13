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
