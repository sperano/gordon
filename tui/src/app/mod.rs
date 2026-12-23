//! The client's state and how it changes: every key and every answer is
//! a message to `App`, which answers the effects to run (reads, the
//! stream, sends). No I/O happens here, so all of it is tested directly.

pub mod keys;
pub mod rows;
pub mod thread;

use crate::api::ApiError;
use crate::api::model::{Board, CommandReceipt, Inbox, Task};
use crate::stream::Update;
use rows::Rows;
use thread::TaskView;

/// The screens.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Screen {
    Inbox,
    Board,
    Chats,
    Task,
}

/// The chats screen: the global chat, then each project with an ask Session.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Chats {
    pub projects: Vec<String>,
    /// 0 is the global chat, i+1 the project projects[i].
    pub selected: usize,
}

/// The board screen: the project shown (None: every project) and its rows.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct BoardView {
    pub projects: Vec<String>,
    pub project: Option<String>,
    pub rows: Rows,
}

/// A chat to open.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Chat {
    Global,
    Project(String),
}

/// An answer or a tick.
#[derive(Debug)]
pub enum Msg {
    Inbox(Result<Inbox, ApiError>),
    Board(Option<String>, Result<Board, ApiError>),
    Projects(Result<Vec<String>, ApiError>),
    ChatProjects(Result<Vec<String>, ApiError>),
    /// A chat's task id, to open.
    ChatOpened(Result<String, ApiError>),
    Task(u64, Result<Option<(Task, bool)>, ApiError>),
    Stream(u64, Update),
    Sent(u64, Result<CommandReceipt, ApiError>),
    /// The refresh clock: the inbox and the board have no stream.
    Refresh,
}

/// Work for the runtime.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Effect {
    LoadInbox,
    LoadBoard(Option<String>),
    LoadProjects,
    LoadChatProjects,
    OpenChat(Chat),
    LoadTask {
        id: String,
        generation: u64,
    },
    /// Follow task id's stream after cursor, ending any stream followed.
    Follow {
        id: String,
        cursor: Option<String>,
        generation: u64,
    },
    /// End the stream followed.
    StopFollow,
    Send {
        generation: u64,
        id: String,
        key: String,
        mode: String,
        text: String,
    },
}

/// The client's state.
#[derive(Debug)]
pub struct App {
    pub host: String,
    pub screen: Screen,
    /// The screen the task page goes back to.
    pub back: Screen,
    pub inbox: Rows,
    pub board: BoardView,
    pub chats: Chats,
    pub task: Option<TaskView>,
    /// The last thing worth telling: an error, a send's receipt.
    pub status: String,
    pub quit: bool,
    generation: u64,
    new_key: fn() -> String,
}

impl App {
    /// The app on the inbox, and the reads it starts with. new_key makes
    /// the reply box's idempotency keys.
    pub fn new(host: String, new_key: fn() -> String) -> (Self, Vec<Effect>) {
        let app = Self {
            host,
            screen: Screen::Inbox,
            back: Screen::Inbox,
            inbox: Rows::default(),
            board: BoardView::default(),
            chats: Chats::default(),
            task: None,
            status: String::new(),
            quit: false,
            generation: 0,
            new_key,
        };
        (app, vec![Effect::LoadInbox])
    }

    /// Applies an answer.
    pub fn update(&mut self, msg: Msg) -> Vec<Effect> {
        match msg {
            Msg::Inbox(r) => {
                if let Some(i) = self.ok(r) {
                    self.inbox.replace(rows::inbox_rows(&i));
                }
                vec![]
            }
            Msg::Board(project, r) => {
                if let Some(b) = self.ok(r).filter(|_| project == self.board.project) {
                    self.board.rows.replace(rows::board_rows(&b));
                }
                vec![]
            }
            Msg::Projects(r) => {
                if let Some(p) = self.ok(r) {
                    self.board.projects = p;
                }
                vec![]
            }
            Msg::ChatProjects(r) => {
                if let Some(p) = self.ok(r) {
                    self.chats.projects = p;
                    self.chats.selected = self.chats.selected.min(self.chats.projects.len());
                }
                vec![]
            }
            Msg::ChatOpened(r) => self.ok(r).map_or(vec![], |id| self.open_task(id)),
            Msg::Task(g, r) => self.task_read(g, r),
            Msg::Stream(g, u) => {
                self.stream_update(g, u);
                vec![]
            }
            Msg::Sent(g, r) => {
                self.sent(g, &r);
                vec![]
            }
            Msg::Refresh => self.refresh(),
        }
    }

    /// r's value, or None with its error told.
    fn ok<T>(&mut self, r: Result<T, ApiError>) -> Option<T> {
        r.map_err(|e| self.status = e.to_string()).ok()
    }

    /// Goes to screen, with the reads it needs.
    pub fn show(&mut self, screen: Screen) -> Vec<Effect> {
        let mut fx = Vec::new();
        if self.screen == Screen::Task && screen != Screen::Task {
            self.task = None;
            fx.push(Effect::StopFollow);
        }
        self.screen = screen;
        fx.extend(self.reads(screen));
        fx
    }

    fn reads(&self, screen: Screen) -> Vec<Effect> {
        match screen {
            Screen::Inbox => vec![Effect::LoadInbox],
            Screen::Board => vec![
                Effect::LoadProjects,
                Effect::LoadBoard(self.board.project.clone()),
            ],
            Screen::Chats => vec![Effect::LoadChatProjects],
            Screen::Task => self
                .task
                .as_ref()
                .map(|t| {
                    vec![Effect::LoadTask {
                        id: t.id.clone(),
                        generation: t.generation,
                    }]
                })
                .unwrap_or_default(),
        }
    }

    fn refresh(&self) -> Vec<Effect> {
        match self.screen {
            Screen::Inbox | Screen::Board => self.reads(self.screen),
            Screen::Chats | Screen::Task => vec![],
        }
    }

    /// Opens task id's page; the screen it was opened from is where Esc
    /// goes back to.
    pub fn open_task(&mut self, id: String) -> Vec<Effect> {
        if self.screen != Screen::Task {
            self.back = self.screen;
        }
        self.generation += 1;
        self.task = Some(TaskView::new(id.clone(), self.generation));
        self.screen = Screen::Task;
        self.status.clear();
        vec![
            Effect::StopFollow,
            Effect::LoadTask {
                id,
                generation: self.generation,
            },
        ]
    }

    /// The open page of generation g.
    fn page(&mut self, g: u64) -> Option<&mut TaskView> {
        self.task.as_mut().filter(|t| t.generation == g)
    }

    fn task_read(&mut self, g: u64, r: Result<Option<(Task, bool)>, ApiError>) -> Vec<Effect> {
        let r = match r {
            Ok(r) => r,
            Err(e) => {
                if self.page(g).is_some() {
                    self.status = e.to_string();
                }
                return vec![];
            }
        };
        let Some(page) = self.page(g) else {
            return vec![];
        };
        let Some((task, truncated)) = r else {
            page.gone = true;
            page.task = None;
            page.compose = None;
            self.status = format!("no task {}", page.id);
            return vec![];
        };
        let id = task.id.clone();
        page.loaded(task, truncated);
        vec![Effect::Follow {
            id,
            cursor: page.cursor(),
            generation: g,
        }]
    }

    fn stream_update(&mut self, g: u64, u: Update) {
        let Some(page) = self.page(g) else { return };
        match u {
            Update::Event(e) => page.apply(e),
            Update::Status(s) => page.stream = Some(s),
        }
    }

    /// The answer to a send on page g. A reload that found no task may
    /// have closed the box while the send was in flight: its answer is
    /// still told, without the retry hint, since no box is left to retry.
    fn sent(&mut self, g: u64, r: &Result<CommandReceipt, ApiError>) {
        let new_key = self.new_key;
        let Some(page) = self.page(g) else { return };
        let Some(c) = page.compose.as_mut() else {
            self.status = sent_status(r, false);
            return;
        };
        c.sending = false;
        match r {
            Err(e) if e.is_transient() => {}
            Err(_) => c.refused(new_key),
            Ok(_) => page.compose = None,
        }
        self.status = sent_status(r, true);
    }
}

/// The status line telling a send's answer; can_retry says whether a box
/// is left for Enter to resend.
fn sent_status(r: &Result<CommandReceipt, ApiError>, can_retry: bool) -> String {
    match r {
        Err(e) if e.is_transient() && can_retry => format!("not sent ({e}): Enter retries"),
        Err(e) if e.is_transient() => format!("not sent ({e})"),
        Err(e) => format!("refused: {e}"),
        Ok(receipt) => {
            let verb = if receipt.duplicate {
                "already sent"
            } else {
                "sent"
            };
            format!("{} {verb}", receipt.command)
        }
    }
}

#[cfg(test)]
#[path = "mod_test.rs"]
mod tests;
