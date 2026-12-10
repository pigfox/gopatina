/// sort.Slice's order: Go's pdqsort_func (sort/zsortfunc.go) run over the
/// positions of a slice of n elements, so less is called with the same
/// indexes, in the same order, as Go's sort.Slice calls it. Go swaps the
/// elements as it goes; here idx[p] is the element at position p, and less
/// is asked about the original elements there, which is what Go's less
/// reads. The result is the original index of each position, in order.
pub fn sort_order(n: usize, less: impl FnMut(i64, i64) -> bool) -> Vec<usize> {
    let mut data = PdqData {
        less,
        idx: (0..n).collect(),
    };
    let length = n as isize;
    let limit = (usize::BITS - n.leading_zeros()) as isize;
    pdq_sort(&mut data, 0, length, limit);
    data.idx
}

/// Puts the elements of s in order, the original index of each position
/// (sort_order), by swaps along the permutation's cycles.
pub fn apply_order<T>(order: Vec<usize>, s: &mut [T]) {
    let mut done = vec![false; order.len()];
    for start in 0..order.len() {
        let mut p = start;
        while !done[p] {
            done[p] = true;
            let q = order[p];
            if q == start {
                break;
            }
            s.swap(p, q);
            p = q;
        }
    }
}

struct PdqData<F: FnMut(i64, i64) -> bool> {
    less: F,
    idx: Vec<usize>,
}

impl<F: FnMut(i64, i64) -> bool> PdqData<F> {
    fn less(&mut self, i: isize, j: isize) -> bool {
        (self.less)(self.idx[i as usize] as i64, self.idx[j as usize] as i64)
    }

    fn swap(&mut self, i: isize, j: isize) {
        self.idx.swap(i as usize, j as usize);
    }
}

#[derive(PartialEq)]
enum PdqHint {
    Unknown,
    Increasing,
    Decreasing,
}

fn pdq_insertion_sort<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    for i in a + 1..b {
        let mut j = i;
        while j > a && data.less(j, j - 1) {
            data.swap(j, j - 1);
            j -= 1;
        }
    }
}

fn pdq_sift_down<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    lo: isize,
    hi: isize,
    first: isize,
) {
    let mut root = lo;
    loop {
        let mut child = 2 * root + 1;
        if child >= hi {
            break;
        }
        if child + 1 < hi && data.less(first + child, first + child + 1) {
            child += 1;
        }
        if !data.less(first + root, first + child) {
            return;
        }
        data.swap(first + root, first + child);
        root = child;
    }
}

fn pdq_heap_sort<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    let first = a;
    let lo = 0;
    let hi = b - a;
    let mut i = (hi - 1) / 2;
    while i >= 0 {
        pdq_sift_down(data, i, hi, first);
        i -= 1;
    }
    let mut i = hi - 1;
    while i >= 0 {
        data.swap(first, first + i);
        pdq_sift_down(data, lo, i, first);
        i -= 1;
    }
}

fn pdq_sort<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    mut a: isize,
    mut b: isize,
    mut limit: isize,
) {
    const MAX_INSERTION: isize = 12;
    let mut was_balanced = true;
    let mut was_partitioned = true;
    loop {
        let length = b - a;
        if length <= MAX_INSERTION {
            pdq_insertion_sort(data, a, b);
            return;
        }
        if limit == 0 {
            pdq_heap_sort(data, a, b);
            return;
        }
        if !was_balanced {
            pdq_break_patterns(data, a, b);
            limit -= 1;
        }
        let (mut pivot, mut hint) = pdq_choose_pivot(data, a, b);
        if hint == PdqHint::Decreasing {
            pdq_reverse_range(data, a, b);
            pivot = (b - 1) - (pivot - a);
            hint = PdqHint::Increasing;
        }
        if was_balanced
            && was_partitioned
            && hint == PdqHint::Increasing
            && pdq_partial_insertion_sort(data, a, b)
        {
            return;
        }
        if a > 0 && !data.less(a - 1, pivot) {
            a = pdq_partition_equal(data, a, b, pivot);
            continue;
        }
        let (mid, already_partitioned) = pdq_partition(data, a, b, pivot);
        was_partitioned = already_partitioned;
        let (left_len, right_len) = (mid - a, b - mid);
        let balance_threshold = length / 8;
        if left_len < right_len {
            was_balanced = left_len >= balance_threshold;
            pdq_sort(data, a, mid, limit);
            a = mid + 1;
        } else {
            was_balanced = right_len >= balance_threshold;
            pdq_sort(data, mid + 1, b, limit);
            b = mid;
        }
    }
}

fn pdq_partition<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    pivot: isize,
) -> (isize, bool) {
    data.swap(a, pivot);
    let (mut i, mut j) = (a + 1, b - 1);
    while i <= j && data.less(i, a) {
        i += 1;
    }
    while i <= j && !data.less(j, a) {
        j -= 1;
    }
    if i > j {
        data.swap(j, a);
        return (j, true);
    }
    data.swap(i, j);
    i += 1;
    j -= 1;
    loop {
        while i <= j && data.less(i, a) {
            i += 1;
        }
        while i <= j && !data.less(j, a) {
            j -= 1;
        }
        if i > j {
            break;
        }
        data.swap(i, j);
        i += 1;
        j -= 1;
    }
    data.swap(j, a);
    (j, false)
}

fn pdq_partition_equal<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    pivot: isize,
) -> isize {
    data.swap(a, pivot);
    let (mut i, mut j) = (a + 1, b - 1);
    loop {
        while i <= j && !data.less(a, i) {
            i += 1;
        }
        while i <= j && data.less(a, j) {
            j -= 1;
        }
        if i > j {
            break;
        }
        data.swap(i, j);
        i += 1;
        j -= 1;
    }
    i
}

fn pdq_partial_insertion_sort<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
) -> bool {
    const MAX_STEPS: usize = 5;
    const SHORTEST_SHIFTING: isize = 50;
    let mut i = a + 1;
    for _ in 0..MAX_STEPS {
        while i < b && !data.less(i, i - 1) {
            i += 1;
        }
        if i == b {
            return true;
        }
        if b - a < SHORTEST_SHIFTING {
            return false;
        }
        data.swap(i, i - 1);
        if i - a >= 2 {
            let mut j = i - 1;
            while j >= 1 {
                if !data.less(j, j - 1) {
                    break;
                }
                data.swap(j, j - 1);
                j -= 1;
            }
        }
        if b - i >= 2 {
            let mut j = i + 1;
            while j < b {
                if !data.less(j, j - 1) {
                    break;
                }
                data.swap(j, j - 1);
                j += 1;
            }
        }
    }
    false
}

fn pdq_break_patterns<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    let length = b - a;
    if length >= 8 {
        let mut random = length as u64;
        let modulus = 1u64 << (u64::BITS - (length as u64).leading_zeros());
        let mut idx = a + (length / 4) * 2 - 1;
        while idx <= a + (length / 4) * 2 + 1 {
            random ^= random << 13;
            random ^= random >> 7;
            random ^= random << 17;
            let mut other = (random & (modulus - 1)) as isize;
            if other >= length {
                other -= length;
            }
            data.swap(idx, a + other);
            idx += 1;
        }
    }
}

fn pdq_choose_pivot<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
) -> (isize, PdqHint) {
    const SHORTEST_NINTHER: isize = 50;
    const MAX_SWAPS: usize = 4 * 3;
    let l = b - a;
    let mut swaps = 0;
    let mut i = a + l / 4;
    let mut j = a + l / 4 * 2;
    let mut k = a + l / 4 * 3;
    if l >= 8 {
        if l >= SHORTEST_NINTHER {
            i = pdq_median(data, i - 1, i, i + 1, &mut swaps);
            j = pdq_median(data, j - 1, j, j + 1, &mut swaps);
            k = pdq_median(data, k - 1, k, k + 1, &mut swaps);
        }
        j = pdq_median(data, i, j, k, &mut swaps);
    }
    match swaps {
        0 => (j, PdqHint::Increasing),
        MAX_SWAPS => (j, PdqHint::Decreasing),
        _ => (j, PdqHint::Unknown),
    }
}

fn pdq_order2<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    swaps: &mut usize,
) -> (isize, isize) {
    if data.less(b, a) {
        *swaps += 1;
        return (b, a);
    }
    (a, b)
}

fn pdq_median<F: FnMut(i64, i64) -> bool>(
    data: &mut PdqData<F>,
    a: isize,
    b: isize,
    c: isize,
    swaps: &mut usize,
) -> isize {
    let (a, b) = pdq_order2(data, a, b, swaps);
    let (b, _) = pdq_order2(data, b, c, swaps);
    let (_, b) = pdq_order2(data, a, b, swaps);
    b
}

fn pdq_reverse_range<F: FnMut(i64, i64) -> bool>(data: &mut PdqData<F>, a: isize, b: isize) {
    let (mut i, mut j) = (a, b - 1);
    while i < j {
        data.swap(i, j);
        i += 1;
        j -= 1;
    }
}
