-- Project marks: the owner's favorite and archive marks on a project,
-- set in the web app. A favorite project is listed first in the pages'
-- project switch; an archived one is listed apart, after the others,
-- and its tasks leave the every-project board (its own board still
-- shows them). A project without a row has neither mark.
--
-- Only the web role touches the table (store.webOwnTables): it inserts a
-- project's row on its first mark and updates the marks after.
CREATE TABLE project_marks (
    project    text        PRIMARY KEY CHECK (project <> ''),
    favorite   boolean     NOT NULL DEFAULT false,
    archived   boolean     NOT NULL DEFAULT false,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text        NOT NULL CHECK (updated_by <> '')
);
