use super::*;
use crate::api::model::{BoardColumn, BoardLane};
use crate::fixtures::summary;

fn inbox() -> Inbox {
    Inbox {
        waiting_on_you: vec![summary("1", "a"), summary("2", "b")],
        awaiting_approval: vec![],
        ready_to_merge: vec![summary("3", "c")],
        review: vec![],
    }
}

#[test]
fn inbox_sections_leave_out_the_empty_ones() {
    let rows = inbox_rows(&inbox());
    assert_eq!(
        rows,
        vec![
            Row::Header("Waiting on you".into(), 2),
            Row::Task(summary("1", "a")),
            Row::Task(summary("2", "b")),
            Row::Header("Ready to merge".into(), 1),
            Row::Task(summary("3", "c")),
        ]
    );
}

#[test]
fn board_puts_approval_first_and_counts_the_totals() {
    let board = Board {
        project: None,
        columns: vec![
            BoardColumn {
                status: "BACKLOG".into(),
                total: 250,
                tasks: vec![summary("5", "e")],
            },
            BoardColumn {
                status: "WAITING_ON_YOU".into(),
                total: 0,
                tasks: vec![],
            },
        ],
        needs_approval: BoardLane {
            total: 1,
            tasks: vec![summary("4", "d")],
        },
    };
    assert_eq!(
        board_rows(&board),
        vec![
            Row::Header("Needs approval".into(), 1),
            Row::Task(summary("4", "d")),
            Row::Header("backlog".into(), 250),
            Row::Task(summary("5", "e")),
        ]
    );
}

#[test]
fn selection_skips_headers_and_stops_at_the_ends() {
    let mut r = Rows::default();
    r.replace(inbox_rows(&inbox()));
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("1"));
    r.step(1);
    r.step(1);
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("3"));
    r.step(5);
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("3"));
    r.step(-10);
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("1"));
    r.jump(true);
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("3"));
    r.jump(false);
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("1"));
}

#[test]
fn replace_keeps_the_selected_task_when_still_listed() {
    let mut r = Rows::default();
    r.replace(inbox_rows(&inbox()));
    r.step(1);
    let mut moved = inbox();
    moved.waiting_on_you.remove(0);
    r.replace(inbox_rows(&moved));
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("2"));
    r.replace(vec![
        Row::Header("x".into(), 0),
        Row::Task(summary("9", "z")),
    ]);
    assert_eq!(r.task().map(|t| t.id.as_str()), Some("9"));
    r.replace(vec![]);
    assert_eq!(r.task(), None);
    r.step(1);
    assert_eq!(r.selected, None);
}

#[test]
fn status_reads_as_words() {
    assert_eq!(status_label("WAITING_ON_YOU"), "waiting on you");
}
