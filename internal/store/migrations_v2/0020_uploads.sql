-- Files the owner attaches to a new task in the web app (a screenshot
-- pasted into the new-task form): the web mode stores each one as it is
-- picked, before the task exists (POST /api/uploads), and createTask names
-- them by id. The worker attaches them to the task it creates, then copies
-- each into task_attachments under the Vikunja attachment's id, so the
-- task page lists it as it lists an imported one. Additive: older pods
-- never read these tables.
CREATE TABLE uploads (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    file_name    text        NOT NULL CHECK (file_name <> '' AND octet_length(file_name) <= 255),
    content_type text        NOT NULL DEFAULT '',
    bytes        bigint      NOT NULL CHECK (bytes > 0),
    sha256       bytea       NOT NULL CHECK (length(sha256) = 32),
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE upload_chunks (
    upload_id bigint  NOT NULL REFERENCES uploads (id) ON DELETE CASCADE,
    n         integer NOT NULL CHECK (n >= 0),
    data      bytea   NOT NULL CHECK (length(data) > 0),
    PRIMARY KEY (upload_id, n)
);

-- Screenshots are compressed already: store the chunks out of line
-- without trying to compress them again.
ALTER TABLE upload_chunks ALTER COLUMN data SET STORAGE EXTERNAL;
