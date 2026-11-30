/// The window s[low:high:max] of a slice of capacity cap, as an offset, a
/// length and a capacity, after Go's checks, in Go's order (RFC 0021,
/// step 3).
fn window3(cap: usize, low: i64, high: i64, max: i64) -> (usize, usize, usize) {
    if max < 0 {
        panic!("runtime error: slice bounds out of range [::{max}]");
    }
    if max as u64 > cap as u64 {
        panic!("runtime error: slice bounds out of range [::{max}] with capacity {cap}");
    }
    if high < 0 {
        panic!("runtime error: slice bounds out of range [:{high}:]");
    }
    if high > max {
        panic!("runtime error: slice bounds out of range [:{high}:{max}]");
    }
    if low < 0 {
        panic!("runtime error: slice bounds out of range [{low}::]");
    }
    if low > high {
        panic!("runtime error: slice bounds out of range [{low}:{high}:]");
    }
    (low as usize, (high - low) as usize, (max - low) as usize)
}

impl<T: GoElem> GoSlice<T> {
    /// s = s[low:high:max]: the window moves and the capacity ends at max.
    /// Nothing else holds the array past max (a view of it would be live,
    /// which the checker refuses), so dropping it changes nothing Go can
    /// see, and the next append that needs room reallocates, as in Go.
    pub fn reslice3(&mut self, low: i64, high: i64, max: i64) {
        let (off, len, cap) = window3(self.cap(), low, high, max);
        self.buf.truncate(self.start + off + cap);
        self.start += off;
        self.len = len;
    }

    /// t := s[low:high], written through while s is not used: a mutable
    /// view of s's array.
    pub fn view_mut(&mut self, low: i64, high: Option<i64>) -> ViewMut<'_, T> {
        let (off, len) = window(self.cap(), self.len, low, high);
        let start = self.start + off;
        ViewMut {
            buf: &mut self.buf[..],
            start,
            len,
            nil: self.nil,
        }
    }

    /// t := s[low:high:max], written through while s is not used.
    pub fn view3_mut(&mut self, low: i64, high: i64, max: i64) -> ViewMut<'_, T> {
        let (off, len, cap) = window3(self.cap(), low, high, max);
        let start = self.start + off;
        ViewMut {
            buf: &mut self.buf[..start + cap],
            start,
            len,
            nil: self.nil,
        }
    }

    /// t := s[low:high:max]: a view whose capacity ends at max.
    pub fn view3(&self, low: i64, high: i64, max: i64) -> View<'_, T> {
        self.as_view().view3(low, high, max)
    }
}

impl<'a, T> View<'a, T> {
    /// u := t[low:high:max].
    pub fn view3(&self, low: i64, high: i64, max: i64) -> View<'a, T> {
        let (off, len, cap) = window3(self.cap(), low, high, max);
        let start = self.start + off;
        View {
            buf: &self.buf[..start + cap],
            start,
            len,
            nil: self.nil,
        }
    }
}

/// A view written through (RFC 0021, step 3): a mutable borrow of a
/// slice's array with a window of its own, while nothing else uses the
/// array. Its writes are the array's, as in Go.
pub struct ViewMut<'a, T> {
    buf: &'a mut [T],
    start: usize,
    len: usize,
    nil: bool,
}

impl<T> ViewMut<'_, T> {
    /// cap(t).
    pub fn cap(&self) -> usize {
        self.buf.len() - self.start
    }

    /// t == nil.
    pub fn is_nil(&self) -> bool {
        self.nil
    }

    /// t lent as a view to a parameter that takes views, which only reads.
    pub fn as_view(&self) -> View<'_, T> {
        View {
            buf: &self.buf[..],
            start: self.start,
            len: self.len,
            nil: self.nil,
        }
    }
}

impl<T> std::ops::Deref for ViewMut<'_, T> {
    type Target = [T];
    fn deref(&self) -> &[T] {
        &self.buf[self.start..self.start + self.len]
    }
}

impl<T> std::ops::DerefMut for ViewMut<'_, T> {
    fn deref_mut(&mut self) -> &mut [T] {
        &mut self.buf[self.start..self.start + self.len]
    }
}
