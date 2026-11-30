/// t := a[low:high], a view of an array (RFC 0021, step 3b): the array's
/// elements are the backing array, so t's capacity reaches its end.
pub fn array_view<T>(a: &[T], low: i64, high: Option<i64>) -> View<'_, T> {
    let all = View {
        buf: a,
        start: 0,
        len: a.len(),
        nil: false,
    };
    all.view(low, high)
}

/// t := a[low:high:max], a view of an array ending its capacity at max.
pub fn array_view3<T>(a: &[T], low: i64, high: i64, max: i64) -> View<'_, T> {
    let all = View {
        buf: a,
        start: 0,
        len: a.len(),
        nil: false,
    };
    all.view3(low, high, max)
}

/// t := a[low:high], a view of an array written through.
pub fn array_view_mut<T>(a: &mut [T], low: i64, high: Option<i64>) -> ViewMut<'_, T> {
    let (off, len) = window(a.len(), a.len(), low, high);
    ViewMut {
        buf: a,
        start: off,
        len,
        nil: false,
    }
}

/// t := a[low:high:max], a view of an array written through.
pub fn array_view3_mut<T>(a: &mut [T], low: i64, high: i64, max: i64) -> ViewMut<'_, T> {
    let (off, len, cap) = window3(a.len(), low, high, max);
    ViewMut {
        buf: &mut a[..off + cap],
        start: off,
        len,
        nil: false,
    }
}
