use serde_json::json;

use super::*;
use crate::api::model::{Draft, RunEventData, RunStream};
use crate::fixtures::{entry, summary, task};

fn page() -> TaskView {
    let mut t = TaskView::new("151".into(), 1);
    t.loaded(
        task(
            "151",
            &["DO", "ASK", "NOTE"],
            vec![
                entry("1", "comment", "a", None),
                entry("2", "comment", "b", None),
            ],
        ),
        false,
    );
    t
}

fn header(uid: &str, ended: &str) -> Event {
    Event::Run(RunStream {
        task_uid: uid.into(),
        run_name: format!("run-{uid}"),
        events: 0,
        ended: ended.into(),
    })
}

fn raw(uid: &str, pos: &str, text: &str) -> Event {
    Event::RunEvent(RunEventData {
        task_uid: uid.into(),
        pos: pos.into(),
        event: json!({"kind": "raw", "raw": {"text": text}}),
    })
}

#[test]
fn loaded_takes_the_transcript_and_the_cursor_is_its_last_entry() {
    let t = page();
    assert_eq!(t.entries.len(), 2);
    assert_eq!(t.cursor(), Some("2".into()));
    assert!(t.task.as_ref().unwrap().transcript.entries.is_empty());
    assert_eq!(TaskView::new("1".into(), 1).cursor(), None);
}

#[test]
fn entries_are_added_once_and_end_their_draft() {
    let mut t = page();
    t.apply(Event::Draft(Draft {
        key: "ask/s/1".into(),
        author: "claude".into(),
        body: "par".into(),
        at: String::new(),
    }));
    assert_eq!(t.drafts.len(), 1);
    t.apply(Event::Entry(entry("2", "comment", "b again", None)));
    t.apply(Event::Entry(entry(
        "3",
        "agent_reply",
        "partial reply",
        Some("ask/s/1"),
    )));
    assert_eq!(
        t.entries.iter().map(|e| e.id.as_str()).collect::<Vec<_>>(),
        vec!["1", "2", "3"]
    );
    assert!(t.drafts.is_empty());
    assert_eq!(t.cursor(), Some("3".into()));
}

#[test]
fn the_streams_summary_supersedes_the_read() {
    let mut t = page();
    assert_eq!(
        t.header(),
        Some((
            "Rust TUI".into(),
            "RUNNING".into(),
            "DO".into(),
            "claude-opus".into()
        ))
    );
    let mut s = summary("151", "Renamed");
    s.agent = None;
    t.apply(Event::Task(s));
    assert_eq!(
        t.header(),
        Some((
            "Renamed".into(),
            "WAITING_ON_YOU".into(),
            "DO".into(),
            String::new()
        ))
    );
}

#[test]
fn run_events_follow_their_header_once_each() {
    let mut t = page();
    t.apply(raw("u1", "1", "before its header"));
    t.apply(header("u1", ""));
    t.apply(raw("u1", "1", "one"));
    t.apply(raw("u1", "2", "two"));
    t.apply(raw("u1", "2", "two again"));
    t.apply(raw("u1", "x", "bad pos"));
    t.apply(header("u1", "run_finished"));
    let p = &t.runs[0];
    assert_eq!(
        p.lines.iter().map(|l| l.text.as_str()).collect::<Vec<_>>(),
        vec!["one", "two"]
    );
    assert_eq!(p.ended, "run_finished");
    assert_eq!(p.name, "run-u1");
}

#[test]
fn runs_and_their_lines_are_bounded() {
    let mut t = page();
    for i in 0..=MAX_RUNS {
        t.apply(header(&format!("u{i}"), ""));
    }
    assert_eq!(t.runs.len(), MAX_RUNS);
    assert_eq!(t.runs[0].uid, "u1");
    let uid = format!("u{MAX_RUNS}");
    for pos in 1..=MAX_RUN_LINES + 5 {
        t.apply(raw(&uid, &pos.to_string(), &pos.to_string()));
    }
    let p = t.runs.last().unwrap();
    assert_eq!(p.lines.len(), MAX_RUN_LINES);
    assert_eq!(p.lines[0].text, "6");
}

#[test]
fn compose_opens_in_ask_and_cycles_the_tasks_modes() {
    let mut t = page();
    assert!(t.open_compose("k1".into()));
    assert_eq!(t.compose_mode(), Some("ASK"));
    t.cycle_mode();
    assert_eq!(t.compose_mode(), Some("NOTE"));
    t.cycle_mode();
    assert_eq!(t.compose_mode(), Some("DO"));
    assert!(t.open_compose("k2".into()), "an open box stays as it is");
    assert_eq!(t.compose.as_ref().unwrap().key, "k1");
}

#[test]
fn compose_without_ask_opens_in_the_first_mode_and_not_at_all_without_modes() {
    let mut t = TaskView::new("1".into(), 1);
    assert!(!t.open_compose("k".into()), "not read yet");
    t.loaded(task("1", &["NOTE", "DO"], vec![]), false);
    assert!(t.open_compose("k".into()));
    assert_eq!(t.compose_mode(), Some("NOTE"));
    let mut none = TaskView::new("2".into(), 1);
    none.loaded(task("2", &[], vec![]), false);
    assert!(!none.open_compose("k".into()));
    assert_eq!(none.compose, None);
}
