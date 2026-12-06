-- Gordon's record of its notice posts, by action key: the trace an
-- ambiguous post is recovered by, now that notices no longer carry a
-- `<!-- gordon:action=... -->` marker. comment_id is the comment of the
-- last confirmed post (NULL before one); attempted_at is when the
-- earliest post since then was attempted (NULL when none is pending): a
-- comment by Gordon's user with exactly the notice's text, created since
-- then, less a clock-skew allowance (AttemptSkew, in
-- internal/lifecycle), and recorded for none of its target's other
-- notices, is that post. Comments posted with a marker before this table existed are
-- still recognised by it.
CREATE TABLE notice_posts (
    key          text        PRIMARY KEY CHECK (key <> ''),
    target       text        NOT NULL CHECK (target <> ''),
    comment_id   bigint      CHECK (comment_id > 0),
    attempted_at timestamptz,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX notice_posts_target ON notice_posts (target) WHERE comment_id IS NOT NULL;
