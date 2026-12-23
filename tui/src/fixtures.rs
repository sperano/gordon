//! Values the tests build their pages from.

use crate::api::model::{Task, TaskSummary, TranscriptEntry, TranscriptPage};
use crate::app::{App, Msg};

pub const TOKEN: &str = "gordon_pat_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ";

pub fn summary(id: &str, title: &str) -> TaskSummary {
    TaskSummary {
        id: id.into(),
        project: "gordon".into(),
        title: title.into(),
        status: "WAITING_ON_YOU".into(),
        mode: "DO".into(),
        agent: Some("claude-opus".into()),
        updated_at: "2026-12-23T10:00:00Z".into(),
    }
}

pub fn entry(id: &str, kind: &str, body: &str, key: Option<&str>) -> TranscriptEntry {
    TranscriptEntry {
        id: id.into(),
        at: "2026-12-23T10:00:00Z".into(),
        source: "gordon".into(),
        kind: kind.into(),
        author: "owner".into(),
        detail: String::new(),
        reference: String::new(),
        body: body.into(),
        key: key.map(str::to_owned),
    }
}

pub fn task(id: &str, modes: &[&str], entries: Vec<TranscriptEntry>) -> Task {
    Task {
        id: id.into(),
        project: "gordon".into(),
        title: "Rust TUI".into(),
        status: "RUNNING".into(),
        mode: "DO".into(),
        agent: Some("claude-opus".into()),
        kind: "TASK".into(),
        message_modes: modes.iter().map(|m| (*m).to_string()).collect(),
        description: Some("GraphQL for views".into()),
        description_format: "MARKDOWN".into(),
        pull_requests: vec![],
        transcript: TranscriptPage {
            entries,
            next: None,
        },
    }
}

/// task as the GraphQL answer's JSON.
pub fn task_json(
    id: &str,
    modes: &[&str],
    entries: &[(&str, &str)],
    next: Option<&str>,
) -> serde_json::Value {
    let entries: Vec<serde_json::Value> = entries
        .iter()
        .map(|(id, body)| {
            serde_json::json!({"id": id, "at": "2026-12-23T10:00:00Z", "source": "gordon", "kind": "comment",
                "author": "owner", "detail": "", "ref": "", "body": body, "key": null})
        })
        .collect();
    serde_json::json!({"id": id, "project": "gordon", "title": "Rust TUI", "status": "RUNNING", "mode": "DO",
        "agent": "claude-opus", "kind": "TASK", "messageModes": modes, "description": null,
        "descriptionFormat": "MARKDOWN", "pullRequests": [],
        "transcript": {"entries": entries, "next": next}})
}

pub fn fixed_key() -> String {
    "key-1".into()
}

pub fn app() -> App {
    App::new("gordon.example".into(), fixed_key).0
}

/// app on task 151's page, read, with modes.
pub fn on_task(modes: &[&str]) -> App {
    let mut a = app();
    a.open_task("151".into());
    let g = a.task.as_ref().unwrap().generation;
    a.update(Msg::Task(
        g,
        Ok(Some((
            task("151", modes, vec![entry("7", "comment", "hi", None)]),
            false,
        ))),
    ));
    a
}

/// A client of the fake server at uri.
pub fn client(uri: &str) -> crate::api::Client {
    let server = crate::config::Server::parse(uri, false).unwrap();
    crate::api::Client::new(server, crate::config::Token::parse(TOKEN).unwrap()).unwrap()
}

/// A GraphQL answer carrying data.
pub fn data(v: &serde_json::Value) -> wiremock::ResponseTemplate {
    wiremock::ResponseTemplate::new(200).set_body_json(serde_json::json!({ "data": v }))
}

/// An event stream answer of body.
pub fn sse(body: &str) -> wiremock::ResponseTemplate {
    wiremock::ResponseTemplate::new(200)
        .insert_header("content-type", "text/event-stream")
        .set_body_string(body.to_string())
}
