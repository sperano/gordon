//! The task page: its header, its thread, its live run and the reply box.

use std::cell::Cell;

use ratatui::Frame;
use ratatui::layout::{Constraint, Layout, Rect};
use ratatui::style::{Style, Stylize};
use ratatui::text::{Line, Span};
use ratatui::widgets::{Block, Paragraph, Wrap};

use super::thread::{lines, run_lines, window};
use crate::app::rows::status_label;
use crate::app::thread::{Focus, TaskView};
use crate::stream::Status;
use crate::text::wrap;

/// The reply box's most text rows.
const COMPOSE_ROWS: u16 = 6;
/// The run pane's share of the page, in percent, while a run is followed.
const RUN_PANE_PERCENT: u16 = 40;

/// Draws the page of t, or that it is being read, or that it is gone.
pub fn draw(frame: &mut Frame, area: Rect, t: Option<&TaskView>) {
    let Some(t) = t else { return };
    let Some((title, status, mode, agent)) = t.header() else {
        let what = if t.gone {
            format!("No task {}. Esc goes back.", t.id)
        } else {
            format!("Reading task {}…", t.id)
        };
        let reading = Paragraph::new(what).block(Block::bordered());
        frame.render_widget(reading, area);
        return;
    };
    let [head, body, compose] = Layout::vertical([
        Constraint::Length(2),
        Constraint::Min(3),
        Constraint::Length(compose_height(t, area.width)),
    ])
    .areas(area);
    frame.render_widget(header(t, &title, &status, &mode, &agent), head);
    panes(frame, body, t);
    compose_box(frame, compose, t);
}

/// The reply box's rows, borders included: its text's, up to
/// `COMPOSE_ROWS`; none while it is closed.
fn compose_height(t: &TaskView, width: u16) -> u16 {
    t.compose.as_ref().map_or(0, |c| {
        let width = usize::from(width.saturating_sub(2)).max(1);
        let rows = u16::try_from(wrap(&c.text, width).len().max(1)).unwrap_or(COMPOSE_ROWS);
        rows.min(COMPOSE_ROWS) + 2
    })
}

/// The thread, and below it the newest followed run while there is one.
fn panes(frame: &mut Frame, area: Rect, t: &TaskView) {
    let Some(p) = t.runs.last() else {
        let all = lines(t, inner_width(area));
        pane(
            frame,
            area,
            " Thread ",
            all,
            (t.thread_scroll, &t.thread_max),
            t.focus == Focus::Thread,
        );
        return;
    };
    let [thread, run] = Layout::vertical([
        Constraint::Percentage(100 - RUN_PANE_PERCENT),
        Constraint::Percentage(RUN_PANE_PERCENT),
    ])
    .areas(area);
    let all = lines(t, inner_width(thread));
    pane(
        frame,
        thread,
        " Thread ",
        all,
        (t.thread_scroll, &t.thread_max),
        t.focus == Focus::Thread,
    );
    let ended = if p.ended.is_empty() {
        "live".to_string()
    } else {
        p.ended.replace('_', " ")
    };
    let title = format!(" Run {} · {ended} ", p.name);
    let all = run_lines(p, inner_width(run));
    pane(
        frame,
        run,
        &title,
        all,
        (t.run_scroll, &t.run_max),
        t.focus == Focus::Run,
    );
}

fn compose_box(frame: &mut Frame, area: Rect, t: &TaskView) {
    let Some(c) = &t.compose else { return };
    let mode = t.compose_mode().unwrap_or_default().to_ascii_lowercase();
    let state = if c.sending { " · sending…" } else { "" };
    let block = Block::bordered()
        .title(format!(" {mode}{state} (Tab: mode) "))
        .border_style(Style::new().cyan());
    let text = Paragraph::new(format!("{}▏", c.text))
        .wrap(Wrap { trim: false })
        .block(block);
    frame.render_widget(text, area);
}

fn inner_width(a: Rect) -> usize {
    usize::from(a.width.saturating_sub(2)).max(1)
}

fn header(t: &TaskView, title: &str, status: &str, mode: &str, agent: &str) -> Paragraph<'static> {
    let project = t
        .task
        .as_ref()
        .map(|x| x.project.clone())
        .unwrap_or_default();
    let id = t.gordon_id().unwrap_or(&t.id).to_string();
    let prs = t
        .task
        .as_ref()
        .map(|x| {
            x.pull_requests
                .iter()
                .map(|p| format!("{}#{}", p.repository, p.number))
                .collect::<Vec<_>>()
                .join(" ")
        })
        .unwrap_or_default();
    let mut second = vec![
        Span::from(project).blue(),
        Span::from(format!(
            " · {} · {}",
            status_label(status),
            mode.to_ascii_lowercase()
        )),
    ];
    if !agent.is_empty() {
        second.push(Span::from(format!(" · {agent}")));
    }
    if !prs.is_empty() {
        second.push(Span::from(format!(" · {prs}")).dim());
    }
    second.push(Span::from(format!(" · {}", stream_label(t.stream.as_ref()))).dim());
    Paragraph::new(vec![
        Line::from(format!("#{id} {title}")).bold(),
        Line::from(second),
    ])
}

/// The stream's state in words.
pub fn stream_label(s: Option<&Status>) -> String {
    match s {
        None | Some(Status::Connecting) => "connecting".into(),
        Some(Status::Open) => "live".into(),
        Some(Status::Retrying { wait, reason }) => {
            format!("reconnecting in {}s ({reason})", wait.as_secs())
        }
        Some(Status::Stopped(why)) => format!("stopped: {why}"),
    }
}

fn pane(
    frame: &mut Frame,
    area: Rect,
    title: &str,
    all: Vec<Line<'static>>,
    (scroll, max): (usize, &Cell<usize>),
    focused: bool,
) {
    let height = usize::from(area.height.saturating_sub(2));
    max.set(all.len().saturating_sub(height));
    let border = if focused {
        Style::new().cyan()
    } else {
        Style::new().dim()
    };
    let block = Block::bordered()
        .title(title.to_string())
        .border_style(border);
    frame.render_widget(
        Paragraph::new(window(all, height, scroll)).block(block),
        area,
    );
}
