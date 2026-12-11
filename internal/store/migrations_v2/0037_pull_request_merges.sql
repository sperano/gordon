-- The merge commit of each merged agent pull request, from the fresh read
-- of the pull request its merge delivery made: the web app matches it to
-- fonderie's builds of that commit, so a task's page links the image
-- builds its merge started. Fixed once recorded; a pull request merged
-- before this migration has none.
CREATE TABLE pull_request_merges (
    repository text NOT NULL,
    number     integer NOT NULL,
    merge_sha  text NOT NULL CHECK (merge_sha ~ '^[0-9a-f]{40}$'),
    PRIMARY KEY (repository, number),
    FOREIGN KEY (repository, number) REFERENCES task_pull_requests (repository, number)
);
