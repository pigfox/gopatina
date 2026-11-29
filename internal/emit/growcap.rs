const MALLOC_HEADER_SIZE: usize = 8;
// PtrSize * PtrBits on the 64-bit targets patina mode builds for.
const MIN_SIZE_FOR_MALLOC_HEADER: usize = 8 * 64;

/// Go's roundupsize: the bytes an allocation of size takes, its size class
/// for a small object (a pointerful one above 512 bytes counting its malloc
/// header), whole pages for a large one.
fn roundupsize(size: usize, noscan: bool) -> usize {
    let mut req = size;
    if req <= MAX_SMALL_SIZE - MALLOC_HEADER_SIZE {
        if !noscan && req > MIN_SIZE_FOR_MALLOC_HEADER {
            req += MALLOC_HEADER_SIZE;
        }
        let class = if req <= SMALL_SIZE_MAX - 8 {
            SIZE_TO_SIZE_CLASS8[req.div_ceil(SMALL_SIZE_DIV)]
        } else {
            SIZE_TO_SIZE_CLASS128[(req - SMALL_SIZE_MAX).div_ceil(LARGE_SIZE_DIV)]
        };
        return SIZE_CLASS_TO_SIZE[class as usize] as usize - (req - size);
    }
    let page = 1 << PAGE_SHIFT;
    match req.checked_add(page - 1) {
        Some(r) => r & !(page - 1),
        None => size,
    }
}

/// Go's nextslicecap: the capacity append asks for before rounding, double
/// below 256 elements, then a quarter more plus 192 at a time.
fn nextslicecap(new_len: usize, old_cap: usize) -> usize {
    let mut newcap = old_cap;
    let doublecap = newcap + newcap;
    if new_len > doublecap {
        return new_len;
    }
    const THRESHOLD: usize = 256;
    if old_cap < THRESHOLD {
        return doublecap;
    }
    loop {
        newcap += (newcap + 3 * THRESHOLD) >> 2;
        if newcap >= new_len {
            return newcap;
        }
    }
}

/// The capacity Go's append gives a slice of capacity old_cap grown to
/// new_len elements of size bytes (noscan: holding no pointers), as Go's
/// growslice computes it for a heap slice (RFC 0021, decision 2).
pub fn grow_cap(old_cap: usize, new_len: usize, size: usize, noscan: bool) -> usize {
    if size == 0 {
        return new_len;
    }
    let newcap = nextslicecap(new_len, old_cap);
    roundupsize(newcap * size, noscan) / size
}
