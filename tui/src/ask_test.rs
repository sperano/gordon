use serde_json::json;
use wiremock::matchers::{body_partial_json, header, path};
use wiremock::{Mock, MockServer, ResponseTemplate};

use super::*;
use crate::api::model::Draft;
use crate::fixtures::{client, data, entry, sse, task_json};

const MESSAGE_KEY: &str = "command/task/151/web-k";

fn watcher() -> Watcher {
    Watcher::new("151", "k")
}

fn draft(key: &str, body: &str) -> Update {
    Update::Event(Event::Draft(Draft {
        key: key.into(),
        author: "claude".into(),
        body: body.into(),
        at: String::new(),
    }))
}

fn ev(kind: &str, body: &str, key: &str) -> Update {
    Update::Event(Event::Entry(entry("9", kind, body, Some(key))))
}

fn print(s: &str) -> Step {
    Step::Print(s.into())
}

#[test]
fn drafts_print_only_once_the_message_is_recorded() {
    let mut w = watcher();
    assert!(w.on(draft("ask/s/0", "an older ask's reply")).is_empty());
    assert!(w.on(ev("owner_message", "why?", MESSAGE_KEY)).is_empty());
    assert_eq!(w.on(draft("ask/s/1", "Par")), vec![print("Par")]);
    assert_eq!(w.on(draft("ask/s/1", "Partial")), vec![print("tial")]);
    assert!(
        w.on(draft("ask/s/1", "Partial")).is_empty(),
        "a body sent again prints nothing"
    );
    assert!(
        w.on(draft("ask/s/2", "another ask")).is_empty(),
        "the reply followed is the first"
    );
    assert_eq!(
        w.on(ev("agent_reply", "Partially.", "ask/s/1")),
        vec![print("ly."), Step::Answered]
    );
}

#[test]
fn a_rewritten_draft_prints_whole_on_a_new_line() {
    let mut w = watcher();
    w.on(ev("owner_message", "why?", MESSAGE_KEY));
    w.on(draft("ask/s/1", "Hello wrld"));
    assert_eq!(
        w.on(draft("ask/s/1", "Hello world")),
        vec![print("\nHello world")]
    );
}

#[test]
fn a_reply_without_drafts_prints_whole() {
    let mut w = watcher();
    w.on(ev("owner_message", "why?", MESSAGE_KEY));
    assert!(
        w.on(ev("comment", "a comment", "ask/s/1")).is_empty(),
        "only a reply ends it"
    );
    assert!(w.on(ev("agent_reply", "Not ours.", "other/1")).is_empty());
    assert_eq!(
        w.on(ev("agent_reply", "Because.", "ask/s/1")),
        vec![print("Because."), Step::Answered]
    );
}

#[test]
fn a_refusal_or_a_stopped_stream_fails() {
    let mut w = watcher();
    let refused = ev(
        "notice",
        " the project has no ask lane \n",
        &format!("{MESSAGE_KEY}/refused"),
    );
    assert_eq!(
        w.on(refused),
        vec![Step::Failed(AskError::Refused(
            "the project has no ask lane".into()
        ))]
    );
    let stopped = Update::Status(Status::Stopped("the task is gone".into()));
    assert_eq!(
        w.on(stopped),
        vec![Step::Failed(AskError::Stopped("the task is gone".into()))]
    );
    assert!(w.on(Update::Status(Status::Open)).is_empty());
}

const EVENTS: &str = "/api/tasks/151/events";

/// s answers task 151 (modes) and stores its asks.
async fn serve_task(s: &MockServer, modes: &[&str]) {
    let receipt = json!({"sendMessage": {"task": "151", "command": "ask", "duplicate": false}});
    let send = json!({"variables": {"id": "151", "key": "k", "mode": "ASK", "text": "why?"}});
    Mock::given(body_partial_json(send))
        .respond_with(data(&receipt))
        .mount(s)
        .await;
    let task = task_json("151", modes, &[("7", "hi")], None);
    Mock::given(body_partial_json(json!({"variables": {"id": "151"}})))
        .respond_with(data(&json!({"task": task})))
        .mount(s)
        .await;
}

fn entry_event(id: &str, kind: &str, body: &str, key: &str) -> String {
    let e = json!({"id": id, "at": "2026-12-23T10:00:00Z", "source": "gordon", "kind": kind, "author": "claude",
        "detail": "", "ref": "", "body": body, "key": key});
    format!("id: {id}\nevent: entry\ndata: {e}\n\n")
}

fn draft_event(body: &str) -> String {
    let d =
        json!({"key": "ask/s/1", "author": "claude", "body": body, "at": "2026-12-23T10:00:00Z"});
    format!("event: draft\ndata: {d}\n\n")
}

async fn run(s: &MockServer, target: Target, timeout: Duration) -> (Result<(), AskError>, String) {
    let mut out = Vec::new();
    let r = ask_with_key(&client(&s.uri()), target, "why?", timeout, &mut out, "k").await;
    (r, String::from_utf8(out).unwrap())
}

#[tokio::test]
async fn ask_prints_the_reply_as_it_streams() {
    let s = MockServer::start().await;
    serve_task(&s, &["DO", "ASK"]).await;
    let body = [
        entry_event("8", "owner_message", "why?", MESSAGE_KEY),
        draft_event("Be"),
        draft_event("Because"),
        entry_event("9", "agent_reply", "Because it can.", "ask/s/1"),
    ]
    .concat();
    Mock::given(path(EVENTS))
        .and(header("last-event-id", "7"))
        .respond_with(sse(&body))
        .expect(1)
        .mount(&s)
        .await;
    let (r, out) = run(&s, Target::Task("151".into()), DEFAULT_TIMEOUT).await;
    assert_eq!(r, Ok(()));
    assert_eq!(out, "Because it can.\n");
}

#[tokio::test]
async fn ask_names_gordons_refusal() {
    let s = MockServer::start().await;
    serve_task(&s, &["ASK"]).await;
    let body = entry_event(
        "8",
        "notice",
        "The ask lane is off.",
        &format!("{MESSAGE_KEY}/refused"),
    );
    Mock::given(path(EVENTS))
        .respond_with(sse(&body))
        .mount(&s)
        .await;
    let (r, out) = run(&s, Target::Task("151".into()), DEFAULT_TIMEOUT).await;
    assert_eq!(r, Err(AskError::Refused("The ask lane is off.".into())));
    assert_eq!(out, "");
}

#[tokio::test]
async fn ask_refuses_a_task_that_takes_none_or_does_not_exist() {
    let s = MockServer::start().await;
    serve_task(&s, &["DO", "NOTE"]).await;
    let (r, _) = run(&s, Target::Task("151".into()), DEFAULT_TIMEOUT).await;
    assert_eq!(
        r,
        Err(AskError::NoAsk {
            task: "151".into(),
            modes: "do, note".into()
        })
    );
    let s = MockServer::start().await;
    serve_task(&s, &[]).await;
    let (r, _) = run(&s, Target::Task("151".into()), DEFAULT_TIMEOUT).await;
    assert_eq!(
        r,
        Err(AskError::NoAsk {
            task: "151".into(),
            modes: "nothing".into()
        })
    );
    let s = MockServer::start().await;
    Mock::given(path("/api/graphql"))
        .respond_with(data(&json!({"task": null})))
        .mount(&s)
        .await;
    let (r, _) = run(&s, Target::Task("404".into()), DEFAULT_TIMEOUT).await;
    assert_eq!(r, Err(AskError::NoTask("404".into())));
}

#[tokio::test]
async fn ask_of_a_chat_asks_its_task_and_a_stream_gone_fails() {
    let s = MockServer::start().await;
    serve_task(&s, &["ASK"]).await;
    let chat = json!({"openProjectChat": {"id": "151", "project": "gordon", "session": "ask-gordon", "variant": "claude-opus"}});
    Mock::given(body_partial_json(
        json!({"variables": {"project": "gordon"}}),
    ))
    .respond_with(data(&chat))
    .expect(1)
    .mount(&s)
    .await;
    Mock::given(body_partial_json(
        json!({"query": "query GlobalChat { globalChat { id } }"}),
    ))
    .respond_with(data(&json!({"globalChat": {"id": "151"}})))
    .expect(1)
    .mount(&s)
    .await;
    Mock::given(path(EVENTS))
        .respond_with(ResponseTemplate::new(404).set_body_json(json!({"error": "no such task"})))
        .mount(&s)
        .await;
    let (r, _) = run(
        &s,
        Target::Chat(Chat::Project("gordon".into())),
        DEFAULT_TIMEOUT,
    )
    .await;
    assert_eq!(r, Err(AskError::Stopped("the task is gone".into())));
    let (r, _) = run(&s, Target::Chat(Chat::Global), DEFAULT_TIMEOUT).await;
    assert_eq!(r, Err(AskError::Stopped("the task is gone".into())));
}

/// A zero timeout elapses at the first wait for the stream: the reads and
/// the send before it still ran.
#[tokio::test]
async fn ask_gives_up_after_its_timeout() {
    let s = MockServer::start().await;
    serve_task(&s, &["ASK"]).await;
    Mock::given(path(EVENTS))
        .respond_with(sse("").set_delay(Duration::from_secs(3600)))
        .mount(&s)
        .await;
    let (r, _) = run(&s, Target::Task("151".into()), Duration::ZERO).await;
    assert_eq!(r, Err(AskError::Timeout(0)));
}

struct Broken;

impl Write for Broken {
    fn write(&mut self, _: &[u8]) -> std::io::Result<usize> {
        Err(std::io::Error::from(std::io::ErrorKind::BrokenPipe))
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

#[test]
fn a_reply_that_cannot_be_written_fails() {
    let mut w = watcher();
    w.on(ev("owner_message", "why?", MESSAGE_KEY));
    let r = decide(&mut w, draft("ask/s/1", "Hi"), &mut Broken);
    assert_eq!(r, Some(Err(AskError::Output("broken pipe".into()))));
}

#[test]
fn a_reply_reaches_the_terminal_without_its_control_characters() {
    let mut w = watcher();
    w.on(ev("owner_message", "why?", MESSAGE_KEY));
    let mut out = Vec::new();
    let body = "Hi\x1b]52;c;ZXZpbA==\x07 there\x1b[2J\u{9b}0m\n\tok";
    assert_eq!(decide(&mut w, draft("ask/s/1", body), &mut out), None);
    assert_eq!(
        String::from_utf8(out).unwrap(),
        "Hi]52;c;ZXZpbA== there[2J0m\n\tok"
    );
}

/// The guard aborts the task it holds when dropped, as a timeout drops
/// watch: the task's sender goes, so recv ends.
#[tokio::test]
async fn abort_on_drop_ends_the_task_it_holds() {
    const BOUND: Duration = Duration::from_secs(5);
    let (tx, mut rx) = mpsc::channel::<()>(1);
    let guard = AbortOnDrop(tokio::spawn(async move {
        let _tx = tx;
        std::future::pending::<()>().await;
    }));
    drop(guard);
    assert_eq!(tokio::time::timeout(BOUND, rx.recv()).await, Ok(None));
}

#[test]
fn ask_errors_read_as_the_cli_prints_them() {
    let cases = [
        (AskError::NoTask("151".into()), "no task 151"),
        (
            AskError::NoAsk {
                task: "151".into(),
                modes: "do, note".into(),
            },
            "task 151 takes no ask (it takes: do, note)",
        ),
        (
            AskError::Refused("The ask lane is off.".into()),
            "Gordon refused the ask: The ask lane is off.",
        ),
        (
            AskError::Stopped("the task is gone".into()),
            "the stream ended before the reply: the task is gone",
        ),
        (AskError::Timeout(600), "no reply within 600 s"),
        (
            AskError::Output("broken pipe".into()),
            "cannot write the reply: broken pipe",
        ),
        (
            AskError::Api(ApiError::Transport("reset".into())),
            "cannot reach Gordon: reset",
        ),
    ];
    for (e, want) in cases {
        assert_eq!(e.to_string(), want);
    }
}
