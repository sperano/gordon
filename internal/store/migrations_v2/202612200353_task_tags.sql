-- The owner's tags: names that group tasks across projects, each drawn in
-- its colour (a lowercase #rrggbb, as an HTML colour input gives it).
-- Only the web app writes them; nothing routes on a tag, so
-- they stay apart from task_labels, which the router reads (local,
-- won't do, auto-merge...). A name is lowercase (store.NormalizeTag), so
-- "Web" and "web" are one tag; it is trimmed, its words one space
-- apart, without a comma or a control character. Renaming a tag carries
-- its tasks with it (ON UPDATE CASCADE); deleting it takes it off every
-- task. Both tables are new: no existing row is touched.
CREATE TABLE tags (
    name       text        PRIMARY KEY CHECK (name = lower(name) AND char_length(name) <= 32
                               AND name ~ '^[^[:space:]]+( [^[:space:]]+)*$' AND name !~ '[,[:cntrl:]]'),
    color      text        NOT NULL CHECK (color ~ '^#[0-9a-f]{6}$'),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE task_tags (
    task_id    bigint      NOT NULL REFERENCES tasks (id) ON DELETE CASCADE,
    tag        text        NOT NULL REFERENCES tags (name) ON UPDATE CASCADE ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (task_id, tag)
);

CREATE INDEX task_tags_tag ON task_tags (tag);
