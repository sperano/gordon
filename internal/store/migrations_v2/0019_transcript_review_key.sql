-- The review an inline review comment was posted in: its entry's key
-- (github/<repository>/r/<review id>, the review's request key), so a
-- read names the reviewer of a comment whose own body does not (the web
-- app shows review/pr-challenger rather than the bot's login). NULL for
-- every other entry and for the inline comments recorded before this
-- migration. Nullable and never read by older pods: additive.
ALTER TABLE transcript_entries ADD COLUMN review_key text;
