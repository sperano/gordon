use super::*;

#[test]
fn decodes_each_event() {
    let task = r#"{"id":"151","project":"gordon","title":"T","status":"RUNNING","mode":"DO","agent":"claude-opus","updatedAt":"2026-12-23T00:00:00Z","local":false}"#;
    assert!(
        matches!(decode("task", task), Ok(Some(Event::Task(t))) if t.id == "151" && t.status == "RUNNING")
    );
    let entry = r#"{"id":"9","at":"2026-12-23T00:00:00Z","source":"gordon","kind":"agent_reply","author":"a","detail":"","ref":"r","body":"hi","key":"ask/s/1"}"#;
    assert!(
        matches!(decode("entry", entry), Ok(Some(Event::Entry(e))) if e.reference == "r" && e.key.as_deref() == Some("ask/s/1"))
    );
    let run = r#"{"taskUid":"u","runName":"n","attempts":[],"events":3,"dropped":0,"sourceDropped":0,"ended":"","createdAt":"x","updatedAt":"x"}"#;
    assert!(
        matches!(decode("run", run), Ok(Some(Event::Run(r))) if r.task_uid == "u" && r.events == 3)
    );
    let ev = r#"{"taskUid":"u","pos":"4","event":{"kind":"raw"}}"#;
    assert!(
        matches!(decode("run-event", ev), Ok(Some(Event::RunEvent(e))) if e.pos == "4" && e.event["kind"] == "raw")
    );
    let draft = r#"{"key":"ask/s/1","author":"claude","body":"par","at":"2026-12-23T00:00:00Z"}"#;
    assert!(matches!(decode("draft", draft), Ok(Some(Event::Draft(d))) if d.body == "par"));
    assert_eq!(decode("reconnect", "{}"), Ok(Some(Event::Reconnect)));
    assert_eq!(
        decode("gone", r#"{"error":"no such task"}"#),
        Ok(Some(Event::Gone))
    );
}

#[test]
fn unknown_events_are_skipped_and_bad_data_named() {
    assert_eq!(decode("future", "{}"), Ok(None));
    assert_eq!(decode("message", "x"), Ok(None));
    let err = decode("entry", "{").unwrap_err();
    assert!(err.starts_with("unreadable entry event: "), "{err}");
}
