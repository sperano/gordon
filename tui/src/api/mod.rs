//! Gordon's web API on its token listener: GraphQL for the views
//! (`/api/graphql`) and the task event stream (`/api/tasks/{id}/events`),
//! authenticated by an API token in `Authorization: Bearer`.

pub mod error;
pub mod model;
pub mod ops;

use std::time::Duration;

use serde::de::DeserializeOwned;
use serde_json::Value;

use crate::config::{Server, Token};
pub use error::ApiError;

/// How long a GraphQL request may take, answer included.
pub const REQUEST_TIMEOUT: Duration = Duration::from_secs(30);
/// How long connecting may take.
pub const CONNECT_TIMEOUT: Duration = Duration::from_secs(10);
/// The longest an open event stream may stay silent: Gordon writes a
/// keepalive every 14 s, so a longer silence is a dead connection.
pub const STREAM_IDLE_TIMEOUT: Duration = Duration::from_secs(60);
/// The largest GraphQL answer read (a task page with a full transcript
/// page is far smaller).
pub const MAX_ANSWER_BYTES: usize = 16 << 20;
/// The most of a refusal's body read.
pub const MAX_REFUSAL_BYTES: usize = 64 << 10;

/// The GraphQL route, relative to the server's base.
const GRAPHQL_PATH: &str = "api/graphql";
/// gqlgen answers a query it cannot parse or validate 422, with errors.
const UNPROCESSABLE: u16 = 422;
const OK: u16 = 200;

/// A client of one Gordon server with one token.
#[derive(Clone)]
pub struct Client {
    http: reqwest::Client,
    stream_http: reqwest::Client,
    server: Server,
    token: Token,
}

impl Client {
    /// A client of server, sending token.
    pub fn new(server: Server, token: Token) -> Result<Self, ApiError> {
        let agent = concat!("gordon-tui/", env!("CARGO_PKG_VERSION"));
        let http = reqwest::Client::builder()
            .user_agent(agent)
            .connect_timeout(CONNECT_TIMEOUT)
            .timeout(REQUEST_TIMEOUT)
            .build()
            .map_err(|e| ApiError::Transport(e.to_string()))?;
        let stream_http = reqwest::Client::builder()
            .user_agent(agent)
            .connect_timeout(CONNECT_TIMEOUT)
            .read_timeout(STREAM_IDLE_TIMEOUT)
            .build()
            .map_err(|e| ApiError::Transport(e.to_string()))?;
        Ok(Self {
            http,
            stream_http,
            server,
            token,
        })
    }

    /// Runs one GraphQL operation and decodes its data as T.
    pub async fn graphql<T: DeserializeOwned>(
        &self,
        query: &str,
        variables: Value,
    ) -> Result<T, ApiError> {
        let url = self.server.join(GRAPHQL_PATH);
        let body = serde_json::json!({ "query": query, "variables": variables });
        let resp = self
            .http
            .post(url)
            .bearer_auth(self.token.secret())
            .header(reqwest::header::ACCEPT, "application/json")
            .json(&body)
            .send()
            .await
            .map_err(transport)?;
        let status = resp.status().as_u16();
        if status != OK && status != UNPROCESSABLE {
            return Err(refused(resp).await);
        }
        let bytes = read_limited(resp, MAX_ANSWER_BYTES).await?;
        decode_answer(status, &bytes)
    }

    /// The GET request of task's event stream, resumed after cursor.
    pub fn task_events(&self, task: &str, cursor: Option<&str>) -> reqwest::RequestBuilder {
        let url = self.server.join_segments(&["api", "tasks", task, "events"]);
        let mut req = self
            .stream_http
            .get(url)
            .bearer_auth(self.token.secret())
            .header(reqwest::header::ACCEPT, "text/event-stream");
        if let Some(c) = cursor {
            req = req.header("Last-Event-ID", c);
        }
        req
    }

    /// The server's base, as the user gave it.
    pub fn server(&self) -> &Server {
        &self.server
    }
}

/// A GraphQL answer: its data, or its errors.
fn decode_answer<T: DeserializeOwned>(status: u16, bytes: &[u8]) -> Result<T, ApiError> {
    #[derive(serde::Deserialize)]
    struct Answer {
        data: Option<Value>,
        #[serde(default)]
        errors: Vec<GraphQLError>,
    }
    #[derive(serde::Deserialize)]
    struct GraphQLError {
        message: String,
    }
    let answer: Answer = serde_json::from_slice(bytes).map_err(|e| {
        if status == OK {
            ApiError::Decode(e.to_string())
        } else {
            error::refusal(status, bytes, None)
        }
    })?;
    if !answer.errors.is_empty() {
        return Err(ApiError::GraphQL(
            answer.errors.into_iter().map(|e| e.message).collect(),
        ));
    }
    match answer.data {
        Some(Value::Null) | None => Err(ApiError::Decode("an answer without data".into())),
        Some(data) => serde_json::from_value(data).map_err(|e| ApiError::Decode(e.to_string())),
    }
}

/// The refusal resp carries.
pub async fn refused(resp: reqwest::Response) -> ApiError {
    let status = resp.status().as_u16();
    let retry_after = resp
        .headers()
        .get(reqwest::header::RETRY_AFTER)
        .and_then(|v| v.to_str().ok())
        .map(str::to_owned);
    let body = read_limited(resp, MAX_REFUSAL_BYTES)
        .await
        .unwrap_or_default();
    error::refusal(status, &body, retry_after.as_deref())
}

/// resp's body, refused past max bytes.
async fn read_limited(mut resp: reqwest::Response, max: usize) -> Result<Vec<u8>, ApiError> {
    let mut out = Vec::new();
    while let Some(chunk) = resp.chunk().await.map_err(transport)? {
        if out.len() + chunk.len() > max {
            return Err(ApiError::TooLarge(max));
        }
        out.extend_from_slice(&chunk);
    }
    Ok(out)
}

/// A request that got no answer, with the causes reqwest's own message
/// leaves out (a refused connection, a DNS failure). None of them names
/// a header, so the token stays out of it.
pub fn transport(e: reqwest::Error) -> ApiError {
    let e = e.without_url();
    let mut message = e.to_string();
    let mut source = std::error::Error::source(&e);
    while let Some(s) = source {
        message.push_str(": ");
        message.push_str(&s.to_string());
        source = s.source();
    }
    ApiError::Transport(message)
}

#[cfg(test)]
#[path = "mod_test.rs"]
mod tests;
