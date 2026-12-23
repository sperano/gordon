use std::time::Duration;

use serde_json::json;
use wiremock::matchers::{body_partial_json, path};
use wiremock::{Mock, MockServer};

use super::*;
use crate::api::model::CommandReceipt;
use crate::fixtures::{client, data, sse};
use crate::stream::{Status, Update};

/// A stream answer that would hold the connection far past any test.
const HELD: Duration = Duration::from_secs(3600);

fn exec(s: &MockServer) -> (Executor, mpsc::Receiver<Msg>) {
    let (tx, rx) = mpsc::channel(16);
    (Executor::new(client(&s.uri()), tx), rx)
}

#[tokio::test]
async fn reads_answer_their_message() {
    let s = MockServer::start().await;
    Mock::given(body_partial_json(
        json!({"query": "query Projects { projects }"}),
    ))
    .respond_with(data(&json!({"projects": ["gordon"]})))
    .mount(&s)
    .await;
    Mock::given(body_partial_json(
        json!({"query": "query ChatProjects { chatProjects }"}),
    ))
    .respond_with(data(&json!({"chatProjects": ["puckdb"]})))
    .mount(&s)
    .await;
    let (mut e, mut rx) = exec(&s);
    e.run(vec![Effect::LoadProjects]);
    assert!(matches!(rx.recv().await, Some(Msg::Projects(Ok(p))) if p == vec!["gordon"]));
    e.run(vec![Effect::LoadChatProjects]);
    assert!(matches!(rx.recv().await, Some(Msg::ChatProjects(Ok(p))) if p == vec!["puckdb"]));
}

#[tokio::test]
async fn a_board_answer_names_its_project() {
    let s = MockServer::start().await;
    let board = json!({"board": {"project": "gordon", "columns": [], "needsApproval": {"total": 0, "tasks": []}}});
    Mock::given(body_partial_json(
        json!({"variables": {"project": "gordon"}}),
    ))
    .respond_with(data(&board))
    .mount(&s)
    .await;
    let (mut e, mut rx) = exec(&s);
    e.run(vec![Effect::LoadBoard(Some("gordon".into()))]);
    assert!(matches!(rx.recv().await, Some(Msg::Board(Some(p), Ok(_))) if p == "gordon"));
}

#[tokio::test]
async fn chats_open_by_their_kind() {
    let s = MockServer::start().await;
    Mock::given(body_partial_json(
        json!({"query": "query GlobalChat { globalChat { id } }"}),
    ))
    .respond_with(data(&json!({"globalChat": {"id": "900"}})))
    .mount(&s)
    .await;
    let chat = json!({"openProjectChat": {"id": "901", "project": "gordon", "session": "ask-gordon", "variant": "claude-opus"}});
    Mock::given(body_partial_json(
        json!({"variables": {"project": "gordon"}}),
    ))
    .respond_with(data(&chat))
    .mount(&s)
    .await;
    let (mut e, mut rx) = exec(&s);
    e.run(vec![Effect::OpenChat(Chat::Global)]);
    assert!(matches!(rx.recv().await, Some(Msg::ChatOpened(Ok(id))) if id == "900"));
    e.run(vec![Effect::OpenChat(Chat::Project("gordon".into()))]);
    assert!(matches!(rx.recv().await, Some(Msg::ChatOpened(Ok(id))) if id == "901"));
}

#[tokio::test]
async fn send_stores_the_message_under_its_key() {
    let s = MockServer::start().await;
    let vars = json!({"variables": {"id": "151", "key": "k-1", "mode": "ASK", "text": "why?"}});
    let receipt = json!({"sendMessage": {"task": "151", "command": "ask", "duplicate": false}});
    Mock::given(body_partial_json(vars))
        .respond_with(data(&receipt))
        .expect(1)
        .mount(&s)
        .await;
    let (mut e, mut rx) = exec(&s);
    e.run(vec![Effect::Send {
        generation: 4,
        id: "151".into(),
        key: "k-1".into(),
        mode: "ASK".into(),
        text: "why?".into(),
    }]);
    let want = CommandReceipt {
        task: "151".into(),
        command: "ask".into(),
        duplicate: false,
    };
    assert!(matches!(rx.recv().await, Some(Msg::Sent(4, Ok(r))) if r == want));
}

#[tokio::test]
async fn followed_updates_carry_the_pages_generation() {
    let s = MockServer::start().await;
    Mock::given(path("/api/tasks/151/events"))
        .respond_with(sse("event: gone\ndata: {}\n\n"))
        .mount(&s)
        .await;
    let (mut e, mut rx) = exec(&s);
    e.run(vec![Effect::Follow {
        id: "151".into(),
        cursor: None,
        generation: 3,
    }]);
    let mut got = Vec::new();
    while let Some(Msg::Stream(g, u)) = rx.recv().await {
        got.push((g, u.clone()));
        if matches!(u, Update::Status(Status::Stopped(_))) {
            break;
        }
    }
    assert_eq!(
        got,
        vec![
            (3, Update::Status(Status::Connecting)),
            (3, Update::Status(Status::Open)),
            (
                3,
                Update::Status(Status::Stopped("the task is gone".into()))
            )
        ]
    );
}

/// How long an aborted stream may take to let its channel go: a missing
/// abort fails the test here instead of hanging on the held answer.
const ABORT_BOUND: Duration = Duration::from_secs(5);

/// A stream stopped (or replaced) is aborted: once the executor is gone,
/// nothing holds the channel open, so recv ends instead of waiting for
/// the held answer.
#[tokio::test]
async fn stop_follow_and_a_new_follow_abort_the_stream_followed() {
    let s = MockServer::start().await;
    Mock::given(path("/api/tasks/1/events"))
        .respond_with(sse("").set_delay(HELD))
        .mount(&s)
        .await;
    let (mut e, mut rx) = exec(&s);
    e.run(vec![Effect::Follow {
        id: "1".into(),
        cursor: None,
        generation: 1,
    }]);
    assert!(matches!(
        rx.recv().await,
        Some(Msg::Stream(1, Update::Status(Status::Connecting)))
    ));
    e.run(vec![Effect::Follow {
        id: "1".into(),
        cursor: None,
        generation: 2,
    }]);
    assert!(matches!(
        rx.recv().await,
        Some(Msg::Stream(2, Update::Status(Status::Connecting)))
    ));
    e.run(vec![Effect::StopFollow]);
    assert!(e.follow.is_none());
    drop(e);
    let closed = tokio::time::timeout(ABORT_BOUND, rx.recv()).await;
    assert!(
        matches!(closed, Ok(None)),
        "the replaced stream was not aborted"
    );
}
