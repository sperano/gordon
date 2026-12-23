//! The schema's types this client reads, as gqlgen writes them (IDs are
//! strings, enums their upper-case names). Enums stay strings, so a value
//! a newer Gordon adds is shown rather than refused.

use serde::Deserialize;
use serde_json::Value;

/// A task's typed fields (`TaskSummary`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct TaskSummary {
    pub id: String,
    pub project: String,
    pub title: String,
    pub status: String,
    pub mode: String,
    #[serde(default)]
    pub agent: Option<String>,
    #[serde(default)]
    pub updated_at: String,
}

/// The inbox page (`Inbox`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Inbox {
    pub waiting_on_you: Vec<TaskSummary>,
    pub awaiting_approval: Vec<TaskSummary>,
    pub ready_to_merge: Vec<TaskSummary>,
    pub review: Vec<TaskSummary>,
}

/// One status column of the board (`BoardColumn`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct BoardColumn {
    pub status: String,
    pub total: u32,
    pub tasks: Vec<TaskSummary>,
}

/// The tasks awaiting the owner's go (`BoardLane`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct BoardLane {
    pub total: u32,
    pub tasks: Vec<TaskSummary>,
}

/// The board of one project, or of every project (`Board`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Board {
    #[serde(default)]
    pub project: Option<String>,
    pub columns: Vec<BoardColumn>,
    pub needs_approval: BoardLane,
}

/// A pull request of a task (`PullRequest`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct PullRequest {
    pub repository: String,
    pub number: u64,
    pub url: String,
}

/// A transcript entry (`TranscriptEntry`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct TranscriptEntry {
    pub id: String,
    pub at: String,
    pub source: String,
    pub kind: String,
    pub author: String,
    #[serde(default)]
    pub detail: String,
    #[serde(default, rename = "ref")]
    pub reference: String,
    #[serde(default)]
    pub body: String,
    #[serde(default)]
    pub key: Option<String>,
}

/// A page of a transcript (`TranscriptPage`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct TranscriptPage {
    pub entries: Vec<TranscriptEntry>,
    #[serde(default)]
    pub next: Option<String>,
}

/// The task page (`Task`), with the first page of its transcript.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Task {
    pub id: String,
    pub project: String,
    pub title: String,
    pub status: String,
    pub mode: String,
    #[serde(default)]
    pub agent: Option<String>,
    pub kind: String,
    pub message_modes: Vec<String>,
    #[serde(default)]
    pub description: Option<String>,
    #[serde(default)]
    pub description_format: String,
    #[serde(default)]
    pub pull_requests: Vec<PullRequest>,
    pub transcript: TranscriptPage,
}

/// A run stream's header (`RunStream`), sent again whenever it changes.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct RunStream {
    pub task_uid: String,
    pub run_name: String,
    #[serde(default)]
    pub events: u64,
    #[serde(default)]
    pub ended: String,
}

/// One event of a followed run: Lucarne's event as stored.
#[derive(Debug, Clone, PartialEq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct RunEventData {
    pub task_uid: String,
    pub pos: String,
    pub event: Value,
}

/// An ask's reply while its Session's turn still streams it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Draft {
    pub key: String,
    pub author: String,
    pub body: String,
    #[serde(default)]
    pub at: String,
}

/// A stored command (`CommandReceipt`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct CommandReceipt {
    pub task: String,
    pub command: String,
    pub duplicate: bool,
}

/// A project's chat task (`ProjectChat`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct ProjectChat {
    pub id: String,
    pub project: String,
    pub session: String,
    pub variant: String,
}

/// The global chat task (`GlobalChat`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct GlobalChat {
    pub id: String,
}
