-- Each agent pull request's changed files and state, as Gordon last read
-- it fresh from GitHub (nextgen Gordon M4.6): sibling subtasks whose
-- open pull requests change the same files are flagged, and Gordon's own
-- merge-when-green of the later one waits for the earlier one. The task
-- is the head branch's (kelos/vikunja-<id>). files is kept as last read
-- with files (a read without them changes only the state); a merged pull
-- request stays merged.
CREATE TABLE pull_request_files (
    repository text        NOT NULL CHECK (repository <> ''),
    number     integer     NOT NULL CHECK (number > 0),
    vikunja_id bigint      NOT NULL CHECK (vikunja_id > 0),
    head_sha   text        NOT NULL DEFAULT '',
    files      text[]      NOT NULL DEFAULT '{}',
    state      text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'merged', 'closed')),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (repository, number)
);

CREATE INDEX pull_request_files_task ON pull_request_files (vikunja_id);
