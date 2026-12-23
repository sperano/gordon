//! The ask lane from a shell: `gordon-tui ask` sends one question to a
//! task (or a chat), prints the reply as its Session streams it, and
//! exits once the reply is recorded.

use std::io::Write;
use std::time::Duration;

use tokio::sync::mpsc;

use crate::api::model::TranscriptEntry;
use crate::api::{ApiError, Client, ops};
use crate::app::Chat;
use crate::stream::{self, Event, Status, Update};
use crate::text::printable;

/// The mode an ask is sent in.
pub const ASK_MODE: &str = "ASK";
/// How long the reply is waited for by default: a turn's timeout is
/// minutes, not hours.
pub const DEFAULT_TIMEOUT: Duration = Duration::from_secs(600);
/// The key prefix of an ask's reply and its draft (internal/asklane).
pub const REPLY_PREFIX: &str = "ask/";
const STREAM_QUEUE: usize = 256;

/// Where the question goes.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Target {
    Task(String),
    Chat(Chat),
}

/// How an ask ended.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum AskError {
    #[error(transparent)]
    Api(#[from] ApiError),
    #[error("no task {0}")]
    NoTask(String),
    #[error("task {task} takes no ask (it takes: {modes})")]
    NoAsk { task: String, modes: String },
    #[error("Gordon refused the ask: {0}")]
    Refused(String),
    #[error("the stream ended before the reply: {0}")]
    Stopped(String),
    #[error("no reply within {0} s")]
    Timeout(u64),
    #[error("cannot write the reply: {0}")]
    Output(String),
}

/// What the watcher wants written or decided.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Step {
    /// More of the reply.
    Print(String),
    /// The reply is recorded.
    Answered,
    Failed(AskError),
}

/// Follows one ask's thread: the owner's message, then the first reply
/// after it, printed as its drafts grow.
#[derive(Debug)]
pub struct Watcher {
    message_key: String,
    refusal_key: String,
    sent: bool,
    reply_key: Option<String>,
    printed: String,
}

impl Watcher {
    /// A watcher of the message sent on task (its Gordon id) under key.
    pub fn new(task: &str, key: &str) -> Self {
        Self {
            message_key: ops::message_key(task, key),
            refusal_key: ops::refusal_key(task, key),
            sent: false,
            reply_key: None,
            printed: String::new(),
        }
    }

    /// The steps after one stream update.
    pub fn on(&mut self, u: Update) -> Vec<Step> {
        match u {
            Update::Event(Event::Entry(e)) => self.entry(&e),
            Update::Event(Event::Draft(d)) if self.takes(&d.key) => {
                self.reply_key = Some(d.key);
                self.grow(&d.body).into_iter().collect()
            }
            Update::Status(Status::Stopped(why)) => vec![Step::Failed(AskError::Stopped(why))],
            _ => vec![],
        }
    }

    /// Whether key may be the reply: the one followed, else the first ask
    /// reply after the message.
    fn takes(&self, key: &str) -> bool {
        match &self.reply_key {
            Some(k) => k == key,
            None => self.sent && key.starts_with(REPLY_PREFIX),
        }
    }

    fn entry(&mut self, e: &TranscriptEntry) -> Vec<Step> {
        let key = e.key.as_deref().unwrap_or_default();
        if key == self.message_key {
            self.sent = true;
            return vec![];
        }
        if key == self.refusal_key {
            return vec![Step::Failed(AskError::Refused(e.body.trim().to_string()))];
        }
        if e.kind == "agent_reply" && self.takes(key) {
            let mut steps: Vec<Step> = self.grow(&e.body).into_iter().collect();
            steps.push(Step::Answered);
            return steps;
        }
        vec![]
    }

    /// The text of body not printed yet; a body that no longer extends
    /// what was printed (a rewritten draft) is printed whole, on a new line.
    fn grow(&mut self, body: &str) -> Option<Step> {
        let out = match body.strip_prefix(self.printed.as_str()) {
            Some(rest) => rest.to_string(),
            None => format!("\n{body}"),
        };
        self.printed = body.to_string();
        (!out.is_empty()).then_some(Step::Print(out))
    }
}

/// Asks question of target and writes the reply to out as it streams.
pub async fn ask(
    c: &Client,
    target: Target,
    question: &str,
    timeout: Duration,
    out: &mut impl Write,
) -> Result<(), AskError> {
    ask_with_key(c, target, question, timeout, out, &ops::new_key()).await
}

/// ask, sending under key.
async fn ask_with_key(
    c: &Client,
    target: Target,
    question: &str,
    timeout: Duration,
    out: &mut impl Write,
    key: &str,
) -> Result<(), AskError> {
    let id = match target {
        Target::Task(id) => id,
        Target::Chat(Chat::Global) => ops::global_chat(c).await?.id,
        Target::Chat(Chat::Project(p)) => ops::open_project_chat(c, &p).await?.id,
    };
    let (task, _) = ops::task(c, &id)
        .await?
        .ok_or_else(|| AskError::NoTask(id.clone()))?;
    if !task.message_modes.iter().any(|m| m == ASK_MODE) {
        let modes = task.message_modes.join(", ").to_ascii_lowercase();
        return Err(AskError::NoAsk {
            task: task.id,
            modes: if modes.is_empty() {
                "nothing".into()
            } else {
                modes
            },
        });
    }
    let cursor = ops::last_entry(&task.transcript.entries).map(str::to_owned);
    ops::send_message(c, &task.id, key, ASK_MODE, question).await?;
    let watcher = Watcher::new(&task.id, key);
    let watch = watch(c.clone(), task.id.clone(), cursor, watcher, out);
    tokio::time::timeout(timeout, watch)
        .await
        .unwrap_or(Err(AskError::Timeout(timeout.as_secs())))
}

/// Follows the stream with watcher until it decides.
async fn watch(
    c: Client,
    task: String,
    cursor: Option<String>,
    mut w: Watcher,
    out: &mut impl Write,
) -> Result<(), AskError> {
    let (tx, mut rx) = mpsc::channel(STREAM_QUEUE);
    let _follow = AbortOnDrop(tokio::spawn(stream::follow(c, task, cursor, tx)));
    loop {
        let Some(u) = rx.recv().await else {
            return Err(AskError::Stopped("the stream closed".into()));
        };
        if let Some(r) = decide(&mut w, u, out) {
            return r;
        }
    }
}

/// Aborts its task when dropped: on every way out of watch, a timeout's
/// drop of the future included.
struct AbortOnDrop<T>(tokio::task::JoinHandle<T>);

impl<T> Drop for AbortOnDrop<T> {
    fn drop(&mut self) {
        self.0.abort();
    }
}

/// Applies u, writing the reply's printable text: Some once the ask is
/// decided.
fn decide(w: &mut Watcher, u: Update, out: &mut impl Write) -> Option<Result<(), AskError>> {
    for step in w.on(u) {
        match step {
            Step::Print(s) => {
                if let Err(e) = out
                    .write_all(printable(&s).as_bytes())
                    .and_then(|()| out.flush())
                {
                    return Some(Err(AskError::Output(e.to_string())));
                }
            }
            Step::Answered => {
                return Some(writeln!(out).map_err(|e| AskError::Output(e.to_string())));
            }
            Step::Failed(e) => return Some(Err(e)),
        }
    }
    None
}

#[cfg(test)]
#[path = "ask_test.rs"]
mod tests;
