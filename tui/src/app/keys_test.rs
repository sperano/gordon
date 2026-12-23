use crossterm::event::{KeyCode, KeyEvent, KeyModifiers};

use super::*;
use crate::api::model::Inbox;
use crate::app::Msg;
use crate::fixtures::{app, on_task, summary};

fn press(a: &mut App, code: KeyCode) -> Vec<Effect> {
    a.key(KeyEvent::new(code, KeyModifiers::NONE))
}

fn typed(a: &mut App, s: &str) {
    for c in s.chars() {
        press(a, KeyCode::Char(c));
    }
}

#[test]
fn quit_on_q_and_ctrl_c() {
    let mut a = app();
    press(&mut a, KeyCode::Char('q'));
    assert!(a.quit);
    let mut a = on_task(&["ASK"]);
    press(&mut a, KeyCode::Char('a'));
    a.key(KeyEvent::new(KeyCode::Char('c'), KeyModifiers::CONTROL));
    assert!(a.quit, "ctrl-c quits even from the reply box");
}

#[test]
fn number_keys_switch_screens_and_r_reloads() {
    let mut a = app();
    assert_eq!(
        press(&mut a, KeyCode::Char('2')),
        vec![Effect::LoadProjects, Effect::LoadBoard(None)]
    );
    assert_eq!(a.screen, Screen::Board);
    assert_eq!(
        press(&mut a, KeyCode::Char('3')),
        vec![Effect::LoadChatProjects]
    );
    assert_eq!(press(&mut a, KeyCode::Char('i')), vec![Effect::LoadInbox]);
    assert_eq!(press(&mut a, KeyCode::Char('r')), vec![Effect::LoadInbox]);
}

#[test]
fn enter_opens_the_selected_task() {
    let mut a = app();
    let inbox = Inbox {
        waiting_on_you: vec![summary("1", "a"), summary("2", "b")],
        awaiting_approval: vec![],
        ready_to_merge: vec![],
        review: vec![],
    };
    a.update(Msg::Inbox(Ok(inbox)));
    press(&mut a, KeyCode::Char('j'));
    let fx = press(&mut a, KeyCode::Enter);
    assert_eq!(
        fx,
        vec![
            Effect::StopFollow,
            Effect::LoadTask {
                id: "2".into(),
                generation: 1
            }
        ]
    );
    assert!(
        press(&mut app(), KeyCode::Enter).is_empty(),
        "nothing to open"
    );
}

#[test]
fn brackets_cycle_the_boards_project_through_every_project() {
    let mut a = app();
    press(&mut a, KeyCode::Char('2'));
    a.board.projects = vec!["gordon".into(), "puckdb".into()];
    assert_eq!(
        press(&mut a, KeyCode::Char(']')),
        vec![Effect::LoadBoard(Some("gordon".into()))]
    );
    assert_eq!(
        press(&mut a, KeyCode::Char(']')),
        vec![Effect::LoadBoard(Some("puckdb".into()))]
    );
    assert_eq!(
        press(&mut a, KeyCode::Char(']')),
        vec![Effect::LoadBoard(None)]
    );
    assert_eq!(
        press(&mut a, KeyCode::Char('[')),
        vec![Effect::LoadBoard(Some("puckdb".into()))]
    );
    assert!(
        press(&mut app(), KeyCode::Char(']')).is_empty(),
        "the inbox has no project"
    );
}

#[test]
fn chats_open_the_global_chat_or_a_projects() {
    let mut a = app();
    press(&mut a, KeyCode::Char('3'));
    a.chats.projects = vec!["gordon".into()];
    assert_eq!(
        press(&mut a, KeyCode::Enter),
        vec![Effect::OpenChat(Chat::Global)]
    );
    press(&mut a, KeyCode::Down);
    press(&mut a, KeyCode::Down);
    assert_eq!(
        press(&mut a, KeyCode::Enter),
        vec![Effect::OpenChat(Chat::Project("gordon".into()))]
    );
    press(&mut a, KeyCode::Up);
    press(&mut a, KeyCode::Up);
    assert_eq!(a.chats.selected, 0);
}

#[test]
fn task_keys_scroll_the_focused_pane_and_esc_goes_back() {
    const THREAD_MAX: usize = 3 * PAGE_LINES;
    let mut a = on_task(&["ASK"]);
    a.task.as_ref().unwrap().thread_max.set(THREAD_MAX);
    a.task.as_ref().unwrap().run_max.set(THREAD_MAX);
    press(&mut a, KeyCode::Char('k'));
    press(&mut a, KeyCode::PageUp);
    assert_eq!(a.task.as_ref().unwrap().thread_scroll, 1 + PAGE_LINES);
    press(&mut a, KeyCode::PageDown);
    press(&mut a, KeyCode::Char('j'));
    press(&mut a, KeyCode::Char('j'));
    assert_eq!(a.task.as_ref().unwrap().thread_scroll, 0);
    press(&mut a, KeyCode::Tab);
    assert_eq!(
        a.task.as_ref().unwrap().focus,
        Focus::Thread,
        "no run: one pane"
    );
    a.task
        .as_mut()
        .unwrap()
        .apply(crate::stream::Event::Run(crate::api::model::RunStream {
            task_uid: "u".into(),
            run_name: "r".into(),
            events: 0,
            ended: String::new(),
        }));
    press(&mut a, KeyCode::Tab);
    press(&mut a, KeyCode::Up);
    let t = a.task.as_ref().unwrap();
    assert_eq!((t.focus, t.run_scroll, t.thread_scroll), (Focus::Run, 1, 0));
    press(&mut a, KeyCode::Char('G'));
    assert_eq!(a.task.as_ref().unwrap().run_scroll, 0);
    assert_eq!(
        press(&mut a, KeyCode::Esc),
        vec![Effect::StopFollow, Effect::LoadInbox]
    );
    assert_eq!(a.screen, Screen::Inbox);
}

/// Scrolling stops at the top of the pane as last drawn, so the first
/// key back down moves it.
#[test]
fn scrolling_past_the_top_stops_there() {
    const MAX: usize = 4;
    let mut a = on_task(&["ASK"]);
    a.task.as_ref().unwrap().thread_max.set(MAX);
    press(&mut a, KeyCode::PageUp);
    press(&mut a, KeyCode::PageUp);
    press(&mut a, KeyCode::Up);
    assert_eq!(a.task.as_ref().unwrap().thread_scroll, MAX);
    press(&mut a, KeyCode::Down);
    assert_eq!(a.task.as_ref().unwrap().thread_scroll, MAX - 1);
    a.task.as_ref().unwrap().thread_max.set(0);
    press(&mut a, KeyCode::Up);
    assert_eq!(
        a.task.as_ref().unwrap().thread_scroll,
        0,
        "a pane that fits does not scroll"
    );
}

/// The run pane stops at its own top as last drawn, not the thread's.
#[test]
fn scrolling_the_run_pane_past_its_top_stops_there() {
    const RUN_MAX: usize = 2;
    const THREAD_MAX: usize = 10 * PAGE_LINES;
    let mut a = on_task(&["ASK"]);
    let t = a.task.as_mut().unwrap();
    t.thread_max.set(THREAD_MAX);
    t.run_max.set(RUN_MAX);
    t.apply(crate::stream::Event::Run(crate::api::model::RunStream {
        task_uid: "u".into(),
        run_name: "r".into(),
        events: 0,
        ended: String::new(),
    }));
    press(&mut a, KeyCode::Tab);
    press(&mut a, KeyCode::PageUp);
    press(&mut a, KeyCode::Up);
    let t = a.task.as_ref().unwrap();
    assert_eq!(
        (t.focus, t.run_scroll, t.thread_scroll),
        (Focus::Run, RUN_MAX, 0)
    );
    press(&mut a, KeyCode::Down);
    assert_eq!(a.task.as_ref().unwrap().run_scroll, RUN_MAX - 1);
}

#[test]
fn a_types_an_ask_and_enter_sends_it_under_the_boxs_key() {
    let mut a = on_task(&["DO", "ASK"]);
    press(&mut a, KeyCode::Char('a'));
    typed(&mut a, "why q?");
    press(&mut a, KeyCode::Backspace);
    typed(&mut a, "?");
    a.key(KeyEvent::new(KeyCode::Enter, KeyModifiers::ALT));
    typed(&mut a, "x");
    press(&mut a, KeyCode::Backspace);
    press(&mut a, KeyCode::Backspace);
    let fx = press(&mut a, KeyCode::Enter);
    assert_eq!(
        fx,
        vec![Effect::Send {
            generation: 1,
            id: "151".into(),
            key: "key-1".into(),
            mode: "ASK".into(),
            text: "why q?".into()
        }]
    );
    assert_eq!(a.status, "sending ask…");
    assert!(
        press(&mut a, KeyCode::Enter).is_empty(),
        "no second send while one is in flight"
    );
    assert!(!a.quit, "q was typed, not a quit");
}

#[test]
fn tab_changes_the_mode_and_esc_closes_the_box() {
    let mut a = on_task(&["DO", "ASK"]);
    press(&mut a, KeyCode::Char('a'));
    press(&mut a, KeyCode::Tab);
    typed(&mut a, "go");
    a.key(KeyEvent::new(KeyCode::Char('j'), KeyModifiers::CONTROL));
    typed(&mut a, "on");
    let fx = press(&mut a, KeyCode::Enter);
    assert!(
        matches!(&fx[..], [Effect::Send { mode, text, .. }] if mode == "DO" && text == "go\non")
    );
    let mut a = on_task(&["ASK"]);
    press(&mut a, KeyCode::Char('m'));
    press(&mut a, KeyCode::Esc);
    assert_eq!(a.task.as_ref().unwrap().compose, None);
    assert_eq!(a.screen, Screen::Task, "esc closed the box, not the page");
}

#[test]
fn an_empty_box_sends_nothing_and_a_task_without_modes_says_so() {
    let mut a = on_task(&["ASK"]);
    press(&mut a, KeyCode::Char('a'));
    typed(&mut a, "  ");
    assert!(press(&mut a, KeyCode::Enter).is_empty());
    let mut a = on_task(&[]);
    press(&mut a, KeyCode::Char('a'));
    assert_eq!(a.status, "this task takes no message");
}
