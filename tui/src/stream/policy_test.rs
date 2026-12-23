use super::*;

const S: fn(u64) -> Duration = Duration::from_secs;

#[test]
fn failures_double_from_three_to_thirty_seconds() {
    let mut b = Backoff::default();
    let waits: Vec<Duration> = (0..7).map(|_| b.failed(None)).collect();
    assert_eq!(waits, vec![S(3), S(6), S(12), S(24), S(30), S(30), S(30)]);
}

#[test]
fn an_open_stream_or_a_planned_close_resets_the_doubling() {
    let mut b = Backoff::default();
    b.failed(None);
    b.failed(None);
    b.opened();
    assert_eq!(b.failed(None), S(3));
    b.failed(None);
    assert_eq!(b.planned(), INITIAL_DELAY);
    assert_eq!(b.failed(None), S(3));
}

#[test]
fn retry_after_is_a_floor_past_the_cap() {
    let mut b = Backoff::default();
    assert_eq!(b.failed(Some(S(120))), S(120));
    assert_eq!(b.failed(Some(S(1))), S(6));
}

#[test]
fn refusals_stop_or_retry() {
    let mut b = Backoff::default();
    assert_eq!(
        after_refusal(&ApiError::NotFound("no such task".into()), &mut b),
        Next::Stop("the task is gone".into())
    );
    assert_eq!(
        after_refusal(&ApiError::Unauthorized("bad".into()), &mut b),
        Next::Stop("Gordon refused the API token: bad".into())
    );
    let e = ApiError::Http {
        status: 400,
        message: "after must be an event id the stream sent".into(),
    };
    assert_eq!(after_refusal(&e, &mut b), Next::Stop(e.to_string()));
    assert_eq!(
        after_refusal(&ApiError::Unavailable("busy".into()), &mut b),
        Next::Retry(S(3))
    );
    let many = ApiError::TooMany {
        message: String::new(),
        retry_after: Some(S(45)),
    };
    assert_eq!(after_refusal(&many, &mut b), Next::Retry(S(45)));
    let timeout = ApiError::Http {
        status: 408,
        message: String::new(),
    };
    assert_eq!(after_refusal(&timeout, &mut b), Next::Retry(S(12)));
}

#[test]
fn guard_counts_bytes_since_the_last_blank_line() {
    let mut g = EventGuard::default();
    let line = vec![b'x'; MAX_EVENT_BYTES];
    assert!(g.feed(&line));
    assert!(g.feed(b"\n\n"));
    assert!(g.feed(&line));
    assert!(g.feed(b"\r\n\r\n"));
    assert!(g.feed(&line));
    assert!(g.feed(b"\n"));
    assert!(
        !g.feed(b"y"),
        "a second line of the same event passes the bound"
    );
}

#[test]
fn guard_sees_a_blank_line_split_across_chunks() {
    let mut g = EventGuard::default();
    assert!(g.feed(&vec![b'x'; MAX_EVENT_BYTES]));
    assert!(g.feed(b"\n"));
    assert!(g.feed(b"\n"));
    assert!(g.feed(b"y"));
}
