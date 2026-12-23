//! Follows a task's event stream (`GET /api/tasks/{id}/events`): its
//! summary, transcript entries, followed runs' output and ask drafts,
//! resumed from the last event id over every reconnection.

pub mod decode;
pub mod policy;

use std::time::Duration;

use eventsource_stream::Eventsource;
use futures_util::StreamExt;
use tokio::sync::mpsc;

use crate::api::{self, ApiError, Client};
pub use decode::Event;
use policy::{Backoff, EventGuard, Next};

/// Where the stream stands, for the status line.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Status {
    Connecting,
    Open,
    /// Failed; the next attempt starts after wait.
    Retrying {
        wait: Duration,
        reason: String,
    },
    /// Ended for good.
    Stopped(String),
}

/// What the stream tells its reader.
#[derive(Debug, Clone, PartialEq)]
pub enum Update {
    Event(Event),
    Status(Status),
}

/// How one connection ended.
enum Ended {
    /// event reconnect, a planned close.
    Planned,
    /// event gone: the task disappeared.
    Gone,
    /// The connection broke or the server closed it unannounced.
    Broken(String),
    /// An event this client cannot read: following on would skip it.
    Unreadable(String),
    /// The server refused to open it.
    Refused(ApiError),
    /// The reader went away.
    Dropped,
}

/// Follows task's stream from cursor (the last entry or event id read,
/// None for the start), sending every event and status change to tx,
/// until the task is gone, an event cannot be read, a refusal no retry
/// lifts, or tx closes.
pub async fn follow(
    client: Client,
    task: String,
    cursor: Option<String>,
    tx: mpsc::Sender<Update>,
) {
    follow_with(client, task, cursor, tx, tokio::time::sleep).await;
}

/// follow, waiting between attempts with wait (tests pass one that
/// records the waits and returns at once).
pub async fn follow_with<W, F>(
    client: Client,
    task: String,
    cursor: Option<String>,
    tx: mpsc::Sender<Update>,
    wait_for: W,
) where
    W: Fn(Duration) -> F,
    F: Future<Output = ()>,
{
    let mut cursor = cursor;
    let mut backoff = Backoff::default();
    loop {
        if tx.send(Update::Status(Status::Connecting)).await.is_err() {
            return;
        }
        let ended = connect(&client, &task, &mut cursor, &mut backoff, &tx).await;
        let (next, reason) = match ended {
            Ended::Dropped => return,
            Ended::Planned => (Next::Retry(backoff.planned()), None),
            Ended::Gone => (Next::Stop("the task is gone".into()), None),
            Ended::Unreadable(why) => (Next::Stop(why), None),
            Ended::Broken(why) => (Next::Retry(backoff.failed(None)), Some(why)),
            Ended::Refused(e) => (policy::after_refusal(&e, &mut backoff), Some(e.to_string())),
        };
        let wait = match next {
            Next::Stop(why) => {
                let _ = tx.send(Update::Status(Status::Stopped(why))).await;
                return;
            }
            Next::Retry(wait) => wait,
        };
        if let Some(reason) = reason {
            let status = Status::Retrying { wait, reason };
            if tx.send(Update::Status(status)).await.is_err() {
                return;
            }
        }
        (wait_for)(wait).await;
    }
}

/// One connection: opens it and forwards its events until it ends.
async fn connect(
    client: &Client,
    task: &str,
    cursor: &mut Option<String>,
    backoff: &mut Backoff,
    tx: &mpsc::Sender<Update>,
) -> Ended {
    let resp = match client.task_events(task, cursor.as_deref()).send().await {
        Ok(r) => r,
        Err(e) => return Ended::Broken(api::transport(e).to_string()),
    };
    if !resp.status().is_success() {
        return Ended::Refused(api::refused(resp).await);
    }
    backoff.opened();
    if tx.send(Update::Status(Status::Open)).await.is_err() {
        return Ended::Dropped;
    }
    let mut guard = EventGuard::default();
    let bytes = resp.bytes_stream().map(move |chunk| match chunk {
        Ok(b) if guard.feed(&b) => Ok(b),
        Ok(_) => Err(format!(
            "an event larger than {} bytes",
            policy::MAX_EVENT_BYTES
        )),
        Err(e) => Err(api::transport(e).to_string()),
    });
    let mut events = bytes.eventsource();
    while let Some(item) = events.next().await {
        let ev = match item {
            Ok(ev) => ev,
            Err(e) => return Ended::Broken(e.to_string()),
        };
        let decoded = match decode::decode(&ev.event, &ev.data) {
            Ok(d) => d,
            Err(why) => return Ended::Unreadable(why),
        };
        if !ev.id.is_empty() {
            *cursor = Some(ev.id.clone());
        }
        match decoded {
            Some(Event::Reconnect) => return Ended::Planned,
            Some(Event::Gone) => return Ended::Gone,
            Some(event) => {
                if tx.send(Update::Event(event)).await.is_err() {
                    return Ended::Dropped;
                }
            }
            None => {}
        }
    }
    Ended::Broken("the stream closed".into())
}

#[cfg(test)]
#[path = "mod_test.rs"]
mod tests;
