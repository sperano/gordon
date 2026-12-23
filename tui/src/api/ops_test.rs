use super::*;

/// The operations file Gordon's schema test reads, relative to the crate.
const OPERATIONS_FILE: &str = "testdata/operations.graphql";

fn operations_text() -> String {
    let mut out = String::from(
        "# The GraphQL operations gordon-tui sends, written by its tests\n\
         # (UPDATE_OPERATIONS=1 cargo test rewrites it); Gordon's\n\
         # internal/webapi tests validate them against the schema.\n",
    );
    for d in documents() {
        out.push('\n');
        out.push_str(&d);
        out.push('\n');
    }
    out
}

#[test]
fn operations_file_holds_every_operation_sent() {
    let path = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join(OPERATIONS_FILE);
    let want = operations_text();
    if std::env::var_os("UPDATE_OPERATIONS").is_some() {
        std::fs::write(&path, &want).unwrap();
    }
    let got = std::fs::read_to_string(&path).unwrap();
    assert_eq!(
        got, want,
        "run UPDATE_OPERATIONS=1 cargo test to rewrite {OPERATIONS_FILE}"
    );
}

#[test]
fn every_operation_is_named_once() {
    let names: Vec<String> = documents()
        .iter()
        .map(|d| d.split(['(', ' ', '{']).nth(1).unwrap().to_string())
        .collect();
    let mut unique = names.clone();
    unique.sort();
    unique.dedup();
    assert_eq!(unique.len(), names.len(), "{names:?}");
}

#[test]
fn message_keys_are_gordons() {
    assert_eq!(message_key("151", "k-1"), "command/task/151/web-k-1");
    assert_eq!(
        refusal_key("151", "k-1"),
        "command/task/151/web-k-1/refused"
    );
}

#[test]
fn new_keys_fit_gordons_key_rules() {
    let k = new_key();
    // 1 to 124 of A-Z a-z 0-9 . _ : ~ - (graph.MaxCommandKeyLength).
    assert_eq!(k.len(), 36);
    assert!(
        k.chars().all(|c| c.is_ascii_alphanumeric() || c == '-'),
        "{k}"
    );
    assert_ne!(k, new_key());
}

#[test]
fn last_entry_is_the_newest_id() {
    let e = |id: &str| TranscriptEntry {
        id: id.into(),
        at: String::new(),
        source: String::new(),
        kind: String::new(),
        author: String::new(),
        detail: String::new(),
        reference: String::new(),
        body: String::new(),
        key: None,
    };
    assert_eq!(last_entry(&[e("3"), e("9")]), Some("9"));
    assert_eq!(last_entry(&[]), None);
}
