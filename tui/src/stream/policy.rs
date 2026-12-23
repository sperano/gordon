//! When the task stream reconnects: the web app's policy
//! (web/src/lib/taskstream.ts in Gordon).

use std::time::Duration;

use crate::api::ApiError;

/// The first wait after a failure, and the wait after a planned close:
/// the `retry` Gordon asks for (`RetryMillis`).
pub const INITIAL_DELAY: Duration = Duration::from_secs(3);
/// The longest wait between two failed attempts (but a 429's
/// `Retry-After`, honoured whatever its length).
pub const MAX_DELAY: Duration = Duration::from_secs(30);
/// The largest event (or run of lines without a blank one) read: a
/// longer one ends the stream, which a reconnection would read again.
pub const MAX_EVENT_BYTES: usize = 4 << 20;

/// What to do after an attempt ended.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Next {
    /// Reconnect after the wait.
    Retry(Duration),
    /// Stop for good, saying why.
    Stop(String),
}

/// Consecutive failures, for the doubling wait.
#[derive(Debug, Default)]
pub struct Backoff {
    failures: u32,
}

impl Backoff {
    /// A stream opened: the next failure waits `INITIAL_DELAY` again.
    pub fn opened(&mut self) {
        self.failures = 0;
    }

    /// The wait after a planned close (event reconnect).
    pub fn planned(&mut self) -> Duration {
        self.failures = 0;
        INITIAL_DELAY
    }

    /// The wait after one more failure: 3, 6, 12, 24, then 30 s, or
    /// at least floor (a 429's `Retry-After`).
    pub fn failed(&mut self, floor: Option<Duration>) -> Duration {
        let doubled = INITIAL_DELAY.saturating_mul(1 << self.failures.min(MAX_DOUBLINGS));
        self.failures = self.failures.saturating_add(1);
        let wait = doubled.min(MAX_DELAY);
        floor.map_or(wait, |f| wait.max(f))
    }
}

/// More doublings than it takes to pass `MAX_DELAY`: keeps the shift small.
const MAX_DOUBLINGS: u32 = 8;

/// What a refused connection means: a task gone or a refusal no retry
/// lifts stops; a timeout, a 429 and a server error retry.
pub fn after_refusal(e: &ApiError, backoff: &mut Backoff) -> Next {
    match e {
        ApiError::NotFound(_) => Next::Stop("the task is gone".into()),
        ApiError::TooMany { retry_after, .. } => Next::Retry(backoff.failed(*retry_after)),
        e if e.is_transient() => Next::Retry(backoff.failed(None)),
        e => Next::Stop(e.to_string()),
    }
}

/// Counts the bytes since the last blank line of an event stream, so an
/// event that never ends cannot fill memory.
#[derive(Debug, Default)]
pub struct EventGuard {
    since_blank: usize,
    at_line_start: bool,
}

impl EventGuard {
    /// Feeds chunk; false once an event passed `MAX_EVENT_BYTES`.
    pub fn feed(&mut self, chunk: &[u8]) -> bool {
        for &b in chunk {
            match b {
                b'\n' if self.at_line_start => self.since_blank = 0,
                b'\n' => self.at_line_start = true,
                b'\r' => {}
                _ => {
                    self.at_line_start = false;
                    self.since_blank += 1;
                }
            }
            if self.since_blank > MAX_EVENT_BYTES {
                return false;
            }
        }
        true
    }
}

#[cfg(test)]
#[path = "policy_test.rs"]
mod tests;
