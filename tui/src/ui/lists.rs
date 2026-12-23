//! The list screens: the inbox, the board, the chats.

use ratatui::Frame;
use ratatui::layout::Rect;
use ratatui::style::{Modifier, Style, Stylize};
use ratatui::text::{Line, Span};
use ratatui::widgets::{Block, List, ListItem, ListState};

use crate::app::rows::{Row, Rows, status_label};
use crate::app::{BoardView, Chats};

/// Draws rows under title, the selection kept in view.
pub fn rows(frame: &mut Frame, area: Rect, title: &str, rows: &Rows) {
    let items: Vec<ListItem> = rows.rows.iter().map(item).collect();
    let empty = items.is_empty();
    let list = List::new(items)
        .block(Block::bordered().title(format!(" {title} ")))
        .highlight_style(Style::new().add_modifier(Modifier::REVERSED));
    let mut state = ListState::default().with_selected(rows.selected);
    frame.render_stateful_widget(list, area, &mut state);
    if empty {
        let inner = area.inner(ratatui::layout::Margin::new(2, 1));
        frame.render_widget(Line::from("Nothing here.").dim(), inner);
    }
}

fn item(row: &Row) -> ListItem<'static> {
    match row {
        Row::Header(title, total) => {
            ListItem::new(Line::from(format!("{title} ({total})")).bold().cyan())
        }
        Row::Task(t) => {
            let agent = t.agent.as_deref().unwrap_or("-");
            ListItem::new(Line::from(vec![
                Span::from(format!("  #{:<6}", t.id)).dim(),
                Span::from(format!("{:<14} ", truncate(&t.project, 14))).blue(),
                Span::from(t.title.clone()),
                Span::from(format!(
                    "  {} · {} · {agent}",
                    status_label(&t.status),
                    t.mode.to_ascii_lowercase()
                ))
                .dim(),
            ]))
        }
    }
}

fn truncate(s: &str, n: usize) -> String {
    crate::text::clip_to(s, n)
}

/// Draws the board of its project.
pub fn board(frame: &mut Frame, area: Rect, b: &BoardView) {
    let title = match &b.project {
        Some(p) => format!("Board · {p}"),
        None => "Board · every project".to_string(),
    };
    rows(frame, area, &title, &b.rows);
}

/// Draws the chats: the global chat, then each project's.
pub fn chats(frame: &mut Frame, area: Rect, c: &Chats) {
    let mut items = vec![ListItem::new("Global chat")];
    items.extend(
        c.projects
            .iter()
            .map(|p| ListItem::new(format!("{p} chat"))),
    );
    let list = List::new(items)
        .block(Block::bordered().title(" Chats: the ask lane, about no task in particular "))
        .highlight_style(Style::new().add_modifier(Modifier::REVERSED));
    let mut state = ListState::default().with_selected(Some(c.selected));
    frame.render_stateful_widget(list, area, &mut state);
}
