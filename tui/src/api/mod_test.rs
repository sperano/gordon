use serde_json::json;
use wiremock::matchers::{body_partial_json, header, method, path};
use wiremock::{Mock, MockServer, ResponseTemplate};

use super::*;
use crate::fixtures::{TOKEN, client, data, task_json};

#[tokio::test]
async fn graphql_posts_the_operation_with_the_bearer_token() {
    let s = MockServer::start().await;
    Mock::given(method("POST"))
        .and(path("/api/graphql"))
        .and(header("authorization", format!("Bearer {TOKEN}").as_str()))
        .and(header("accept", "application/json"))
        .and(body_partial_json(
            json!({"query": "query P { projects }", "variables": {"a": 1}}),
        ))
        .respond_with(data(&json!({"projects": ["gordon"]})))
        .expect(1)
        .mount(&s)
        .await;
    let got: serde_json::Value = client(&s.uri())
        .graphql("query P { projects }", json!({"a": 1}))
        .await
        .unwrap();
    assert_eq!(got, json!({"projects": ["gordon"]}));
}

#[tokio::test]
async fn graphql_errors_are_typed_whatever_their_status() {
    let s = MockServer::start().await;
    let errors =
        json!({"errors": [{"message": "no such task"}, {"message": "and another"}], "data": null});
    Mock::given(path("/api/graphql"))
        .respond_with(ResponseTemplate::new(200).set_body_json(&errors))
        .up_to_n_times(1)
        .mount(&s)
        .await;
    let invalid = json!({"errors": [{"message": "Cannot query field \"x\" on type \"Query\"."}]});
    Mock::given(path("/api/graphql"))
        .respond_with(ResponseTemplate::new(422).set_body_json(&invalid))
        .mount(&s)
        .await;
    let c = client(&s.uri());
    let e = c
        .graphql::<serde_json::Value>("{ a }", json!({}))
        .await
        .unwrap_err();
    assert_eq!(
        e,
        ApiError::GraphQL(vec!["no such task".into(), "and another".into()])
    );
    let e = c
        .graphql::<serde_json::Value>("{ x }", json!({}))
        .await
        .unwrap_err();
    assert_eq!(
        e,
        ApiError::GraphQL(vec!["Cannot query field \"x\" on type \"Query\".".into()])
    );
}

#[tokio::test]
async fn refusals_carry_their_error_body_and_retry_after() {
    let s = MockServer::start().await;
    let bad = ResponseTemplate::new(401)
        .set_body_json(json!({"error": "missing, invalid, expired or revoked API token"}));
    Mock::given(path("/api/graphql"))
        .respond_with(bad)
        .up_to_n_times(1)
        .mount(&s)
        .await;
    let many = ResponseTemplate::new(429)
        .insert_header("retry-after", "20")
        .set_body_json(
            json!({"error": "too many failed authentications from this client: retry later"}),
        );
    Mock::given(path("/api/graphql"))
        .respond_with(many)
        .up_to_n_times(1)
        .mount(&s)
        .await;
    Mock::given(path("/api/graphql"))
        .respond_with(ResponseTemplate::new(422).set_body_string("not json"))
        .mount(&s)
        .await;
    let c = client(&s.uri());
    let e = c
        .graphql::<serde_json::Value>("{ a }", json!({}))
        .await
        .unwrap_err();
    assert_eq!(
        e,
        ApiError::Unauthorized("missing, invalid, expired or revoked API token".into())
    );
    let e = c
        .graphql::<serde_json::Value>("{ a }", json!({}))
        .await
        .unwrap_err();
    assert_eq!(
        e,
        ApiError::TooMany {
            message: "too many failed authentications from this client: retry later".into(),
            retry_after: Some(Duration::from_secs(20))
        }
    );
    let e = c
        .graphql::<serde_json::Value>("{ a }", json!({}))
        .await
        .unwrap_err();
    assert_eq!(
        e,
        ApiError::Http {
            status: 422,
            message: "Unprocessable Entity".into()
        }
    );
}

#[tokio::test]
async fn an_answer_without_data_or_of_the_wrong_shape_is_unreadable() {
    let s = MockServer::start().await;
    Mock::given(path("/api/graphql"))
        .respond_with(ResponseTemplate::new(200).set_body_json(json!({"data": null})))
        .up_to_n_times(1)
        .mount(&s)
        .await;
    Mock::given(path("/api/graphql"))
        .respond_with(ResponseTemplate::new(200).set_body_string("<html>"))
        .up_to_n_times(1)
        .mount(&s)
        .await;
    Mock::given(path("/api/graphql"))
        .respond_with(data(&json!({"projects": 3})))
        .mount(&s)
        .await;
    let c = client(&s.uri());
    let e = c
        .graphql::<serde_json::Value>("{ a }", json!({}))
        .await
        .unwrap_err();
    assert_eq!(e, ApiError::Decode("an answer without data".into()));
    let e = c
        .graphql::<serde_json::Value>("{ a }", json!({}))
        .await
        .unwrap_err();
    assert!(matches!(e, ApiError::Decode(_)), "{e:?}");
    let e = ops::projects(&c).await.unwrap_err();
    assert!(
        matches!(&e, ApiError::Decode(m) if m.contains("invalid type")),
        "{e:?}"
    );
}

#[tokio::test]
async fn read_limited_refuses_past_its_bound() {
    let s = MockServer::start().await;
    Mock::given(path("/big"))
        .respond_with(ResponseTemplate::new(200).set_body_string("12345"))
        .mount(&s)
        .await;
    let get = || async { reqwest::get(format!("{}/big", s.uri())).await.unwrap() };
    assert_eq!(
        read_limited(get().await, 4).await,
        Err(ApiError::TooLarge(4))
    );
    assert_eq!(read_limited(get().await, 5).await, Ok(b"12345".to_vec()));
}

#[tokio::test]
async fn no_server_is_a_transport_error() {
    // A port just freed: wiremock pools its servers, so dropping one
    // leaves it listening.
    let port = std::net::TcpListener::bind("127.0.0.1:0")
        .unwrap()
        .local_addr()
        .unwrap()
        .port();
    let uri = format!("http://127.0.0.1:{port}");
    let e = client(&uri)
        .graphql::<serde_json::Value>("{ a }", json!({}))
        .await
        .unwrap_err();
    assert!(
        matches!(&e, ApiError::Transport(m) if m.contains("error sending request")),
        "{e:?}"
    );
    assert!(e.is_transient());
}

#[tokio::test]
async fn task_events_resume_after_the_cursor() {
    let s = MockServer::start().await;
    let c = client(&s.uri());
    let req = c.task_events("151", Some("12,u:3")).build().unwrap();
    assert_eq!(
        req.url().as_str(),
        format!("{}/api/tasks/151/events", s.uri())
    );
    assert_eq!(req.headers()["last-event-id"], "12,u:3");
    assert_eq!(req.headers()["accept"], "text/event-stream");
    assert_eq!(
        req.headers()["authorization"],
        format!("Bearer {TOKEN}").as_str()
    );
    assert!(
        c.task_events("151", None)
            .build()
            .unwrap()
            .headers()
            .get("last-event-id")
            .is_none()
    );
}

#[tokio::test]
async fn task_reads_every_transcript_page_up_to_the_bound() {
    let s = MockServer::start().await;
    // The pages after the first are matched before it: wiremock answers
    // with the first mock mounted that matches.
    for page in 1..ops::MAX_TRANSCRIPT_PAGES {
        let id = (page + 1).to_string();
        let answer = json!({"task": {"transcript": {"entries": [entry_json(&id)], "next": id}}});
        Mock::given(body_partial_json(
            json!({"variables": {"after": page.to_string()}}),
        ))
        .respond_with(data(&answer))
        .mount(&s)
        .await;
    }
    let first = task_json("151", &["ASK"], &[("1", "a")], Some("1"));
    Mock::given(body_partial_json(json!({"variables": {"id": "151"}})))
        .respond_with(data(&json!({"task": first})))
        .mount(&s)
        .await;
    let (task, truncated) = ops::task(&client(&s.uri()), "151").await.unwrap().unwrap();
    let ids: Vec<&str> = task
        .transcript
        .entries
        .iter()
        .map(|e| e.id.as_str())
        .collect();
    assert_eq!(ids, vec!["1", "2", "3", "4", "5"]);
    assert!(truncated, "the fifth page still had a next");
}

#[tokio::test]
async fn task_stops_at_the_last_page() {
    let s = MockServer::start().await;
    let answer = json!({"task": {"transcript": {"entries": [entry_json("2")], "next": null}}});
    Mock::given(body_partial_json(json!({"variables": {"after": "1"}})))
        .respond_with(data(&answer))
        .mount(&s)
        .await;
    let first = task_json("151", &["ASK"], &[("1", "a")], Some("1"));
    Mock::given(body_partial_json(json!({"variables": {"id": "151"}})))
        .respond_with(data(&json!({"task": first})))
        .mount(&s)
        .await;
    let (task, truncated) = ops::task(&client(&s.uri()), "151").await.unwrap().unwrap();
    assert_eq!(task.transcript.entries.len(), 2);
    assert!(!truncated);
}

#[tokio::test]
async fn task_of_no_such_id_is_none() {
    let s = MockServer::start().await;
    Mock::given(path("/api/graphql"))
        .respond_with(data(&json!({"task": null})))
        .mount(&s)
        .await;
    assert_eq!(ops::task(&client(&s.uri()), "9").await, Ok(None));
}

fn entry_json(id: &str) -> serde_json::Value {
    json!({"id": id, "at": "2026-12-23T10:00:00Z", "source": "gordon", "kind": "comment", "author": "owner", "detail": "", "ref": "", "body": id, "key": null})
}
