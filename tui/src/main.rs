//! gordon-tui: a terminal client of Gordon's web API on its token
//! listener. GraphQL draws the inbox, the board, the chats and the task
//! pages; each task page follows its event stream (server-sent events)
//! for the live run and the asks' replies; `gordon-tui ask` puts one
//! question to the ask lane from a shell.

mod api;
mod app;
mod ask;
mod config;
mod runevent;
mod runtime;
mod stream;
mod text;
mod ui;

#[cfg(test)]
mod fixtures;

use std::path::PathBuf;
use std::process::ExitCode;
use std::time::Duration;

use clap::{Args, Parser, Subcommand};

use crate::api::Client;
use crate::app::Chat;
use crate::ask::Target;
use crate::config::{Server, TokenSource};

/// A terminal client for Gordon.
#[derive(Parser, Debug)]
#[command(version, about)]
struct Cli {
    #[command(flatten)]
    conn: Conn,
    #[command(subcommand)]
    command: Option<Command>,
}

/// Where Gordon is and how to authenticate.
#[derive(Args, Debug)]
struct Conn {
    /// The token listener's base URL (GORDON_API_LISTEN_ADDR behind its route).
    #[arg(long, env = "GORDON_URL")]
    server: String,
    /// A file holding the API token (default: $XDG_CONFIG_HOME/gordon-tui/token);
    /// GORDON_TOKEN, when set, wins.
    #[arg(long, env = "GORDON_TOKEN_FILE")]
    token_file: Option<PathBuf>,
    /// Send the token over plain http to a host other than loopback.
    #[arg(long)]
    allow_http: bool,
}

#[derive(Subcommand, Debug)]
enum Command {
    /// Ask a task, a project's chat or the global chat one question, and
    /// print the reply as it streams.
    Ask {
        /// The task asked (its Gordon id).
        #[arg(long, conflicts_with_all = ["project", "global"], required_unless_present_any = ["project", "global"])]
        task: Option<String>,
        /// Ask the project's chat instead.
        #[arg(long, conflicts_with = "global")]
        project: Option<String>,
        /// Ask the global chat instead.
        #[arg(long)]
        global: bool,
        /// How long to wait for the reply, in seconds.
        #[arg(long, default_value_t = ask::DEFAULT_TIMEOUT.as_secs())]
        timeout: u64,
        /// The question.
        #[arg(required = true, num_args = 1..)]
        question: Vec<String>,
    },
}

fn client(conn: &Conn) -> Result<Client, String> {
    let server = Server::parse(&conn.server, conn.allow_http).map_err(|e| e.to_string())?;
    let value = std::env::var("GORDON_TOKEN").ok();
    let xdg = std::env::var("XDG_CONFIG_HOME").ok();
    let home = std::env::var("HOME").ok();
    let dir = config::config_dir(xdg.as_deref(), home.as_deref());
    let token = TokenSource {
        value: value.as_deref(),
        file: conn.token_file.as_deref(),
        config_dir: dir.as_deref(),
    }
    .load()
    .map_err(|e| e.to_string())?;
    Client::new(server, token).map_err(|e| e.to_string())
}

fn target(task: Option<String>, project: Option<String>, global: bool) -> Target {
    match (task, project) {
        (Some(t), _) => Target::Task(t),
        (None, Some(p)) => Target::Chat(Chat::Project(p)),
        (None, None) if global => Target::Chat(Chat::Global),
        (None, None) => unreachable!("clap requires --task, --project or --global"),
    }
}

#[tokio::main]
async fn main() -> ExitCode {
    let cli = Cli::parse();
    let c = match client(&cli.conn) {
        Ok(c) => c,
        Err(e) => {
            eprintln!("gordon-tui: {e}");
            return ExitCode::FAILURE;
        }
    };
    let result = match cli.command {
        None => runtime::run(c).await.map_err(|e| e.to_string()),
        Some(Command::Ask {
            task,
            project,
            global,
            timeout,
            question,
        }) => {
            let text = question.join(" ");
            let mut out = std::io::stdout();
            ask::ask(
                &c,
                target(task, project, global),
                &text,
                Duration::from_secs(timeout),
                &mut out,
            )
            .await
            .map_err(|e| e.to_string())
        }
    };
    match result {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("gordon-tui: {e}");
            ExitCode::FAILURE
        }
    }
}

#[cfg(test)]
#[path = "main_test.rs"]
mod tests;
