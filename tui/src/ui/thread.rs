//! The task thread and the run pane as wrapped lines.

use ratatui::style::{Style, Stylize};
use ratatui::text::Line;

use crate::api::model::TranscriptEntry;
use crate::app::thread::{RunPane, TaskView};
use crate::runevent::Kind;
use crate::text::{html_to_text, short_time, wrap};

/// The thread of t at width: its description, its entries, then the asks'
/// replies still streaming.
pub fn lines(t: &TaskView, width: usize) -> Vec<Line<'static>> {
    let mut out = Vec::new();
    if let Some(task) = &t.task
        && let Some(d) = task.description.as_deref().filter(|d| !d.trim().is_empty())
    {
        out.push(Line::from("Description").bold());
        push_body(&mut out, &plain(d, &task.description_format), width);
        out.push(Line::default());
    }
    if t.truncated {
        out.push(Line::from("(older entries than these are not shown)").dim());
    }
    for e in &t.entries {
        out.push(entry_header(e));
        let body = if e.source == "vikunja" {
            html_to_text(&e.body)
        } else {
            e.body.clone()
        };
        push_body(&mut out, &body, width);
        out.push(Line::default());
    }
    for d in t.drafts.values() {
        out.push(
            Line::from(format!("{} {} (writing…)", short_time(&d.at), d.author))
                .italic()
                .green(),
        );
        push_body(&mut out, &d.body, width);
        out.push(Line::default());
    }
    out
}

/// A description in its format as plain text.
fn plain(text: &str, format: &str) -> String {
    if format == "HTML" {
        html_to_text(text)
    } else {
        text.to_string()
    }
}

fn entry_header(e: &TranscriptEntry) -> Line<'static> {
    let what = if e.detail.is_empty() {
        e.kind.clone()
    } else {
        format!("{} {}", e.kind, e.detail)
    };
    let style = match e.kind.as_str() {
        "owner_message" => Style::new().bold().cyan(),
        "agent_reply" => Style::new().bold().green(),
        "notice" => Style::new().yellow(),
        _ => Style::new().bold(),
    };
    Line::styled(
        format!("{} {} · {what}", short_time(&e.at), e.author),
        style,
    )
}

fn push_body(out: &mut Vec<Line<'static>>, body: &str, width: usize) {
    out.extend(
        wrap(body, width.saturating_sub(2))
            .into_iter()
            .map(|l| Line::from(format!("  {l}"))),
    );
}

/// A run pane's lines at width.
pub fn run_lines(p: &RunPane, width: usize) -> Vec<Line<'static>> {
    let mut out = Vec::new();
    for l in &p.lines {
        let style = match l.kind {
            Kind::Assistant => Style::new(),
            Kind::Reasoning => Style::new().italic().dim(),
            Kind::User => Style::new().cyan(),
            Kind::Tool => Style::new().blue(),
            Kind::Failure => Style::new().red(),
            Kind::Result | Kind::Lifecycle | Kind::Other => Style::new().dim(),
        };
        out.extend(
            wrap(&l.text, width)
                .into_iter()
                .map(|w| Line::styled(w, style)),
        );
    }
    out
}

/// The visible slice of lines in height rows, scrolled up from the bottom
/// by scroll (clamped to the top).
pub fn window(lines: Vec<Line<'static>>, height: usize, scroll: usize) -> Vec<Line<'static>> {
    let end = lines
        .len()
        .saturating_sub(scroll)
        .max(height.min(lines.len()));
    let start = end.saturating_sub(height);
    lines.into_iter().skip(start).take(end - start).collect()
}

#[cfg(test)]
#[path = "thread_test.rs"]
mod tests;
