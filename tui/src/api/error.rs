//! The API's refusals, typed from the token listener's `{"error"}` bodies
//! and GraphQL's `errors` (internal/webapi and internal/graph in Gordon).

use std::time::Duration;

/// What went wrong talking to Gordon.
#[derive(Debug, Clone, thiserror::Error, PartialEq, Eq)]
pub enum ApiError {
    /// 401: the token is missing, malformed, unknown, expired or revoked.
    #[error("Gordon refused the API token: {0}")]
    Unauthorized(String),
    /// 403: the request looked like a browser's, or another refusal.
    #[error("Gordon refused the request: {0}")]
    Forbidden(String),
    /// 404: no such route or task.
    #[error("not found: {0}")]
    NotFound(String),
    /// 429: too many failed authentications from this client.
    #[error("Gordon asks to retry later: {message}")]
    TooMany {
        message: String,
        retry_after: Option<Duration>,
    },
    /// 503: Gordon is busy or its database is unavailable.
    #[error("Gordon is unavailable: {0}")]
    Unavailable(String),
    /// Any other HTTP status.
    #[error("Gordon answered {status}: {message}")]
    Http { status: u16, message: String },
    /// The GraphQL answer carried errors.
    #[error("{}", .0.join("; "))]
    GraphQL(Vec<String>),
    /// No answer: the server could not be reached, or the answer broke off.
    #[error("cannot reach Gordon: {0}")]
    Transport(String),
    /// An answer this client cannot read.
    #[error("unreadable answer from Gordon: {0}")]
    Decode(String),
    /// An answer larger than this client reads.
    #[error("answer from Gordon larger than {0} bytes")]
    TooLarge(usize),
}

impl ApiError {
    /// Whether retrying the same request may succeed.
    pub fn is_transient(&self) -> bool {
        matches!(
            self,
            Self::TooMany { .. } | Self::Unavailable(_) | Self::Transport(_)
        ) || matches!(self, Self::Http { status, .. } if *status == REQUEST_TIMEOUT || *status >= SERVER_ERROR)
    }
}

/// HTTP 408, which a retry may lift.
pub const REQUEST_TIMEOUT: u16 = 408;
/// The first server error status.
pub const SERVER_ERROR: u16 = 500;

const UNAUTHORIZED: u16 = 401;
const FORBIDDEN: u16 = 403;
const NOT_FOUND: u16 = 404;
const TOO_MANY: u16 = 429;
const UNAVAILABLE: u16 = 503;

/// Reads a refusal: the status, its `{"error"}` body (the status's
/// reason when the body has none) and the `Retry-After` header.
pub fn refusal(status: u16, body: &[u8], retry_after: Option<&str>) -> ApiError {
    let message = error_message(body).unwrap_or_else(|| reason(status));
    match status {
        UNAUTHORIZED => ApiError::Unauthorized(message),
        FORBIDDEN => ApiError::Forbidden(message),
        NOT_FOUND => ApiError::NotFound(message),
        TOO_MANY => ApiError::TooMany {
            message,
            retry_after: retry_after.and_then(parse_retry_after),
        },
        UNAVAILABLE => ApiError::Unavailable(message),
        _ => ApiError::Http { status, message },
    }
}

/// The `error` of a `{"error": "..."}` body.
fn error_message(body: &[u8]) -> Option<String> {
    #[derive(serde::Deserialize)]
    struct Body {
        error: String,
    }
    serde_json::from_slice::<Body>(body)
        .ok()
        .map(|b| b.error)
        .filter(|m| !m.is_empty())
}

fn reason(status: u16) -> String {
    reqwest::StatusCode::from_u16(status)
        .ok()
        .and_then(|s| s.canonical_reason())
        .unwrap_or("unexpected status")
        .to_string()
}

/// A `Retry-After` in seconds; Gordon never sends an HTTP date.
pub fn parse_retry_after(v: &str) -> Option<Duration> {
    v.trim().parse::<u64>().ok().map(Duration::from_secs)
}

#[cfg(test)]
#[path = "error_test.rs"]
mod tests;
