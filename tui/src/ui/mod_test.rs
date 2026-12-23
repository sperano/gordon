use ratatui::Terminal;
use ratatui::backend::TestBackend;
use serde_json::json;

use super::*;
use crate::api::ApiError;
use crate::api::model::{Draft, Inbox, PullRequest, RunEventData, RunStream};
use crate::app::{Msg, Screen};
use crate::fixtures::{app, entry, on_task, summary};
use crate::stream::{Event, Status, Update};

const WIDTH: u16 = 100;
const HEIGHT: u16 = 24;

/// The screen app draws, one string per row, trailing blanks trimmed.
fn screen(app: &App) -> Vec<String> {
    let mut t = Terminal::new(TestBackend::new(WIDTH, HEIGHT)).unwrap();
    t.draw(|f| draw(f, app)).unwrap();
    let buf = t.backend().buffer();
    (0..HEIGHT)
        .map(|y| {
            (0..WIDTH)
                .map(|x| buf[(x, y)].symbol())
                .collect::<String>()
                .trim_end()
                .to_string()
        })
        .collect()
}

fn has(rows: &[String], want: &str) -> bool {
    rows.iter().any(|r| r.contains(want))
}

#[test]
fn inbox_lists_its_sections_and_the_tab_bar_names_the_host() {
    let mut a = app();
    let mut b = summary("12", "Fix the board");
    b.status = "REVIEW".into();
    a.update(Msg::Inbox(Ok(Inbox {
        waiting_on_you: vec![summary("11", "Rust TUI")],
        awaiting_approval: vec![],
        ready_to_merge: vec![],
        review: vec![b],
    })));
    let rows = screen(&a);
    assert!(
        rows[0] == " Gordon · gordon.example  [1] Inbox [2] Board [3] Chats",
        "{}",
        rows[0]
    );
    assert!(has(&rows, "Waiting on you (1)"), "{rows:#?}");
    assert!(
        has(
            &rows,
            "#11    gordon         Rust TUI  waiting on you · do · claude-opus"
        ),
        "{rows:#?}"
    );
    assert!(has(&rows, "In review (1)"));
    assert!(has(&rows, "Fix the board  review · do"));
    assert!(rows[HEIGHT as usize - 1].starts_with("j/k move · Enter open"));
}

#[test]
fn an_empty_list_says_so_and_an_error_shows_in_the_status_line() {
    let mut a = app();
    a.update(Msg::Inbox(Err(ApiError::Unauthorized(
        "missing, invalid, expired or revoked API token".into(),
    ))));
    let rows = screen(&a);
    assert!(has(&rows, "Nothing here."));
    let last = &rows[HEIGHT as usize - 1];
    assert_eq!(
        last,
        "Gordon refused the API token: missing, invalid, expired or revoked API token"
    );
    a.status = "ask sent".into();
    assert_eq!(
        screen(&a)[HEIGHT as usize - 1],
        "ask sent - j/k move · Enter open · r reload · q quit"
    );
}

#[test]
fn a_status_wider_than_the_line_is_cut_without_the_keys() {
    let mut a = app();
    a.status = "x".repeat(usize::from(WIDTH) + 20);
    let want = format!("{}…", "x".repeat(usize::from(WIDTH) - 1));
    assert_eq!(screen(&a)[HEIGHT as usize - 1], want);
}

#[test]
fn board_and_chats_titles() {
    let mut a = app();
    a.screen = Screen::Board;
    assert!(has(&screen(&a), "Board · every project"));
    a.board.project = Some("puckdb".into());
    assert!(has(&screen(&a), "Board · puckdb"));
    a.screen = Screen::Chats;
    a.chats.projects = vec!["gordon".into()];
    let rows = screen(&a);
    assert!(has(&rows, "Global chat"));
    assert!(has(&rows, "gordon chat"));
}

#[test]
fn a_task_not_read_yet_says_so() {
    let mut a = app();
    a.open_task("77".into());
    assert!(has(&screen(&a), "Reading task 77…"));
}

#[test]
fn a_task_that_is_gone_says_so_instead_of_reading() {
    let mut a = app();
    a.open_task("404".into());
    a.update(Msg::Task(1, Ok(None)));
    let rows = screen(&a);
    assert!(has(&rows, "No task 404. Esc goes back."), "{rows:#?}");
    assert!(!has(&rows, "Reading task"), "{rows:#?}");
}

/// The thread of on_task is six lines (the description's three, the
/// entry's three); each added entry is three more. The pane shows the
/// screen's rows less the tab bar, the status line, the two-row header
/// and its borders.
#[test]
fn drawing_records_how_far_the_thread_scrolls() {
    const ENTRIES: usize = 30;
    const LINES: usize = 6 + 3 * ENTRIES;
    const PANE_ROWS: usize = HEIGHT as usize - 1 - 1 - 2 - 2;
    let mut a = on_task(&["ASK"]);
    screen(&a);
    assert_eq!(a.task.as_ref().unwrap().thread_max.get(), 0, "it fits");
    let t = a.task.as_mut().unwrap();
    for i in 0..ENTRIES {
        t.apply(Event::Entry(entry(&format!("e{i}"), "comment", "e", None)));
    }
    screen(&a);
    assert_eq!(a.task.as_ref().unwrap().thread_max.get(), LINES - PANE_ROWS);
}

#[test]
fn task_page_shows_header_thread_drafts_and_the_live_run() {
    let mut a = on_task(&["ASK", "DO"]);
    {
        let t = a.task.as_mut().unwrap();
        t.task.as_mut().unwrap().pull_requests = vec![PullRequest {
            repository: "sperano/gordon".into(),
            number: 370,
            url: String::new(),
        }];
        let mut reply = entry("8", "agent_reply", "It streams.", Some("ask/s/1"));
        reply.author = "claude".into();
        t.apply(Event::Entry(reply));
        t.apply(Event::Draft(Draft {
            key: "ask/s/2".into(),
            author: "claude".into(),
            body: "Half an ans".into(),
            at: "2026-12-23T10:05:00Z".into(),
        }));
        t.apply(Event::Run(RunStream {
            task_uid: "u".into(),
            run_name: "task-151".into(),
            events: 1,
            ended: String::new(),
        }));
        t.apply(Event::RunEvent(RunEventData { task_uid: "u".into(), pos: "1".into(), event: json!({"kind": "tool_call", "toolCall": {"name": "Bash", "inputText": "cargo test"}}) }));
    }
    a.update(Msg::Stream(1, Update::Status(Status::Open)));
    let rows = screen(&a);
    assert_eq!(rows[1], "#151 Rust TUI");
    assert_eq!(
        rows[2],
        "gordon · running · do · claude-opus · sperano/gordon#370 · live"
    );
    assert!(
        has(&rows, "2026-12-23 10:00 claude · agent_reply"),
        "{rows:#?}"
    );
    assert!(has(&rows, "  It streams."));
    assert!(has(&rows, "2026-12-23 10:05 claude (writing…)"));
    assert!(has(&rows, "Run task-151 · live"), "{rows:#?}");
    assert!(has(&rows, "▸ Bash: cargo test"));
    assert!(rows[HEIGHT as usize - 1].starts_with("a ask/reply"));
    a.task.as_mut().unwrap().thread_scroll = 100;
    let rows = screen(&a);
    assert!(has(&rows, "│Description"), "scrolled to the top: {rows:#?}");
    assert!(has(&rows, "  GraphQL for views"));
}

#[test]
fn the_reply_box_names_its_mode() {
    let mut a = on_task(&["ASK", "DO"]);
    let t = a.task.as_mut().unwrap();
    t.open_compose("k".into());
    t.compose.as_mut().unwrap().text = "why".into();
    let rows = screen(&a);
    assert!(has(&rows, " ask (Tab: mode) "), "{rows:#?}");
    assert!(has(&rows, "why▏"));
    assert!(rows[HEIGHT as usize - 1].starts_with("Enter send · Tab mode"));
    a.task.as_mut().unwrap().compose.as_mut().unwrap().sending = true;
    assert!(has(&screen(&a), " ask · sending… (Tab: mode) "));
}

#[test]
fn stream_states_read_as_words() {
    use super::task::stream_label;
    use std::time::Duration;
    assert_eq!(stream_label(None), "connecting");
    assert_eq!(stream_label(Some(&Status::Open)), "live");
    let r = Status::Retrying {
        wait: Duration::from_secs(6),
        reason: "the stream closed".into(),
    };
    assert_eq!(
        stream_label(Some(&r)),
        "reconnecting in 6s (the stream closed)"
    );
    assert_eq!(
        stream_label(Some(&Status::Stopped("the task is gone".into()))),
        "stopped: the task is gone"
    );
}
