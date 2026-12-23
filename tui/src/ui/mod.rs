//! Draws the app: a tab bar, the screen, and a status line of keys.

mod lists;
pub(crate) mod task;
mod thread;

use ratatui::Frame;
use ratatui::layout::{Constraint, Layout, Rect};
use ratatui::style::{Modifier, Style, Stylize};
use ratatui::text::{Line, Span};
use ratatui::widgets::Paragraph;

use crate::app::{App, Screen};

/// Draws app on frame.
pub fn draw(frame: &mut Frame, app: &App) {
    let [top, main, bottom] = Layout::vertical([
        Constraint::Length(1),
        Constraint::Min(1),
        Constraint::Length(1),
    ])
    .areas(frame.area());
    frame.render_widget(tabs(app), top);
    match app.screen {
        Screen::Inbox => lists::rows(frame, main, "Inbox", &app.inbox),
        Screen::Board => lists::board(frame, main, &app.board),
        Screen::Chats => lists::chats(frame, main, &app.chats),
        Screen::Task => task::draw(frame, main, app.task.as_ref()),
    }
    frame.render_widget(status(app, bottom), bottom);
}

fn tabs(app: &App) -> Line<'static> {
    let mut spans = vec![Span::from(format!(" Gordon · {} ", app.host)).bold()];
    for (key, name, screen) in [
        ("1", "Inbox", Screen::Inbox),
        ("2", "Board", Screen::Board),
        ("3", "Chats", Screen::Chats),
    ] {
        let style = if app.screen == screen || (app.screen == Screen::Task && app.back == screen) {
            Style::new().add_modifier(Modifier::REVERSED)
        } else {
            Style::new()
        };
        spans.push(Span::from(" "));
        spans.push(Span::styled(format!("[{key}] {name}"), style));
    }
    Line::from(spans)
}

/// Between the status and the keys.
const SEPARATOR: &str = " - ";

/// The status line: the last thing told, then the screen's keys when they
/// fit beside it (the status wins the room).
fn status(app: &App, area: Rect) -> Paragraph<'static> {
    let keys = match app.screen {
        Screen::Inbox => "j/k move · Enter open · r reload · q quit",
        Screen::Board => "j/k move · Enter open · [ ] project · r reload · q quit",
        Screen::Chats => "j/k move · Enter open · q quit",
        Screen::Task if app.task.as_ref().is_some_and(|t| t.compose.is_some()) => {
            "Enter send · Tab mode · Alt+Enter newline · Esc cancel"
        }
        Screen::Task => "a ask/reply · j/k scroll · Tab pane · G tail · Esc back · q quit",
    };
    let width = usize::from(area.width);
    let status_chars = app.status.chars().count();
    let line = if app.status.is_empty() {
        Line::from(keys).dim()
    } else if status_chars + SEPARATOR.len() + keys.chars().count() <= width {
        Line::from(vec![
            Span::from(app.status.clone()).yellow(),
            Span::from(SEPARATOR),
            Span::from(keys).dim(),
        ])
    } else {
        Line::from(crate::text::clip_to(&app.status, width)).yellow()
    };
    Paragraph::new(line)
}

#[cfg(test)]
#[path = "mod_test.rs"]
mod tests;
