use super::*;

#[test]
fn html_blocks_end_lines_and_entities_decode() {
    assert_eq!(
        html_to_text(
            "<p>GraphQL for <code>views</code> &amp; SSE.</p><p>Second&nbsp;one &lt;3</p>"
        ),
        "GraphQL for views & SSE.\nSecond one <3"
    );
    assert_eq!(html_to_text("a<br/>b<br>c"), "a\nb\nc");
}

#[test]
fn html_without_a_closing_bracket_keeps_the_rest() {
    assert_eq!(html_to_text("a < b and c"), "a < b and c");
}

#[test]
fn short_time_keeps_the_minute() {
    assert_eq!(
        short_time("2026-12-08T00:12:42.833524Z"),
        "2026-12-08 00:12"
    );
    assert_eq!(short_time("soon"), "soon");
    assert_eq!(short_time("2026-12-08 00:12:42"), "2026-12-08 00:12:42");
}

#[test]
fn wrap_keeps_blank_lines_and_width() {
    assert_eq!(
        wrap("one two three\n\nfour", 7),
        vec!["one two", "three", "", "four"]
    );
    assert_eq!(wrap("ab", 0), vec!["a", "b"]);
}

#[test]
fn clip_to_marks_the_cut_within_max() {
    assert_eq!(clip_to("héllo", 5), "héllo");
    assert_eq!(clip_to("héllo world", 5), "héll…");
    assert_eq!(clip_to("abc", 0), "");
}

#[test]
fn html_with_a_tag_past_the_bound_keeps_the_rest() {
    let long = format!("<{}>x", "a".repeat(MAX_TAG_CHARS + 1));
    assert_eq!(html_to_text(&long), long);
    let at_bound = format!("<{}>x", "a".repeat(MAX_TAG_CHARS));
    assert_eq!(html_to_text(&at_bound), "x");
    assert_eq!(html_to_text("<p>a</p>"), "a");
}

#[test]
fn printable_drops_control_characters_but_newline_and_tab() {
    assert_eq!(
        printable("a\x1b[31mb\x07\r\n\tc\u{7f}\u{9b}d"),
        "a[31mb\n\tcd"
    );
}
