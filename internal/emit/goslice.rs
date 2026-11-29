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
