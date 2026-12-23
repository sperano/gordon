//! The task page's state: the task read over GraphQL, then kept live by
//! its event stream (entries, the summary, the followed runs, the ask
//! drafts), and the reply box.

use std::cell::Cell;
use std::collections::{BTreeMap, HashSet};

use crate::api::model::{Draft, RunEventData, RunStream, Task, TaskSummary, TranscriptEntry};
use crate::runevent;
use crate::stream::{Event, Status};

/// The most lines a run pane keeps: the oldest go first.
pub const MAX_RUN_LINES: usize = 2000;
/// The most runs a page keeps: the stream follows at most eight.
pub const MAX_RUNS: usize = 8;
/// The mode the reply box opens in when the task takes it: the ask lane.
pub const DEFAULT_MODE: &str = "ASK";

/// A followed run's pane.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RunPane {
    pub uid: String,
    pub name: String,
    pub ended: String,
    pub lines: Vec<runevent::Line>,
    /// The newest event position shown: an event at or below it again
    /// (a replay after a reconnection) is not.
    last_pos: u64,
}

/// Which part of the page the scroll keys move.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Focus {
    Thread,
    Run,
}

/// The reply box.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Compose {
    pub text: String,
    /// The index of the mode in the task's message modes.
    pub mode: usize,
    /// The idempotency key of the box's next new send, or of its last.
    pub key: String,
    /// Every text and mode sent since the box opened whose answer was lost,
    /// with its key: a retry of any of them reuses its key, so a send that
    /// may have been recorded is decided once; another text or mode takes
    /// a new key, so an edit is not dropped as a duplicate. A refusal
    /// drops its attempt.
    pub sent: Vec<Attempt>,
    /// A send in flight.
    pub sending: bool,
}

/// A send whose answer was lost: what was sent, under which key.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Attempt {
    pub text: String,
    pub mode: usize,
    pub key: String,
}

impl Compose {
    /// The key a send of text in mode goes under: the key of an earlier
    /// attempt of the same text and mode, else the box's key while no
    /// attempt took it, else a new one. The attempt is recorded.
    pub fn key_for(&mut self, text: &str, mode: usize, new_key: fn() -> String) -> String {
        if let Some(a) = self.sent.iter().find(|a| a.text == text && a.mode == mode) {
            self.key = a.key.clone();
            return self.key.clone();
        }
        if self.sent.iter().any(|a| a.key == self.key) {
            self.key = new_key();
        }
        self.sent.push(Attempt {
            text: text.to_owned(),
            mode,
            key: self.key.clone(),
        });
        self.key.clone()
    }

    /// The send under the box's key was refused: nothing was recorded, so
    /// its attempt is dropped and the next send takes a new key.
    pub fn refused(&mut self, new_key: fn() -> String) {
        let key = std::mem::replace(&mut self.key, new_key());
        self.sent.retain(|a| a.key != key);
    }
}

/// One open task page.
#[derive(Debug, Clone, PartialEq)]
pub struct TaskView {
    /// The id the page was opened with (the board's, the inbox's).
    pub id: String,
    /// The page's generation: answers for an older page are dropped.
    pub generation: u64,
    pub task: Option<Task>,
    /// The summary the stream last sent, which supersedes the task's own
    /// fields.
    pub summary: Option<TaskSummary>,
    pub entries: Vec<TranscriptEntry>,
    seen: HashSet<String>,
    /// The transcript is longer than the pages read.
    pub truncated: bool,
    pub runs: Vec<RunPane>,
    /// The asks' replies still streaming, by key.
    pub drafts: BTreeMap<String, Draft>,
    pub stream: Option<Status>,
    /// Lines scrolled up from the bottom of each pane: 0 follows the tail.
    pub thread_scroll: usize,
    pub run_scroll: usize,
    /// The most lines each pane scrolls up, as last drawn (its lines past
    /// its height): the scroll keys stop there. Written by the view.
    pub thread_max: Cell<usize>,
    pub run_max: Cell<usize>,
    /// The read found no such task: the page shows that, not the task
    /// read before.
    pub gone: bool,
    pub focus: Focus,
    pub compose: Option<Compose>,
}

impl TaskView {
    /// A page for task id, not read yet.
    pub fn new(id: String, generation: u64) -> Self {
        Self {
            id,
            generation,
            task: None,
            summary: None,
            entries: Vec::new(),
            seen: HashSet::new(),
            truncated: false,
            runs: Vec::new(),
            drafts: BTreeMap::new(),
            stream: None,
            thread_scroll: 0,
            run_scroll: 0,
            thread_max: Cell::new(0),
            run_max: Cell::new(0),
            gone: false,
            focus: Focus::Thread,
            compose: None,
        }
    }

    /// The task read: its transcript replaces the entries; the stream
    /// resumes after the last.
    pub fn loaded(&mut self, mut task: Task, truncated: bool) {
        self.entries.clear();
        self.seen.clear();
        for e in std::mem::take(&mut task.transcript.entries) {
            self.push_entry(e);
        }
        self.truncated = truncated;
        self.gone = false;
        self.task = Some(task);
    }

    /// The cursor the stream opens after: the last entry read.
    pub fn cursor(&self) -> Option<String> {
        self.entries.last().map(|e| e.id.clone())
    }

    /// Applies one stream event.
    pub fn apply(&mut self, event: Event) {
        match event {
            Event::Task(s) => self.summary = Some(s),
            Event::Entry(e) => self.push_entry(e),
            Event::Run(h) => self.run_header(h),
            Event::RunEvent(e) => self.run_event(&e),
            Event::Draft(d) => {
                self.drafts.insert(d.key.clone(), d);
            }
            Event::Reconnect | Event::Gone => {}
        }
    }

    /// Adds e unless it is there already; its reply's draft goes.
    fn push_entry(&mut self, e: TranscriptEntry) {
        if !self.seen.insert(e.id.clone()) {
            return;
        }
        if let Some(k) = &e.key {
            self.drafts.remove(k);
        }
        self.entries.push(e);
    }

    fn run_header(&mut self, h: RunStream) {
        if let Some(p) = self.runs.iter_mut().find(|p| p.uid == h.task_uid) {
            p.ended = h.ended;
            return;
        }
        self.runs.push(RunPane {
            uid: h.task_uid,
            name: h.run_name,
            ended: h.ended,
            lines: Vec::new(),
            last_pos: 0,
        });
        if self.runs.len() > MAX_RUNS {
            self.runs.remove(0);
        }
    }

    fn run_event(&mut self, e: &RunEventData) {
        let Some(p) = self.runs.iter_mut().find(|p| p.uid == e.task_uid) else {
            return;
        };
        let Ok(pos) = e.pos.parse::<u64>() else {
            return;
        };
        if pos <= p.last_pos {
            return;
        }
        p.last_pos = pos;
        if let Some(line) = runevent::line(&e.event) {
            p.lines.push(line);
            if p.lines.len() > MAX_RUN_LINES {
                let over = p.lines.len() - MAX_RUN_LINES;
                p.lines.drain(..over);
            }
        }
    }

    /// Scrolls the focused pane up by lines (down when negative), within
    /// its content as last drawn.
    pub fn scroll_by(&mut self, lines: isize) {
        let (scroll, max) = match self.focus {
            Focus::Thread => (&mut self.thread_scroll, self.thread_max.get()),
            Focus::Run => (&mut self.run_scroll, self.run_max.get()),
        };
        *scroll = scroll.saturating_add_signed(lines).min(max);
    }

    /// Follows the focused pane's tail again.
    pub fn scroll_to_tail(&mut self) {
        match self.focus {
            Focus::Thread => self.thread_scroll = 0,
            Focus::Run => self.run_scroll = 0,
        }
    }

    /// The modes the reply box offers: the task's.
    pub fn modes(&self) -> &[String] {
        self.task
            .as_ref()
            .map_or(&[], |t| t.message_modes.as_slice())
    }

    /// Opens the reply box in the ask mode when the task takes it, else
    /// its first mode; false when it takes no message.
    pub fn open_compose(&mut self, key: String) -> bool {
        if self.compose.is_some() {
            return true;
        }
        let modes = self.modes();
        if modes.is_empty() {
            return false;
        }
        let mode = modes.iter().position(|m| m == DEFAULT_MODE).unwrap_or(0);
        self.compose = Some(Compose {
            text: String::new(),
            mode,
            key,
            sent: Vec::new(),
            sending: false,
        });
        true
    }

    /// The reply box's mode.
    pub fn compose_mode(&self) -> Option<&str> {
        let c = self.compose.as_ref()?;
        self.modes().get(c.mode).map(String::as_str)
    }

    /// The next mode of the reply box.
    pub fn cycle_mode(&mut self) {
        let n = self.modes().len();
        if let Some(c) = self.compose.as_mut().filter(|_| n > 0) {
            c.mode = (c.mode + 1) % n;
        }
    }

    /// The live title, status and agent: the stream's summary over the read.
    pub fn header(&self) -> Option<(String, String, String, String)> {
        let t = self.task.as_ref()?;
        let (title, status, mode, agent) = match &self.summary {
            Some(s) => (&s.title, &s.status, &s.mode, &s.agent),
            None => (&t.title, &t.status, &t.mode, &t.agent),
        };
        Some((
            title.clone(),
            status.clone(),
            mode.clone(),
            agent.clone().unwrap_or_default(),
        ))
    }

    /// The task's Gordon id once read.
    pub fn gordon_id(&self) -> Option<&str> {
        self.task.as_ref().map(|t| t.id.as_str())
    }
}

#[cfg(test)]
#[path = "thread_test.rs"]
mod tests;
