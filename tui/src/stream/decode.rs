//! The task stream's events (internal/webapi/stream.go in Gordon),
//! decoded from their name and JSON data.

use serde::de::DeserializeOwned;

use crate::api::model::{Draft, RunEventData, RunStream, TaskSummary, TranscriptEntry};

/// The stream's event names.
pub const EVENT_TASK: &str = "task";
pub const EVENT_ENTRY: &str = "entry";
pub const EVENT_RUN: &str = "run";
pub const EVENT_RUN_EVENT: &str = "run-event";
pub const EVENT_DRAFT: &str = "draft";
pub const EVENT_RECONNECT: &str = "reconnect";
pub const EVENT_GONE: &str = "gone";

/// One event the task stream sent.
#[allow(clippy::enum_variant_names)]
#[derive(Debug, Clone, PartialEq)]
pub enum Event {
    /// The task's summary, again whenever a field changes.
    Task(TaskSummary),
    /// A transcript entry.
    Entry(TranscriptEntry),
    /// A followed run's header, again whenever it changes.
    Run(RunStream),
    /// One stored event of a followed run.
    RunEvent(RunEventData),
    /// An ask's reply while its turn streams, again whenever it grows.
    Draft(Draft),
    /// A planned close: reconnect, without telling the user.
    Reconnect,
    /// The task is gone: stop.
    Gone,
}

/// The event named name with data; None for a name this client does not
/// know (a newer Gordon's), an error for data it cannot read.
pub fn decode(name: &str, data: &str) -> Result<Option<Event>, String> {
    let event = match name {
        EVENT_TASK => Event::Task(json(name, data)?),
        EVENT_ENTRY => Event::Entry(json(name, data)?),
        EVENT_RUN => Event::Run(json(name, data)?),
        EVENT_RUN_EVENT => Event::RunEvent(json(name, data)?),
        EVENT_DRAFT => Event::Draft(json(name, data)?),
        EVENT_RECONNECT => Event::Reconnect,
        EVENT_GONE => Event::Gone,
        _ => return Ok(None),
    };
    Ok(Some(event))
}

fn json<T: DeserializeOwned>(name: &str, data: &str) -> Result<T, String> {
    serde_json::from_str(data).map_err(|e| format!("unreadable {name} event: {e}"))
}

#[cfg(test)]
#[path = "decode_test.rs"]
mod tests;
