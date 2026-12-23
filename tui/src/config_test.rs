use super::*;

const GOOD: &str = "gordon_pat_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ";

#[test]
fn server_takes_https_and_ends_in_a_slash() {
    let s = Server::parse("https://gordon.example/base", false).unwrap();
    assert_eq!(
        s.join("api/graphql").as_str(),
        "https://gordon.example/base/api/graphql"
    );
    assert_eq!(s.host(), "gordon.example");
    let s = Server::parse(" https://gordon.example ", false).unwrap();
    assert_eq!(
        s.join("api/tasks/7/events").as_str(),
        "https://gordon.example/api/tasks/7/events"
    );
}

#[test]
fn join_segments_keeps_each_segment_inside_the_path() {
    let s = Server::parse("https://gordon.example/base", false).unwrap();
    assert_eq!(
        s.join_segments(&["api", "tasks", "7", "events"]).as_str(),
        "https://gordon.example/base/api/tasks/7/events"
    );
    assert_eq!(
        s.join_segments(&["api", "tasks", "a?b/../x#y", "events"])
            .as_str(),
        "https://gordon.example/base/api/tasks/a%3Fb%2F..%2Fx%23y/events"
    );
}

#[test]
fn server_refuses_plain_http_but_to_loopback() {
    assert_eq!(
        Server::parse("http://gordon.lan:8443", false),
        Err(ConfigError::PlainHttp("gordon.lan".into()))
    );
    assert!(Server::parse("http://gordon.lan:8443", true).is_ok());
    for ok in [
        "http://localhost:8080",
        "http://127.0.0.1:8080",
        "http://[::1]:8080",
    ] {
        assert!(Server::parse(ok, false).is_ok(), "{ok}");
    }
}

#[test]
fn server_refuses_what_is_not_a_plain_base() {
    assert_eq!(
        Server::parse("gordon.example", false),
        Err(ConfigError::BadUrl("gordon.example".into()))
    );
    assert_eq!(
        Server::parse("ftp://gordon.example", false),
        Err(ConfigError::BadScheme("ftp".into()))
    );
    for extra in [
        "https://u:p@gordon.example",
        "https://gordon.example/?a=1",
        "https://gordon.example/#x",
    ] {
        assert_eq!(
            Server::parse(extra, false),
            Err(ConfigError::UrlExtras),
            "{extra}"
        );
    }
}

#[test]
fn token_must_be_shaped_as_gordons() {
    assert_eq!(Token::parse(&format!("  {GOOD}\n")).unwrap().secret(), GOOD);
    for bad in [
        "",
        "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQ",
        "gordon_pat_short",
        "gordon_pat_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQR",
        "gordon_pat_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOP=",
    ] {
        assert_eq!(Token::parse(bad), Err(ConfigError::BadToken), "{bad}");
    }
}

#[test]
fn token_debug_hides_the_secret() {
    let t = Token::parse(GOOD).unwrap();
    assert_eq!(format!("{t:?}"), "Token(<redacted>)");
}

fn temp_dir(name: &str) -> PathBuf {
    let d = std::env::temp_dir().join(format!("gordon-tui-{name}-{}", std::process::id()));
    let _ = std::fs::remove_dir_all(&d);
    std::fs::create_dir_all(d.join("gordon-tui")).unwrap();
    d
}

#[test]
fn token_source_prefers_the_value_then_the_file_then_the_default() {
    let d = temp_dir("source");
    let file = d.join("flag-token");
    let other = format!("{}R", &GOOD[..GOOD.len() - 1]);
    std::fs::write(&file, format!("{other}\n")).unwrap();
    std::fs::write(d.join(DEFAULT_TOKEN_FILE), GOOD).unwrap();
    let src = |value, file| TokenSource {
        value,
        file,
        config_dir: Some(&d),
    };
    assert_eq!(src(Some(GOOD), Some(&file)).load().unwrap().secret(), GOOD);
    assert_eq!(src(Some("  "), Some(&file)).load().unwrap().secret(), other);
    assert_eq!(src(None, None).load().unwrap().secret(), GOOD);
}

#[test]
fn token_source_names_what_is_missing() {
    let d = temp_dir("missing");
    let src = TokenSource {
        value: None,
        file: None,
        config_dir: Some(&d),
    };
    let want = d.join(DEFAULT_TOKEN_FILE).display().to_string();
    assert_eq!(src.load(), Err(ConfigError::NoToken(want)));
    let none = TokenSource {
        value: None,
        file: None,
        config_dir: None,
    };
    assert_eq!(
        none.load(),
        Err(ConfigError::NoToken("~/.config/gordon-tui/token".into()))
    );
    let gone = d.join("nope");
    let src = TokenSource {
        value: None,
        file: Some(&gone),
        config_dir: None,
    };
    assert!(
        matches!(src.load(), Err(ConfigError::TokenFile { path, .. }) if path == gone.display().to_string())
    );
}

#[test]
fn config_dir_is_xdg_else_home_config() {
    assert_eq!(
        config_dir(Some("/x"), Some("/h")),
        Some(PathBuf::from("/x"))
    );
    assert_eq!(
        config_dir(Some(""), Some("/h")),
        Some(PathBuf::from("/h/.config"))
    );
    assert_eq!(config_dir(None, None), None);
}
