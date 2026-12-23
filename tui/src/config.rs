//! Where Gordon is and the API token that opens it.

use std::fmt;
use std::path::{Path, PathBuf};

use url::Url;

/// Every API token starts with this (internal/apitoken in Gordon).
pub const TOKEN_PREFIX: &str = "gordon_pat_";
/// The base64url characters after the prefix: 256 bits, unpadded.
pub const TOKEN_SECRET_CHARS: usize = 43;
/// The token file read when neither the variable nor the flag names one,
/// under the user's configuration directory.
pub const DEFAULT_TOKEN_FILE: &str = "gordon-tui/token";

/// What is wrong with the configuration.
#[derive(Debug, thiserror::Error, PartialEq, Eq)]
pub enum ConfigError {
    #[error("the server URL {0:?} is not a URL")]
    BadUrl(String),
    #[error("the server URL must be https or http, not {0:?}")]
    BadScheme(String),
    #[error("the server URL must not carry a user, a password, a query or a fragment")]
    UrlExtras,
    #[error(
        "refusing to send the API token over plain http to {0}: use https, or pass --allow-http"
    )]
    PlainHttp(String),
    #[error("no API token: set GORDON_TOKEN, pass --token-file, or write it to {0}")]
    NoToken(String),
    #[error("cannot read the token file {path}: {reason}")]
    TokenFile { path: String, reason: String },
    #[error(
        "the API token is not a Gordon token: it starts with gordon_pat_ followed by 43 base64url characters"
    )]
    BadToken,
}

/// Gordon's token listener: its base URL, ending in a slash.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Server(Url);

impl Server {
    /// Parses raw, refusing plain http but to a loopback host unless
    /// allow_http is set: the token is a bearer secret.
    pub fn parse(raw: &str, allow_http: bool) -> Result<Self, ConfigError> {
        let mut url = Url::parse(raw.trim()).map_err(|_| ConfigError::BadUrl(raw.to_string()))?;
        match url.scheme() {
            "https" => {}
            "http" if allow_http || is_loopback(&url) => {}
            "http" => {
                return Err(ConfigError::PlainHttp(
                    url.host_str().unwrap_or_default().to_string(),
                ));
            }
            other => return Err(ConfigError::BadScheme(other.to_string())),
        }
        if url.host_str().is_none_or(str::is_empty) {
            return Err(ConfigError::BadUrl(raw.to_string()));
        }
        if !url.username().is_empty()
            || url.password().is_some()
            || url.query().is_some()
            || url.fragment().is_some()
        {
            return Err(ConfigError::UrlExtras);
        }
        if !url.path().ends_with('/') {
            let path = format!("{}/", url.path());
            url.set_path(&path);
        }
        Ok(Self(url))
    }

    /// path (relative, no leading slash) under the base.
    pub fn join(&self, path: &str) -> Url {
        self.0
            .join(path)
            .expect("a relative path joins any base URL")
    }

    /// segments under the base, each percent-encoded as one path segment:
    /// a '/', '?' or '#' in one stays inside it. A segment of dots alone
    /// ('.', '..') is still resolved, as the URL standard says; the task
    /// ids joined are the server's own, never one.
    pub fn join_segments(&self, segments: &[&str]) -> Url {
        let mut url = self.0.clone();
        url.path_segments_mut()
            .expect("an http(s) base has path segments")
            .pop_if_empty()
            .extend(segments);
        url
    }

    /// The host, for messages.
    pub fn host(&self) -> &str {
        self.0.host_str().unwrap_or_default()
    }
}

fn is_loopback(url: &Url) -> bool {
    match url.host() {
        Some(url::Host::Domain(d)) => d.eq_ignore_ascii_case("localhost"),
        Some(url::Host::Ipv4(ip)) => ip.is_loopback(),
        Some(url::Host::Ipv6(ip)) => ip.is_loopback(),
        None => false,
    }
}

/// An API token. Its Debug never shows the secret.
#[derive(Clone, PartialEq, Eq)]
pub struct Token(String);

impl Token {
    /// raw, trimmed, if it is shaped as a Gordon token.
    pub fn parse(raw: &str) -> Result<Self, ConfigError> {
        let t = raw.trim();
        let secret = t.strip_prefix(TOKEN_PREFIX).ok_or(ConfigError::BadToken)?;
        let base64url = |c: char| c.is_ascii_alphanumeric() || c == '-' || c == '_';
        if secret.len() != TOKEN_SECRET_CHARS || !secret.chars().all(base64url) {
            return Err(ConfigError::BadToken);
        }
        Ok(Self(t.to_string()))
    }

    /// The token, for the Authorization header only.
    pub fn secret(&self) -> &str {
        &self.0
    }
}

impl fmt::Debug for Token {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("Token(<redacted>)")
    }
}

/// Where the token comes from, first match wins: the variable's value,
/// the file the flag (or its variable) names, the default file under
/// config_dir.
pub struct TokenSource<'a> {
    pub value: Option<&'a str>,
    pub file: Option<&'a Path>,
    pub config_dir: Option<&'a Path>,
}

impl TokenSource<'_> {
    /// Reads the token.
    pub fn load(&self) -> Result<Token, ConfigError> {
        if let Some(v) = self.value.filter(|v| !v.trim().is_empty()) {
            return Token::parse(v);
        }
        if let Some(f) = self.file {
            return read_token(f);
        }
        let default = self.config_dir.map(|d| d.join(DEFAULT_TOKEN_FILE));
        match default {
            Some(p) if p.exists() => read_token(&p),
            Some(p) => Err(ConfigError::NoToken(p.display().to_string())),
            None => Err(ConfigError::NoToken(format!(
                "~/.config/{DEFAULT_TOKEN_FILE}"
            ))),
        }
    }
}

fn read_token(path: &Path) -> Result<Token, ConfigError> {
    let raw = std::fs::read_to_string(path).map_err(|e| ConfigError::TokenFile {
        path: path.display().to_string(),
        reason: e.to_string(),
    })?;
    Token::parse(&raw)
}

/// The user's configuration directory: `$XDG_CONFIG_HOME`, else
/// `$HOME/.config`.
pub fn config_dir(xdg: Option<&str>, home: Option<&str>) -> Option<PathBuf> {
    match (
        xdg.filter(|x| !x.is_empty()),
        home.filter(|h| !h.is_empty()),
    ) {
        (Some(x), _) => Some(PathBuf::from(x)),
        (None, Some(h)) => Some(Path::new(h).join(".config")),
        (None, None) => None,
    }
}

#[cfg(test)]
#[path = "config_test.rs"]
mod tests;
