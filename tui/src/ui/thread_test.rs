use ratatui::text::Line;

use super::*;
use crate::app::thread::TaskView;
use crate::fixtures::{entry, task};

fn text(lines: &[Line]) -> Vec<String> {
    lines
        .iter()
        .map(|l| l.spans.iter().map(|s| s.content.as_ref()).collect())
        .collect()
}

#[test]
fn imported_html_is_read_as_text_and_bodies_wrap() {
    let mut e = entry("1", "comment", "<p>one</p><p>two words</p>", None);
    e.source = "vikunja".into();
    let mut t = TaskView::new("1".into(), 1);
    let mut read = task("1", &[], vec![e]);
    read.description = Some("<p>desc</p>".into());
    read.description_format = "HTML".into();
    t.loaded(read, true);
    assert_eq!(
        text(&lines(&t, 7)),
        vec![
            "Description",
            "  desc",
            "",
            "(older entries than these are not shown)",
            "2026-12-23 10:00 owner · comment",
            "  one",
            "  two",
            "  words",
            ""
        ]
    );
}

#[test]
fn an_entrys_detail_follows_its_kind() {
    let mut e = entry("1", "owner_message", "go", None);
    e.detail = "ask".into();
    let mut t = TaskView::new("1".into(), 1);
    let mut read = task("1", &[], vec![e]);
    read.description = None;
    t.loaded(read, false);
    assert_eq!(
        text(&lines(&t, 40)),
        vec!["2026-12-23 10:00 owner · owner_message ask", "  go", ""]
    );
}

#[test]
fn window_shows_the_tail_scrolled_up_and_clamped_to_the_top() {
    let all: Vec<Line<'static>> = (0..10).map(|i| Line::from(i.to_string())).collect();
    assert_eq!(text(&window(all.clone(), 3, 0)), vec!["7", "8", "9"]);
    assert_eq!(text(&window(all.clone(), 3, 2)), vec!["5", "6", "7"]);
    assert_eq!(text(&window(all.clone(), 3, 50)), vec!["0", "1", "2"]);
    assert_eq!(
        text(&window(all.clone(), 20, 5)),
        (0..10).map(|i| i.to_string()).collect::<Vec<_>>()
    );
    assert!(window(vec![], 3, 0).is_empty());
}
