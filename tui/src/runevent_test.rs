use serde_json::json;

use super::*;

#[allow(clippy::unnecessary_wraps)] // compared with line(), an Option
fn l(kind: Kind, text: &str) -> Option<Line> {
    Some(Line {
        kind,
        text: text.into(),
    })
}

#[test]
fn messages_by_role_and_type() {
    let m = |role, ty, text| json!({"kind": "message", "message": {"role": role, "type": ty, "text": text}});
    assert_eq!(
        line(&m("assistant", "text", "Done.")),
        l(Kind::Assistant, "Done.")
    );
    assert_eq!(
        line(&m("assistant", "reasoning", "hmm")),
        l(Kind::Reasoning, "hmm")
    );
    assert_eq!(line(&m("user", "text", "go")), l(Kind::User, "go"));
    assert_eq!(line(&m("assistant", "text", "  ")), None);
}

#[test]
fn tools_and_edits() {
    let call = json!({"kind": "tool_call", "toolCall": {"callId": "1", "name": "Bash", "inputText": "ls\npwd"}});
    assert_eq!(line(&call), l(Kind::Tool, "▸ Bash: ls"));
    let titled = json!({"kind": "tool_call", "toolCall": {"callId": "1", "name": "Read", "title": "main.rs", "inputText": "x"}});
    assert_eq!(line(&titled), l(Kind::Tool, "▸ Read: main.rs"));
    let bare = json!({"kind": "tool_call", "toolCall": {"callId": "1", "name": "Think"}});
    assert_eq!(line(&bare), l(Kind::Tool, "▸ Think"));
    let ok = json!({"kind": "tool_result", "toolResult": {"callId": "1", "status": "ok", "output": "a\nb"}});
    assert_eq!(line(&ok), l(Kind::Result, "◂ ok: a"));
    let failed = json!({"kind": "tool_result", "toolResult": {"callId": "1", "status": "error", "exitCode": 2}});
    assert_eq!(line(&failed), l(Kind::Failure, "◂ error (exit 2)"));
    let edit = json!({"kind": "edit", "edit": {"path": "src/a.rs", "change": "update"}});
    assert_eq!(line(&edit), l(Kind::Tool, "✎ update src/a.rs"));
}

#[test]
fn lifecycle_usage_errors_gaps_and_raw() {
    let started = json!({"kind": "lifecycle", "lifecycle": {"phase": "session_started", "model": "claude-opus-5-5"}});
    assert_eq!(
        line(&started),
        l(Kind::Lifecycle, "· session started: claude-opus-5-5")
    );
    let plain = json!({"kind": "lifecycle", "lifecycle": {"phase": "setup_completed"}});
    assert_eq!(line(&plain), l(Kind::Lifecycle, "· setup completed"));
    let usage = json!({"kind": "usage", "usage": {"scope": "session", "inputTokens": 10, "outputTokens": 4, "costUSD": "0.12"}});
    assert_eq!(
        line(&usage),
        l(Kind::Lifecycle, "Σ session: 10 in, 4 out, $0.12")
    );
    let usage = json!({"kind": "usage", "usage": {"scope": "turn"}});
    assert_eq!(line(&usage), l(Kind::Lifecycle, "Σ turn: 0 in, 0 out"));
    let err = json!({"kind": "error", "error": {"message": "rate limited"}});
    assert_eq!(line(&err), l(Kind::Failure, "error: rate limited"));
    let gap = json!({"kind": "gap", "gap": {"reason": "source_truncated", "lines": 12}});
    assert_eq!(
        line(&gap),
        l(Kind::Failure, "… source truncated (12 lines)")
    );
    let gap = json!({"kind": "gap", "gap": {"reason": "read_interrupted"}});
    assert_eq!(line(&gap), l(Kind::Failure, "… read interrupted"));
    let raw = json!({"kind": "raw", "raw": {"reason": "text", "text": "Cloning…", "bytes": 8}});
    assert_eq!(line(&raw), l(Kind::Other, "Cloning…"));
}

#[test]
fn progress_is_left_out_and_unknown_kinds_named() {
    assert_eq!(
        line(&json!({"kind": "tool_progress", "toolProgress": {}})),
        None
    );
    assert_eq!(
        line(&json!({"kind": "hologram"})),
        l(Kind::Other, "[hologram]")
    );
    assert_eq!(line(&json!({"seq": 1})), None);
    assert_eq!(line(&json!({"kind": "message"})), None);
}

#[test]
fn long_text_is_clipped() {
    let long = "x".repeat(MAX_LINE_CHARS + 10);
    let got = line(&json!({"kind": "raw", "raw": {"text": long}})).unwrap();
    assert_eq!(got.text.chars().count(), MAX_LINE_CHARS);
    assert!(got.text.ends_with('…'));
}

/// Every event of Gordon's golden Lucarne transcripts reads, and the
/// session's assistant text is among the lines.
#[test]
fn golden_transcripts_read() {
    let dir = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../web/src/run/dev/goldens");
    let b = std::fs::read(dir.join("claude-session-basic.golden.json")).unwrap();
    let events: Vec<serde_json::Value> = serde_json::from_slice(&b).unwrap();
    let lines: Vec<Line> = events.iter().filter_map(line).collect();
    assert!(lines.iter().any(|l| l.kind == Kind::Assistant), "{lines:?}");
    assert!(
        lines.iter().any(|l| l.text == "· setup started"),
        "{lines:?}"
    );
}
