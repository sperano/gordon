use super::*;

#[test]
fn refusal_reads_the_error_body_by_status() {
    let body = br#"{"error":"missing, invalid, expired or revoked API token"}"#;
    assert_eq!(
        refusal(401, body, None),
        ApiError::Unauthorized("missing, invalid, expired or revoked API token".into())
    );
    assert_eq!(
        refusal(403, br#"{"error":"not the owner"}"#, None),
        ApiError::Forbidden("not the owner".into())
    );
    assert_eq!(
        refusal(404, br#"{"error":"no such task"}"#, None),
        ApiError::NotFound("no such task".into())
    );
    assert_eq!(
        refusal(503, br#"{"error":"busy"}"#, None),
        ApiError::Unavailable("busy".into())
    );
    assert_eq!(
        refusal(418, br#"{"error":"teapot"}"#, None),
        ApiError::Http {
            status: 418,
            message: "teapot".into()
        }
    );
}

#[test]
fn refusal_without_a_body_names_the_status() {
    assert_eq!(
        refusal(502, b"<html>bad gateway</html>", None),
        ApiError::Http {
            status: 502,
            message: "Bad Gateway".into()
        }
    );
    assert_eq!(
        refusal(401, br#"{"error":""}"#, None),
        ApiError::Unauthorized("Unauthorized".into())
    );
}

#[test]
fn too_many_keeps_retry_after_in_seconds() {
    let e = refusal(429, br#"{"error":"slow down"}"#, Some(" 17 "));
    assert_eq!(
        e,
        ApiError::TooMany {
            message: "slow down".into(),
            retry_after: Some(Duration::from_secs(17))
        }
    );
    let e = refusal(429, b"", Some("Wed, 21 Oct 2015 07:28:00 GMT"));
    assert_eq!(
        e,
        ApiError::TooMany {
            message: "Too Many Requests".into(),
            retry_after: None
        }
    );
}

#[test]
fn transient_errors_are_the_retryable_ones() {
    assert!(ApiError::Transport("reset".into()).is_transient());
    assert!(ApiError::Unavailable("busy".into()).is_transient());
    assert!(
        ApiError::TooMany {
            message: String::new(),
            retry_after: None
        }
        .is_transient()
    );
    assert!(
        ApiError::Http {
            status: 408,
            message: String::new()
        }
        .is_transient()
    );
    assert!(
        ApiError::Http {
            status: 502,
            message: String::new()
        }
        .is_transient()
    );
    assert!(
        !ApiError::Http {
            status: 400,
            message: String::new()
        }
        .is_transient()
    );
    assert!(!ApiError::Unauthorized(String::new()).is_transient());
    assert!(!ApiError::GraphQL(vec!["no such task".into()]).is_transient());
}

#[test]
fn graphql_errors_join_their_messages() {
    let e = ApiError::GraphQL(vec!["a".into(), "b".into()]);
    assert_eq!(e.to_string(), "a; b");
}
