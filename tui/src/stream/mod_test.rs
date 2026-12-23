use std::sync::{Arc, Mutex};

use serde_json::json;
use wiremock::matchers::{header, header_exists, method, path};
use wiremock::{Mock, MockServer, ResponseTemplate};

use super::*;
use crate::fixtures::{client, sse};

const EVENTS: &str = "/api/tasks/151/events";
const ENTRY: &str = r#"{"id":"5","at":"2026-12-23T10:00:00Z","source":"gordon","kind":"comment","author":"owner","detail":"","ref":"","body":"hi"}"#;
const DRAFT: &str =
    r#"{"key":"ask/s/1","author":"claude","body":"par","at":"2026-12-23T10:00:00Z"}"#;

/// Follows task 151 on s from cursor to its end: every update, and the
/// waits between attempts (none waited for real).
async fn run(s: &MockServer, cursor: Option<&str>) -> (Vec<Update>, Vec<Duration>) {
    let (tx, mut rx) = mpsc::channel(64);
    let waits = Arc::new(Mutex::new(Vec::new()));
    let w = waits.clone();
    let wait = move |d| {
        w.lock().unwrap().push(d);
        std::future::ready(())
    };
    follow_with(
        client(&s.uri()),
        "151".into(),
        cursor.map(str::to_owned),
        tx,
        wait,
    )
    .await;
    let mut got = Vec::new();
    while let Ok(u) = rx.try_recv() {
        got.push(u);
    }
    let waits = waits.lock().unwrap().clone();
    (got, waits)
}

fn gone() -> ResponseTemplate {
    ResponseTemplate::new(404).set_body_json(json!({"error": "no such task"}))
}

fn status(s: Status) -> Update {
    Update::Status(s)
}

fn kinds(got: &[Update]) -> Vec<String> {
    got.iter()
        .map(|u| match u {
            Update::Status(s) => format!("{s:?}"),
            Update::Event(Event::Entry(e)) => format!("entry {}", e.id),
            Update::Event(Event::Draft(d)) => format!("draft {}", d.body),
            Update::Event(e) => format!("{e:?}"),
        })
        .collect()
}

#[tokio::test]
async fn a_planned_close_resumes_after_the_last_event_id() {
    let s = MockServer::start().await;
    Mock::given(path(EVENTS))
        .and(header("last-event-id", "5"))
        .respond_with(gone())
        .expect(1)
        .mount(&s)
        .await;
    let body = format!(
        "retry: 3000\n\nid: 5\nevent: entry\ndata: {ENTRY}\n\nevent: draft\ndata: {DRAFT}\n\n: keepalive\n\nevent: reconnect\ndata: {{}}\n\n"
    );
    Mock::given(method("GET"))
        .and(path(EVENTS))
        .and(header("accept", "text/event-stream"))
        .respond_with(sse(&body))
        .up_to_n_times(1)
        .mount(&s)
        .await;
    let (got, waits) = run(&s, None).await;
    assert_eq!(
        kinds(&got),
        vec![
            "Connecting",
            "Open",
            "entry 5",
            "draft par",
            "Connecting",
            "Stopped(\"the task is gone\")"
        ]
    );
    assert_eq!(waits, vec![policy::INITIAL_DELAY]);
}

#[tokio::test]
async fn the_first_connection_sends_the_cursor_given() {
    let s = MockServer::start().await;
    Mock::given(path(EVENTS))
        .and(header("last-event-id", "41"))
        .respond_with(sse("event: gone\ndata: {}\n\n"))
        .expect(1)
        .mount(&s)
        .await;
    let (got, waits) = run(&s, Some("41")).await;
    assert_eq!(
        got.last(),
        Some(&status(Status::Stopped("the task is gone".into())))
    );
    assert!(waits.is_empty());
}

#[tokio::test]
async fn no_cursor_sends_no_last_event_id() {
    let s = MockServer::start().await;
    Mock::given(path(EVENTS))
        .and(header_exists("last-event-id"))
        .respond_with(ResponseTemplate::new(500))
        .mount(&s)
        .await;
    Mock::given(path(EVENTS))
        .respond_with(sse("event: gone\ndata: {}\n\n"))
        .mount(&s)
        .await;
    let (got, _) = run(&s, None).await;
    assert_eq!(
        kinds(&got),
        vec!["Connecting", "Open", "Stopped(\"the task is gone\")"]
    );
}

#[tokio::test]
async fn a_stream_closed_unannounced_retries_and_a_bad_token_stops() {
    let s = MockServer::start().await;
    Mock::given(path(EVENTS))
        .respond_with(sse(&format!("id: 5\nevent: entry\ndata: {ENTRY}\n\n")))
        .up_to_n_times(1)
        .mount(&s)
        .await;
    let refused = ResponseTemplate::new(401)
        .set_body_json(json!({"error": "missing, invalid, expired or revoked API token"}));
    Mock::given(path(EVENTS))
        .respond_with(refused)
        .mount(&s)
        .await;
    let (got, waits) = run(&s, None).await;
    assert_eq!(
        got[3],
        status(Status::Retrying {
            wait: policy::INITIAL_DELAY,
            reason: "the stream closed".into()
        })
    );
    assert_eq!(
        got.last(),
        Some(&status(Status::Stopped(
            "Gordon refused the API token: missing, invalid, expired or revoked API token".into()
        )))
    );
    assert_eq!(waits, vec![policy::INITIAL_DELAY]);
}

#[tokio::test]
async fn unavailable_doubles_the_wait_and_retry_after_is_honoured() {
    let s = MockServer::start().await;
    let busy = ResponseTemplate::new(503).set_body_json(json!({"error": "busy"}));
    Mock::given(path(EVENTS))
        .respond_with(busy)
        .up_to_n_times(2)
        .mount(&s)
        .await;
    let many = ResponseTemplate::new(429)
        .insert_header("retry-after", "90")
        .set_body_json(json!({"error": "retry later"}));
    Mock::given(path(EVENTS))
        .respond_with(many)
        .up_to_n_times(1)
        .mount(&s)
        .await;
    Mock::given(path(EVENTS))
        .respond_with(gone())
        .mount(&s)
        .await;
    let (got, waits) = run(&s, None).await;
    assert_eq!(
        waits,
        vec![
            Duration::from_secs(3),
            Duration::from_secs(6),
            Duration::from_secs(90)
        ]
    );
    assert_eq!(
        got[1],
        status(Status::Retrying {
            wait: Duration::from_secs(3),
            reason: "Gordon is unavailable: busy".into()
        })
    );
}

/// An unreadable event stops the stream rather than reconnecting past
/// it: a resume after its id would never deliver it.
#[tokio::test]
async fn unknown_events_are_skipped_and_an_unreadable_one_stops() {
    let s = MockServer::start().await;
    let body = "event: hologram\ndata: {}\n\nid: 6\nevent: entry\ndata: {\n\n";
    Mock::given(path(EVENTS))
        .respond_with(sse(body))
        .expect(1)
        .mount(&s)
        .await;
    let (got, waits) = run(&s, None).await;
    assert_eq!(got.len(), 3, "{got:?}");
    assert_eq!(got[..2], [status(Status::Connecting), status(Status::Open)]);
    assert!(
        matches!(&got[2], Update::Status(Status::Stopped(why)) if why.starts_with("unreadable entry event: ")),
        "{got:?}"
    );
    assert!(waits.is_empty(), "{waits:?}");
}

#[tokio::test]
async fn an_event_past_the_bound_ends_the_connection() {
    let s = MockServer::start().await;
    let body = format!(
        "event: entry\ndata: {}\n\n",
        "x".repeat(policy::MAX_EVENT_BYTES)
    );
    Mock::given(path(EVENTS))
        .respond_with(sse(&body))
        .up_to_n_times(1)
        .mount(&s)
        .await;
    Mock::given(path(EVENTS))
        .respond_with(gone())
        .mount(&s)
        .await;
    let (got, _) = run(&s, None).await;
    let want = format!("an event larger than {} bytes", policy::MAX_EVENT_BYTES);
    assert!(
        matches!(&got[2], Update::Status(Status::Retrying { reason, .. }) if reason.contains(&want)),
        "{:?}",
        got[2]
    );
}

#[tokio::test]
async fn follow_ends_once_its_reader_is_gone() {
    let s = MockServer::start().await;
    Mock::given(path(EVENTS))
        .respond_with(sse(&format!("id: 5\nevent: entry\ndata: {ENTRY}\n\n")))
        .mount(&s)
        .await;
    let (tx, rx) = mpsc::channel(1);
    drop(rx);
    let wait = |_| -> std::future::Ready<()> { panic!("no reconnection without a reader") };
    follow_with(client(&s.uri()), "151".into(), None, tx, wait).await;
}
