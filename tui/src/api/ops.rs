//! The operations the views run: the selection sets the web app reads
//! (web/src/lib/*.ts in Gordon), trimmed to the fields drawn here.

use serde::Deserialize;
use serde_json::json;

use super::model::{
    Board, CommandReceipt, GlobalChat, Inbox, ProjectChat, Task, TranscriptEntry, TranscriptPage,
};
use super::{ApiError, Client};

/// The fields of a task row.
const SUMMARY_FIELDS: &str = "id project title status mode agent updatedAt";

/// The entries one transcript read returns: this client's own page, a
/// fifth of the web app's (`PAGE_LIMIT` in web/src/lib/thread.ts).
pub const TRANSCRIPT_PAGE: u32 = 200;
/// The most transcript pages a task page reads: five pages, as the web
/// app reads, though of fewer entries.
pub const MAX_TRANSCRIPT_PAGES: usize = 5;

const ENTRY_FIELDS: &str = "id at source kind author detail ref body key";

fn inbox_query() -> String {
    format!(
        "query Inbox {{ inbox {{ waitingOnYou {{ {SUMMARY_FIELDS} }} awaitingApproval {{ {SUMMARY_FIELDS} }} \
         readyToMerge {{ {SUMMARY_FIELDS} }} review {{ {SUMMARY_FIELDS} }} }} }}"
    )
}

fn board_query() -> String {
    format!(
        "query Board($project: String) {{ board(project: $project) {{ project \
         columns {{ status total tasks {{ {SUMMARY_FIELDS} }} }} \
         needsApproval {{ total tasks {{ {SUMMARY_FIELDS} }} }} }} }}"
    )
}

fn task_query() -> String {
    format!(
        "query Task($id: ID!) {{ task(id: $id) {{ id project title status mode agent kind messageModes \
         description descriptionFormat pullRequests {{ repository number url }} \
         transcript(limit: {TRANSCRIPT_PAGE}) {{ entries {{ {ENTRY_FIELDS} }} next }} }} }}"
    )
}

fn transcript_query() -> String {
    format!(
        "query Transcript($id: ID!, $after: ID) {{ task(id: $id) {{ \
         transcript(after: $after, limit: {TRANSCRIPT_PAGE}) {{ entries {{ {ENTRY_FIELDS} }} next }} }} }}"
    )
}

const PROJECTS_QUERY: &str = "query Projects { projects }";
const CHAT_PROJECTS_QUERY: &str = "query ChatProjects { chatProjects }";
const GLOBAL_CHAT_QUERY: &str = "query GlobalChat { globalChat { id } }";
const OPEN_PROJECT_CHAT: &str = "mutation OpenProjectChat($project: String!) { \
     openProjectChat(project: $project) { id project session variant } }";
const SEND_MESSAGE: &str = "mutation SendMessage($id: ID!, $key: String!, $mode: MessageMode!, $text: String!) { \
     sendMessage(id: $id, key: $key, mode: $mode, text: $text) { task command duplicate } }";

/// The inbox.
pub async fn inbox(c: &Client) -> Result<Inbox, ApiError> {
    #[derive(Deserialize)]
    struct Data {
        inbox: Inbox,
    }
    let d: Data = c.graphql(&inbox_query(), json!({})).await?;
    Ok(d.inbox)
}

/// The board of project, or of every project for None.
pub async fn board(c: &Client, project: Option<&str>) -> Result<Board, ApiError> {
    #[derive(Deserialize)]
    struct Data {
        board: Board,
    }
    let d: Data = c
        .graphql(&board_query(), json!({ "project": project }))
        .await?;
    Ok(d.board)
}

/// The projects that have tasks.
pub async fn projects(c: &Client) -> Result<Vec<String>, ApiError> {
    #[derive(Deserialize)]
    struct Data {
        projects: Vec<String>,
    }
    let d: Data = c.graphql(PROJECTS_QUERY, json!({})).await?;
    Ok(d.projects)
}

/// The projects that have a chat (an ask Session).
pub async fn chat_projects(c: &Client) -> Result<Vec<String>, ApiError> {
    #[derive(Deserialize)]
    #[serde(rename_all = "camelCase")]
    struct Data {
        chat_projects: Vec<String>,
    }
    let d: Data = c.graphql(CHAT_PROJECTS_QUERY, json!({})).await?;
    Ok(d.chat_projects)
}

/// The global chat task.
pub async fn global_chat(c: &Client) -> Result<GlobalChat, ApiError> {
    #[derive(Deserialize)]
    #[serde(rename_all = "camelCase")]
    struct Data {
        global_chat: GlobalChat,
    }
    let d: Data = c.graphql(GLOBAL_CHAT_QUERY, json!({})).await?;
    Ok(d.global_chat)
}

/// project's chat task, created on its first open.
pub async fn open_project_chat(c: &Client, project: &str) -> Result<ProjectChat, ApiError> {
    #[derive(Deserialize)]
    #[serde(rename_all = "camelCase")]
    struct Data {
        open_project_chat: ProjectChat,
    }
    let d: Data = c
        .graphql(OPEN_PROJECT_CHAT, json!({ "project": project }))
        .await?;
    Ok(d.open_project_chat)
}

/// The task page: the task and its transcript, every page up to
/// `MAX_TRANSCRIPT_PAGES`; None when there is no such task. truncated
/// reports a transcript longer than what was read.
pub async fn task(c: &Client, id: &str) -> Result<Option<(Task, bool)>, ApiError> {
    #[derive(Deserialize)]
    struct Data {
        task: Option<Task>,
    }
    let d: Data = c.graphql(&task_query(), json!({ "id": id })).await?;
    let Some(mut task) = d.task else {
        return Ok(None);
    };
    let mut next = task.transcript.next.take();
    for _ in 1..MAX_TRANSCRIPT_PAGES {
        let Some(after) = next else { break };
        let page = transcript_page(c, id, &after).await?;
        task.transcript.entries.extend(page.entries);
        next = page.next;
    }
    Ok(Some((task, next.is_some())))
}

/// The transcript page of task id after the entry after.
async fn transcript_page(c: &Client, id: &str, after: &str) -> Result<TranscriptPage, ApiError> {
    #[derive(Deserialize)]
    struct TaskPage {
        transcript: TranscriptPage,
    }
    #[derive(Deserialize)]
    struct Data {
        task: Option<TaskPage>,
    }
    let d: Data = c
        .graphql(&transcript_query(), json!({ "id": id, "after": after }))
        .await?;
    d.task
        .map(|t| t.transcript)
        .ok_or_else(|| ApiError::NotFound("no such task".into()))
}

/// The newest entry of a transcript, which a stream resumes after.
pub fn last_entry(entries: &[TranscriptEntry]) -> Option<&str> {
    entries.last().map(|e| e.id.as_str())
}

/// Sends text to task id in mode (ASK, DO, NOTE, FAN_OUT) under key.
pub async fn send_message(
    c: &Client,
    id: &str,
    key: &str,
    mode: &str,
    text: &str,
) -> Result<CommandReceipt, ApiError> {
    #[derive(Deserialize)]
    #[serde(rename_all = "camelCase")]
    struct Data {
        send_message: CommandReceipt,
    }
    let vars = json!({ "id": id, "key": key, "mode": mode, "text": text });
    let d: Data = c.graphql(SEND_MESSAGE, vars).await?;
    Ok(d.send_message)
}

/// A fresh idempotency key: a retry after a lost answer must send the
/// same one.
pub fn new_key() -> String {
    uuid::Uuid::new_v4().to_string()
}

/// The transcript key of the owner's message sent on task (its Gordon
/// id) under key: Gordon prefixes the client's key with `web-`.
pub fn message_key(task: &str, key: &str) -> String {
    format!("command/task/{task}/web-{key}")
}

/// The transcript key of the notice of that command refused.
pub fn refusal_key(task: &str, key: &str) -> String {
    format!("{}/refused", message_key(task, key))
}

/// Every operation this client sends: `tui/testdata/operations.graphql`
/// holds them, which Gordon's Go tests validate against its schema.
#[cfg(test)]
pub fn documents() -> Vec<String> {
    vec![
        inbox_query(),
        board_query(),
        task_query(),
        transcript_query(),
        PROJECTS_QUERY.to_string(),
        CHAT_PROJECTS_QUERY.to_string(),
        GLOBAL_CHAT_QUERY.to_string(),
        OPEN_PROJECT_CHAT.to_string(),
        SEND_MESSAGE.to_string(),
    ]
}

#[cfg(test)]
#[path = "ops_test.rs"]
mod tests;
