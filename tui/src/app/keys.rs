//! What each key does, by screen.

use crossterm::event::{KeyCode, KeyEvent, KeyModifiers};

use super::thread::Focus;
use super::{App, Chat, Effect, Screen};

/// Lines a page key scrolls.
pub const PAGE_LINES: usize = 10;

impl App {
    /// Applies a key press.
    pub fn key(&mut self, k: KeyEvent) -> Vec<Effect> {
        if k.modifiers.contains(KeyModifiers::CONTROL) && k.code == KeyCode::Char('c') {
            self.quit = true;
            return vec![];
        }
        if self.task.as_ref().is_some_and(|t| t.compose.is_some()) && self.screen == Screen::Task {
            return self.compose_key(k);
        }
        if let Some(fx) = self.global_key(k.code) {
            return fx;
        }
        match self.screen {
            Screen::Inbox => self.list_key(k.code, false),
            Screen::Board => self.list_key(k.code, true),
            Screen::Chats => self.chats_key(k.code),
            Screen::Task => self.task_key(k.code),
        }
    }

    /// The keys of every screen but the reply box.
    fn global_key(&mut self, code: KeyCode) -> Option<Vec<Effect>> {
        let fx = match code {
            KeyCode::Char('q') => {
                self.quit = true;
                vec![]
            }
            KeyCode::Char('1' | 'i') => self.show(Screen::Inbox),
            KeyCode::Char('2' | 'b') => self.show(Screen::Board),
            KeyCode::Char('3' | 'c') => self.show(Screen::Chats),
            KeyCode::Char('r') => self.reads(self.screen),
            _ => return None,
        };
        Some(fx)
    }

    fn list_key(&mut self, code: KeyCode, board: bool) -> Vec<Effect> {
        let rows = if board {
            &mut self.board.rows
        } else {
            &mut self.inbox
        };
        match code {
            KeyCode::Down | KeyCode::Char('j') => rows.step(1),
            KeyCode::Up | KeyCode::Char('k') => rows.step(-1),
            KeyCode::PageDown => rows.step(page()),
            KeyCode::PageUp => rows.step(-page()),
            KeyCode::Home | KeyCode::Char('g') => rows.jump(false),
            KeyCode::End | KeyCode::Char('G') => rows.jump(true),
            KeyCode::Enter => {
                if let Some(id) = rows.task().map(|t| t.id.clone()) {
                    return self.open_task(id);
                }
            }
            KeyCode::Char(']') if board => return self.switch_project(1),
            KeyCode::Char('[') if board => return self.switch_project(-1),
            _ => {}
        }
        vec![]
    }

    /// Shows the next (or previous) project's board; "every project"
    /// comes before the first.
    fn switch_project(&mut self, delta: isize) -> Vec<Effect> {
        let b = &mut self.board;
        let n = b.projects.len() + 1;
        let at = b
            .project
            .as_ref()
            .and_then(|p| b.projects.iter().position(|x| x == p))
            .map_or(0, |i| i + 1);
        let to = (at.cast_signed() + delta)
            .rem_euclid(n.cast_signed())
            .cast_unsigned();
        b.project = to.checked_sub(1).map(|i| b.projects[i].clone());
        b.rows = super::rows::Rows::default();
        vec![Effect::LoadBoard(b.project.clone())]
    }

    fn chats_key(&mut self, code: KeyCode) -> Vec<Effect> {
        let c = &mut self.chats;
        match code {
            KeyCode::Down | KeyCode::Char('j') => {
                c.selected = (c.selected + 1).min(c.projects.len());
            }
            KeyCode::Up | KeyCode::Char('k') => c.selected = c.selected.saturating_sub(1),
            KeyCode::Enter => {
                let chat = match c.selected.checked_sub(1) {
                    None => Chat::Global,
                    Some(i) => Chat::Project(c.projects[i].clone()),
                };
                return vec![Effect::OpenChat(chat)];
            }
            _ => {}
        }
        vec![]
    }

    fn task_key(&mut self, code: KeyCode) -> Vec<Effect> {
        if matches!(code, KeyCode::Esc | KeyCode::Backspace) {
            return self.show(self.back);
        }
        let new_key = self.new_key;
        let Some(t) = self.task.as_mut() else {
            return vec![];
        };
        let has_runs = !t.runs.is_empty();
        match code {
            KeyCode::Up | KeyCode::Char('k') => t.scroll_by(1),
            KeyCode::Down | KeyCode::Char('j') => t.scroll_by(-1),
            KeyCode::PageUp => t.scroll_by(page()),
            KeyCode::PageDown => t.scroll_by(-page()),
            KeyCode::End | KeyCode::Char('G') => t.scroll_to_tail(),
            KeyCode::Tab if has_runs => {
                t.focus = if t.focus == Focus::Thread {
                    Focus::Run
                } else {
                    Focus::Thread
                };
            }
            KeyCode::Char('a' | 'm') if !t.open_compose(new_key()) => {
                self.status = "this task takes no message".into();
            }
            _ => {}
        }
        vec![]
    }

    fn compose_key(&mut self, k: KeyEvent) -> Vec<Effect> {
        let Some(t) = self.task.as_mut() else {
            return vec![];
        };
        let Some(c) = t.compose.as_mut() else {
            return vec![];
        };
        if c.sending {
            return vec![];
        }
        match k.code {
            KeyCode::Esc => t.compose = None,
            KeyCode::Tab => t.cycle_mode(),
            KeyCode::Enter if k.modifiers.contains(KeyModifiers::ALT) => c.text.push('\n'),
            KeyCode::Char('j') if k.modifiers.contains(KeyModifiers::CONTROL) => c.text.push('\n'),
            KeyCode::Enter => return self.send(),
            KeyCode::Backspace => {
                c.text.pop();
            }
            KeyCode::Char(ch) => c.text.push(ch),
            _ => {}
        }
        vec![]
    }

    /// Sends the reply box's text in its mode, under its key; a new key
    /// when the text or mode differs from what the key was sent with, so
    /// an edit after a failure is not dropped as the first send's duplicate.
    fn send(&mut self) -> Vec<Effect> {
        let new_key = self.new_key;
        let Some(t) = self.task.as_mut() else {
            return vec![];
        };
        let (Some(id), Some(mode)) = (
            t.gordon_id().map(str::to_owned),
            t.compose_mode().map(str::to_owned),
        ) else {
            return vec![];
        };
        let generation = t.generation;
        let Some(c) = t.compose.as_mut() else {
            return vec![];
        };
        let text = c.text.trim().to_string();
        if text.is_empty() {
            return vec![];
        }
        let attempt = (text.clone(), c.mode);
        if c.sent.as_ref().is_some_and(|s| *s != attempt) {
            c.key = new_key();
        }
        c.sent = Some(attempt);
        c.sending = true;
        self.status = format!("sending {}…", mode.to_ascii_lowercase());
        vec![Effect::Send {
            generation,
            id,
            key: c.key.clone(),
            mode,
            text,
        }]
    }
}

fn page() -> isize {
    PAGE_LINES.cast_signed()
}

#[cfg(test)]
#[path = "keys_test.rs"]
mod tests;
