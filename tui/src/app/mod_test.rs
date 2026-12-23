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

/// A page already read whose reload finds no task drops the task read
/// before and its reply box, so the page says it is gone; a later read
/// that finds it shows it again.
#[test]
fn a_task_gone_on_reload_drops_its_page_until_found_again() {
    let mut a = on_task(&["ASK"]);
    a.task.as_mut().unwrap().open_compose("key-1".into());
    assert!(a.update(Msg::Task(1, Ok(None))).is_empty());
    let t = a.task.as_ref().unwrap();
    assert_eq!(
        (t.gone, t.task.is_none(), t.compose.is_none(), t.header()),
        (true, true, true, None)
    );
    assert_eq!(a.status, "no task 151");
    a.update(Msg::Task(
        1,
        Ok(Some((task("151", &["ASK"], vec![]), false))),
    ));
    let t = a.task.as_ref().unwrap();
    assert_eq!((t.gone, t.gordon_id()), (false, Some("151")));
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

/// After a transient failure, Enter on a text and mode already sent
/// resends under that send's key, however many edits came between; any
/// other text or mode takes a new key, so the edit is not dropped as an
/// earlier send's duplicate.
#[test]
fn a_retry_keeps_the_key_of_the_text_and_mode_sent() {
    use crossterm::event::{KeyCode, KeyEvent, KeyModifiers};
    use std::sync::atomic::{AtomicUsize, Ordering};
    static NEXT: AtomicUsize = AtomicUsize::new(2);
    fn counted_key() -> String {
        format!("key-{}", NEXT.fetch_add(1, Ordering::Relaxed))
    }
    let press = |a: &mut App, code| a.key(KeyEvent::new(code, KeyModifiers::NONE));
    let send_failing = |a: &mut App| {
        let fx = press(a, KeyCode::Enter);
        a.update(Msg::Sent(1, Err(ApiError::Transport("reset".into()))));
        match &fx[..] {
            [
                Effect::Send {
                    key, text, mode, ..
                },
            ] => (key.clone(), text.clone(), mode.clone()),
            other => panic!("{other:?}"),
        }
    };
    let sent = |k: &str, t: &str, m: &str| (k.to_string(), t.to_string(), m.to_string());
    let mut a = on_task(&["ASK", "DO"]);
    press(&mut a, KeyCode::Char('a'));
    a.new_key = counted_key;
    press(&mut a, KeyCode::Char('x'));
    assert_eq!(send_failing(&mut a), sent("key-1", "x", "ASK"));
    assert_eq!(
        send_failing(&mut a),
        sent("key-1", "x", "ASK"),
        "an unchanged retry is the same send"
    );
    press(&mut a, KeyCode::Char('y'));
    assert_eq!(send_failing(&mut a), sent("key-2", "xy", "ASK"));
    press(&mut a, KeyCode::Backspace);
    assert_eq!(
        send_failing(&mut a),
        sent("key-1", "x", "ASK"),
        "the text sent first, back after an edit, is still the first send"
    );
    press(&mut a, KeyCode::Tab);
    assert_eq!(send_failing(&mut a), sent("key-3", "x", "DO"));
    press(&mut a, KeyCode::Char('y'));
    press(&mut a, KeyCode::Tab);
    assert_eq!(send_failing(&mut a), sent("key-2", "xy", "ASK"));
}

/// A refusal drops only the refused attempt: the other sends whose answer
/// was lost keep their keys.
#[test]
fn a_refusal_forgets_only_its_own_attempt() {
    use crossterm::event::{KeyCode, KeyEvent, KeyModifiers};
    fn other_key() -> String {
        "key-2".into()
    }
    let press = |a: &mut App, code| a.key(KeyEvent::new(code, KeyModifiers::NONE));
    let mut a = on_task(&["ASK"]);
    press(&mut a, KeyCode::Char('a'));
    a.new_key = other_key;
    press(&mut a, KeyCode::Char('x'));
    press(&mut a, KeyCode::Enter);
    a.update(Msg::Sent(1, Err(ApiError::Transport("reset".into()))));
    press(&mut a, KeyCode::Char('y'));
    press(&mut a, KeyCode::Enter);
    a.update(Msg::Sent(
        1,
        Err(ApiError::GraphQL(vec!["bad command: empty text".into()])),
    ));
    let c = a.task.as_ref().unwrap().compose.clone().unwrap();
    assert_eq!(
        c.sent,
        vec![super::thread::Attempt {
            text: "x".into(),
            mode: 0,
            key: "key-1".into()
        }]
    );
    assert_eq!(c.key, "key-2");
}

/// After a refusal the box keeps its text under a fresh key, and the
/// next Enter on that same text sends it under the fresh key, not the
/// refused one.
#[test]
fn a_refusal_keeps_the_text_and_resends_it_with_a_fresh_key() {
    use crossterm::event::{KeyCode, KeyEvent, KeyModifiers};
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
    assert_eq!(c.sent, vec![]);
    assert_eq!(a.status, "refused: bad command: empty text");
    let fx = a.key(KeyEvent::new(KeyCode::Enter, KeyModifiers::NONE));
    match &fx[..] {
        [Effect::Send { key, text, .. }] => {
            assert_eq!((key.as_str(), text.as_str()), ("key-2", "why?"));
        }
        other => panic!("{other:?}"),
    }
    let c = a.task.as_ref().unwrap().compose.clone().unwrap();
    assert_eq!(
        c.sent,
        vec![super::thread::Attempt {
            text: "why?".into(),
            mode: 0,
            key: "key-2".into()
        }],
        "the refused attempt under key-1 is not remembered"
    );
}

/// A reload finding no task closes the box while a send is in flight;
/// the send's answer is still told, without a retry hint since no box
/// is left.
#[test]
fn a_send_answer_after_its_box_closed_is_still_told() {
    let mut a = on_task(&["ASK"]);
    sending(&mut a);
    a.update(Msg::Task(1, Ok(None)));
    a.update(Msg::Sent(
        1,
        Ok(CommandReceipt {
            task: "151".into(),
            command: "ask".into(),
            duplicate: false,
        }),
    ));
    assert_eq!(a.status, "ask sent");
    a.update(Msg::Sent(1, Err(ApiError::Transport("reset".into()))));
    assert_eq!(a.status, "not sent (cannot reach Gordon: reset)");
    a.update(Msg::Sent(1, Err(ApiError::GraphQL(vec!["no task".into()]))));
    assert_eq!(a.status, "refused: no task");
    assert_eq!(a.task.as_ref().unwrap().compose, None);
}

#[test]
fn a_send_answer_for_an_older_page_is_dropped() {
    let mut a = on_task(&["ASK"]);
    sending(&mut a);
    a.update(Msg::Sent(9, Err(ApiError::Transport("x".into()))));
    assert!(a.task.as_ref().unwrap().compose.as_ref().unwrap().sending);
    assert_eq!(a.status, "");
}
