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
