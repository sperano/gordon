use super::*;
use crate::api::model::{BoardColumn, BoardLane};
use crate::fixtures::{app, entry, fixed_key, on_task, summary, task};
use crate::stream::{Event, Status};

fn inbox() -> Inbox {
    Inbox {
        waiting_on_you: vec![summary("1", "a")],
        awaiting_approval: vec![],
        ready_to_merge: vec![],
        review: vec![],
    }
}

#[test]
fn starts_on_the_inbox_reading_it() {
    let (a, fx) = App::new("h".into(), fixed_key);
    assert_eq!(a.screen, Screen::Inbox);
    assert_eq!(fx, vec![Effect::LoadInbox]);
}

#[test]
fn answers_fill_the_lists_and_errors_are_told() {
    let mut a = app();
    a.update(Msg::Inbox(Ok(inbox())));
    assert_eq!(a.inbox.task().map(|t| t.id.as_str()), Some("1"));
    a.update(Msg::Inbox(Err(ApiError::Unavailable("busy".into()))));
    assert_eq!(a.status, "Gordon is unavailable: busy");
    assert_eq!(
        a.inbox.task().map(|t| t.id.as_str()),
        Some("1"),
        "an error keeps what was read"
    );
    a.update(Msg::Projects(Ok(vec!["gordon".into()])));
    assert_eq!(a.board.projects, vec!["gordon"]);
    a.chats.selected = 5;
    a.update(Msg::ChatProjects(Ok(vec!["gordon".into()])));
    assert_eq!((a.chats.projects.len(), a.chats.selected), (1, 1));
}

#[test]
fn a_board_for_another_project_than_shown_is_dropped() {
    let mut a = app();
    let board = Board {
        project: Some("other".into()),
        columns: vec![BoardColumn {
            status: "BACKLOG".into(),
            total: 1,
            tasks: vec![summary("5", "e")],
        }],
        needs_approval: BoardLane {
            total: 0,
            tasks: vec![],
        },
    };
    a.update(Msg::Board(Some("other".into()), Ok(board.clone())));
    assert!(a.board.rows.rows.is_empty());
    a.update(Msg::Board(None, Ok(board)));
    assert_eq!(a.board.rows.task().map(|t| t.id.as_str()), Some("5"));
}

#[test]
fn opening_a_task_reads_it_then_follows_its_stream_after_the_last_entry() {
    let mut a = app();
    a.screen = Screen::Board;
    let fx = a.open_task("151".into());
    assert_eq!(
        fx,
        vec![
            Effect::StopFollow,
            Effect::LoadTask {
                id: "151".into(),
                generation: 1
            }
        ]
    );
    assert_eq!((a.screen, a.back), (Screen::Task, Screen::Board));
    let fx = a.update(Msg::Task(
        1,
        Ok(Some((
            task("151", &["ASK"], vec![entry("7", "comment", "hi", None)]),
            false,
        ))),
    ));
    assert_eq!(
        fx,
        vec![Effect::Follow {
            id: "151".into(),
            cursor: Some("7".into()),
            generation: 1
        }]
    );
}

#[test]
fn answers_for_an_older_page_are_dropped() {
    let mut a = on_task(&["ASK"]);
    a.open_task("152".into());
    let fx = a.update(Msg::Task(
        1,
        Ok(Some((task("151", &["ASK"], vec![]), false))),
    ));
    assert!(fx.is_empty());
    a.update(Msg::Stream(1, Update::Status(Status::Open)));
    a.update(Msg::Task(1, Err(ApiError::Transport("x".into()))));
    let t = a.task.as_ref().unwrap();
    assert_eq!(
        (t.id.as_str(), t.task.is_none(), t.stream.is_none()),
        ("152", true, true)
    );
    assert_eq!(a.status, "");
}

#[test]
fn a_missing_task_or_a_failed_read_is_told() {
    let mut a = app();
    a.open_task("404".into());
    assert!(a.update(Msg::Task(1, Ok(None))).is_empty());
    assert_eq!(a.status, "no task 404");
    assert!(a.task.as_ref().unwrap().gone);
    a.update(Msg::Task(1, Err(ApiError::Transport("refused".into()))));
    assert_eq!(a.status, "cannot reach Gordon: refused");
}

#[test]
fn stream_updates_reach_the_page() {
    let mut a = on_task(&["ASK"]);
    a.update(Msg::Stream(1, Update::Status(Status::Open)));
    a.update(Msg::Stream(
        1,
        Update::Event(Event::Entry(entry("8", "comment", "new", None))),
    ));
    let t = a.task.as_ref().unwrap();
    assert_eq!(t.stream, Some(Status::Open));
    assert_eq!(t.cursor(), Some("8".into()));
}

#[test]
fn leaving_the_task_stops_its_stream() {
    let mut a = on_task(&["ASK"]);
    let fx = a.show(Screen::Inbox);
    assert_eq!(fx, vec![Effect::StopFollow, Effect::LoadInbox]);
    assert!(a.task.is_none());
    assert_eq!(
        a.show(Screen::Board),
        vec![Effect::LoadProjects, Effect::LoadBoard(None)]
    );
    assert_eq!(a.show(Screen::Chats), vec![Effect::LoadChatProjects]);
}

#[test]
fn a_chat_opened_opens_its_task() {
    let mut a = app();
    a.screen = Screen::Chats;
    let fx = a.update(Msg::ChatOpened(Ok("900".into())));
    assert_eq!(
        fx,
        vec![
            Effect::StopFollow,
            Effect::LoadTask {
                id: "900".into(),
                generation: 1
            }
        ]
    );
    assert_eq!(a.back, Screen::Chats);
    a.update(Msg::ChatOpened(Err(ApiError::GraphQL(vec![
        "project not configured".into(),
    ]))));
    assert_eq!(a.status, "project not configured");
}

#[test]
fn refresh_reads_only_the_lists_shown() {
    let mut a = app();
    assert_eq!(a.update(Msg::Refresh), vec![Effect::LoadInbox]);
    a.screen = Screen::Board;
    a.board.project = Some("gordon".into());
    assert_eq!(
        a.update(Msg::Refresh),
        vec![
            Effect::LoadProjects,
            Effect::LoadBoard(Some("gordon".into()))
        ]
    );
    a.screen = Screen::Chats;
    assert!(a.update(Msg::Refresh).is_empty());
    let mut t = on_task(&["ASK"]);
    assert!(t.update(Msg::Refresh).is_empty());
}

fn sending(a: &mut App) {
    let t = a.task.as_mut().unwrap();
    t.open_compose("key-1".into());
    let c = t.compose.as_mut().unwrap();
    c.text = "why?".into();
    c.sending = true;
}

#[test]
fn a_send_received_closes_the_box() {
    let mut a = on_task(&["ASK"]);
    sending(&mut a);
    let receipt = CommandReceipt {
        task: "151".into(),
        command: "ask".into(),
        duplicate: false,
    };
    a.update(Msg::Sent(1, Ok(receipt.clone())));
    assert_eq!(a.task.as_ref().unwrap().compose, None);
    assert_eq!(a.status, "ask sent");
    sending(&mut a);
    a.update(Msg::Sent(
        1,
        Ok(CommandReceipt {
            duplicate: true,
            ..receipt
        }),
    ));
    assert_eq!(a.status, "ask already sent");
}

#[test]
fn a_transient_failure_keeps_the_text_and_the_key_for_the_retry() {
    let mut a = on_task(&["ASK"]);
    sending(&mut a);
    a.update(Msg::Sent(1, Err(ApiError::Transport("reset".into()))));
    let c = a.task.as_ref().unwrap().compose.clone().unwrap();
    assert_eq!(
        (c.text.as_str(), c.key.as_str(), c.sending),
        ("why?", "key-1", false)
    );
    assert_eq!(
        a.status,
        "not sent (cannot reach Gordon: reset): Enter retries"
    );
}

/// After a transient failure, Enter on the same text and mode resends
/// under the same key; an edited text or another mode takes a new key, so
/// the edit is not dropped as the first send's duplicate.
#[test]
fn a_retry_keeps_the_key_only_for_the_text_and_mode_sent() {
    use crossterm::event::{KeyCode, KeyEvent, KeyModifiers};
    fn other_key() -> String {
        "key-2".into()
    }
    let press = |a: &mut App, code| a.key(KeyEvent::new(code, KeyModifiers::NONE));
    let sent_key = |fx: &[Effect]| match fx {
        [
            Effect::Send {
                key, text, mode, ..
            },
        ] => (key.clone(), text.clone(), mode.clone()),
        other => panic!("{other:?}"),
    };
    let failed = ApiError::Transport("reset".into());
    let mut a = on_task(&["ASK", "DO"]);
    press(&mut a, KeyCode::Char('a'));
    a.new_key = other_key;
    press(&mut a, KeyCode::Char('x'));
    let first = sent_key(&press(&mut a, KeyCode::Enter));
    assert_eq!(first, ("key-1".into(), "x".into(), "ASK".into()));
    a.update(Msg::Sent(1, Err(failed.clone())));
    let retry = sent_key(&press(&mut a, KeyCode::Enter));
    assert_eq!(retry, first, "an unchanged retry is the same send");
    a.update(Msg::Sent(1, Err(failed.clone())));
    press(&mut a, KeyCode::Char('y'));
    let edited = sent_key(&press(&mut a, KeyCode::Enter));
    assert_eq!(edited, ("key-2".into(), "xy".into(), "ASK".into()));
    a.update(Msg::Sent(1, Err(failed)));
    // A key other than new_key's, to see the mode change replace it.
    a.task.as_mut().unwrap().compose.as_mut().unwrap().key = "key-3".into();
    press(&mut a, KeyCode::Tab);
    let moded = sent_key(&press(&mut a, KeyCode::Enter));
    assert_eq!(moded, ("key-2".into(), "xy".into(), "DO".into()));
}

#[test]
fn a_refusal_keeps_the_text_with_a_fresh_key() {
    fn other_key() -> String {
        "key-2".into()
    }
    let mut a = on_task(&["ASK"]);
    a.new_key = other_key;
    sending(&mut a);
    a.update(Msg::Sent(
        1,
        Err(ApiError::GraphQL(vec!["bad command: empty text".into()])),
    ));
    let c = a.task.as_ref().unwrap().compose.clone().unwrap();
    assert_eq!((c.text.as_str(), c.key.as_str()), ("why?", "key-2"));
    assert_eq!(c.sent, None, "the next Enter keeps the fresh key");
    assert_eq!(a.status, "refused: bad command: empty text");
}

#[test]
fn a_send_answer_for_an_older_page_or_a_closed_box_is_dropped() {
    let mut a = on_task(&["ASK"]);
    a.update(Msg::Sent(1, Err(ApiError::Transport("x".into()))));
    assert_eq!(a.status, "");
    sending(&mut a);
    a.update(Msg::Sent(9, Err(ApiError::Transport("x".into()))));
    assert!(a.task.as_ref().unwrap().compose.as_ref().unwrap().sending);
}
