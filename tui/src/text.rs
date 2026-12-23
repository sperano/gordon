//! Text helpers of the views: imported HTML as plain text, times, wrapping.

/// The longest tag read: past it, the rest of the body is kept as text.
const MAX_TAG_CHARS: usize = 1024;

/// An imported (Vikunja) body's HTML as plain text: block tags end lines,
/// other tags go, the common entities are decoded.
pub fn html_to_text(html: &str) -> String {
    let mut out = String::with_capacity(html.len());
    let mut rest = html;
    while let Some(start) = rest.find('<') {
        out.push_str(&rest[..start]);
        let after = &rest[start + 1..];
        let Some(end) = after.find('>').filter(|e| *e <= MAX_TAG_CHARS) else {
            out.push_str(&rest[start..]);
            rest = "";
            break;
        };
        let tag = after[..end].trim_start_matches('/').to_ascii_lowercase();
        let name = tag
            .split(|c: char| c.is_whitespace() || c == '/')
            .next()
            .unwrap_or_default();
        if matches!(
            name,
            "p" | "br" | "div" | "li" | "tr" | "h1" | "h2" | "h3" | "h4" | "pre"
        ) && !out.ends_with('\n')
            && !out.is_empty()
        {
            out.push('\n');
        }
        rest = &after[end + 1..];
    }
    out.push_str(rest);
    decode_entities(out.trim())
}

fn decode_entities(s: &str) -> String {
    s.replace("&lt;", "<")
        .replace("&gt;", ">")
        .replace("&quot;", "\"")
        .replace("&#39;", "'")
        .replace("&nbsp;", " ")
        .replace("&amp;", "&")
}

/// text without control characters but newline and tab: an escape
/// sequence in an agent's reply (a title, a clipboard write, a cursor
/// move) does not reach the terminal, only its printable rest.
pub fn printable(text: &str) -> String {
    text.chars()
        .filter(|c| !c.is_control() || matches!(c, '\n' | '\t'))
        .collect()
}

/// An RFC 3339 time as `YYYY-MM-DD HH:MM` (UTC as Gordon writes it);
/// anything shorter as it is.
pub fn short_time(rfc3339: &str) -> String {
    const MINUTES: usize = 16;
    match rfc3339.get(..MINUTES) {
        Some(s) if s.as_bytes().get(10) == Some(&b'T') => s.replacen('T', " ", 1),
        _ => rfc3339.to_string(),
    }
}

/// text wrapped at width columns (at least one), each paragraph's lines.
pub fn wrap(text: &str, width: usize) -> Vec<String> {
    let width = width.max(1);
    text.lines()
        .flat_map(|l| {
            if l.is_empty() {
                vec![String::new()]
            } else {
                textwrap::wrap(l, width)
                    .into_iter()
                    .map(std::borrow::Cow::into_owned)
                    .collect()
            }
        })
        .collect()
}

/// text cut to max characters, an ellipsis marking the cut (within max).
pub fn clip_to(text: &str, max: usize) -> String {
    if text.chars().count() <= max {
        return text.to_string();
    }
    let keep = max.saturating_sub(1);
    let at = text.char_indices().nth(keep).map_or(text.len(), |(i, _)| i);
    if max == 0 {
        String::new()
    } else {
        format!("{}…", &text[..at])
    }
}

#[cfg(test)]
#[path = "text_test.rs"]
mod tests;
