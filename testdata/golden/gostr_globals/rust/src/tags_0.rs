//! Package example.com/gostrglobals/tags, translated by GoPatina from its Go source.

use crate::rt;

pub(crate) static FIXED: std::sync::LazyLock<rt::GoStr> =
    std::sync::LazyLock::new(|| rt::GoStr::slice("日本".as_bytes(), 0, Some(4)));

/// Size measures Fixed.
pub(crate) fn size() -> i64 {
    (*FIXED).len() as i64
}

pub(crate) fn init_vars() {
    std::sync::LazyLock::force(&FIXED);
}
